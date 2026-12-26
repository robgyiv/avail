package ical

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robgyiv/avail/pkg/availability"
)

const (
	// maxWork bounds the work spent expanding one calendar, so that a hostile file
	// can't hang the CLI. One unit is one calendar day examined, or part of one
	// occurrence produced. A daily event that has run for ten years and has to be
	// counted from its start needs about 3,650 units.
	maxWork = 10_000_000

	// occurrenceWork is the cost of producing an occurrence, which takes memory as
	// well as time. With maxWork it caps a calendar at half a million of them.
	occurrenceWork = 20

	// zoneWork is the cost of looking up a time zone name, which can mean searching
	// the disk. Each name is only looked up once.
	zoneWork = 1000
)

// expander turns the VEVENT blocks of one calendar into occurrences.
type expander struct {
	startRange, endRange time.Time
	zones                *zones

	// changes holds the changed and cancelled occurrences (RECURRENCE-ID) of each
	// series: UID, then the instant the occurrence originally started, then the
	// highest SEQUENCE seen for it.
	changes map[string]map[int64]int

	// work is what remains of maxWork.
	work int

	// incomplete counts the events that may be missing repeats.
	incomplete int

	// unknownZones names the zones that couldn't be found, for events in or near the
	// range. near is set while expanding a block if it has such an event.
	unknownZones []string
	reported     map[string]bool // the same names, for quick lookup
	near         bool
}

// zoneMargin is the most that reading an event in the wrong zone can move it: offsets
// run from UTC-12 to UTC+14.
const zoneMargin = 26 * time.Hour

// newExpander indexes the changed occurrences in blocks. That takes a pass of its
// own because a change can appear before the series it belongs to. data is the whole
// calendar, for its time zones.
func newExpander(data string, blocks []string, startRange, endRange time.Time) *expander {
	x := &expander{
		startRange: startRange,
		endRange:   endRange,
		changes:    make(map[string]map[int64]int),
		work:       maxWork,
		reported:   make(map[string]bool),
	}
	x.zones = newZones(data, startRange.Location(), endRange, &x.work)

	for _, block := range blocks {
		uid, original, ok := x.changedOccurrence(block)
		if !ok {
			continue
		}
		// If the replacement can't be read, leave the original in place.
		if _, err := parseEvent(block, x.zones); err != nil && !isCancelled(block) {
			continue
		}
		if x.changes[uid] == nil {
			x.changes[uid] = make(map[int64]int)
		}
		sequence := sequenceOf(block)
		if existing, found := x.changes[uid][original]; !found || sequence > existing {
			x.changes[uid][original] = sequence
		}
	}

	return x
}

// expand returns the occurrences of a VEVENT block that overlap the range, and notes
// any zones it needed that couldn't be found.
func (x *expander) expand(block string) []availability.Event {
	x.near, x.zones.missing = false, nil
	events := x.expandBlock(block)
	if x.near {
		for _, name := range x.zones.missing {
			if !x.reported[name] {
				x.reported[name] = true
				x.unknownZones = append(x.unknownZones, name)
			}
		}
	}
	return events
}

// inRange reports whether an occurrence overlaps the range. It also sets near if the
// occurrence might do so in another zone. All-day events don't block time, so their
// zone doesn't matter.
func (x *expander) inRange(start, end time.Time, allDay bool) bool {
	if !allDay && overlaps(start, end, x.startRange.Add(-zoneMargin), x.endRange.Add(zoneMargin)) {
		x.near = true
	}
	return overlaps(start, end, x.startRange, x.endRange)
}

func (x *expander) expandBlock(block string) []availability.Event {
	if recurrenceID := findProperty(block, recurrenceIDPattern); recurrenceID != nil {
		return x.expandChange(block, recurrenceID)
	}

	if findProperty(block, rrulePattern) == nil && findProperty(block, rdatePattern) == nil {
		return x.single(block)
	}

	return x.expandSeries(block)
}

// single returns a block's own event, without any repeats.
func (x *expander) single(block string) []availability.Event {
	if isCancelled(block) || isTransparent(block) {
		return nil
	}
	event, err := parseEvent(block, x.zones)
	if err != nil || !x.inRange(event.Start, event.End, event.AllDay) {
		return nil // Skip invalid events and those outside the range
	}
	return []availability.Event{*event}
}

// expandChange returns the event that replaces one occurrence of a series.
func (x *expander) expandChange(block string, recurrenceID *icalProperty) []availability.Event {
	if strings.EqualFold(recurrenceID.params["RANGE"], "THISANDFUTURE") {
		// Only this occurrence is changed; later ones stay at their original time.
		x.incomplete++
	}
	if isCancelled(block) || isTransparent(block) {
		return nil // The replaced occurrence is still removed through x.changes
	}
	if uid, original, ok := x.changedOccurrence(block); ok {
		if latest, found := x.changes[uid][original]; found && sequenceOf(block) < latest {
			return nil // Superseded by a newer change to the same occurrence
		}
	}
	return x.single(block)
}

// expandSeries returns the occurrences of a repeating event.
func (x *expander) expandSeries(block string) []availability.Event {
	if isCancelled(block) || isTransparent(block) {
		return nil
	}
	first, err := parseEvent(block, x.zones)
	if err != nil {
		return nil // Skip invalid events
	}
	if first.Start.After(x.endRange.Add(zoneMargin)) && findProperty(block, rdatePattern) == nil {
		return nil // The whole series is still to come
	}

	skip := x.excludedDates(block)
	var changed map[int64]int
	if uid := findProperty(block, uidPattern); uid != nil {
		changed = x.changes[uid.value]
	}

	var events []availability.Event
	seen := make(map[int64]bool)
	add := func(start, end time.Time) {
		key := start.Unix()
		if _, replaced := changed[key]; replaced || seen[key] || skip[key] {
			return
		}
		if !x.inRange(start, end, first.AllDay) {
			return
		}
		seen[key] = true
		occurrence := *first
		occurrence.Start, occurrence.End = start, end
		events = append(events, occurrence)
	}

	complete := true

	// DTSTART is always an occurrence, even if the rule itself doesn't produce it.
	add(first.Start, first.End)

	// RDATE before RRULE, so that an RDATE with its own end time wins a tie.
	for _, prop := range findProperties(block, rdatePattern) {
		loc := x.zones.location(prop.params["TZID"])
		for _, value := range strings.Split(prop.value, ",") {
			start, end, err := parseRDate(value, loc, first)
			if err != nil {
				complete = false
				continue
			}
			add(start, end)
		}
	}

	// An occurrence that starts before the range can still overlap it. The extra
	// days allow for zoneMargin, and for days that aren't 24 hours long.
	from := x.startRange.Add(-max(0, first.End.Sub(first.Start))).AddDate(0, 0, -2)
	for _, prop := range findProperties(block, rrulePattern) {
		r, err := parseRule(prop.value, first)
		if err != nil {
			complete = false
			continue
		}
		finished := r.each(first.Start, from, x.endRange.Add(zoneMargin), &x.work, func(start time.Time) {
			add(start, occurrenceEnd(start, first))
		})
		complete = complete && finished
	}

	if !complete {
		x.incomplete++
	}
	return events
}

// excludedDates returns the instants removed from a series by EXDATE. Values that
// can't be read are ignored, which leaves the time busy.
func (x *expander) excludedDates(block string) map[int64]bool {
	excluded := make(map[int64]bool)
	for _, prop := range findProperties(block, exdatePattern) {
		loc := x.zones.location(prop.params["TZID"])
		for _, value := range strings.Split(prop.value, ",") {
			if t, err := parseICalDateTime(value, loc); err == nil {
				excluded[t.Unix()] = true
			}
		}
	}
	return excluded
}

// changedOccurrence returns the series a block changes and the original start of the
// occurrence it replaces. ok is false if the block doesn't say, or can't be read.
func (x *expander) changedOccurrence(block string) (uid string, original int64, ok bool) {
	recurrenceID := findProperty(block, recurrenceIDPattern)
	uidProp := findProperty(block, uidPattern)
	if recurrenceID == nil || uidProp == nil || uidProp.value == "" {
		return "", 0, false
	}
	loc := x.zones.location(recurrenceID.params["TZID"])
	t, err := parseICalDateTime(recurrenceID.value, loc)
	if err != nil {
		return "", 0, false
	}
	return uidProp.value, t.Unix(), true
}

func isCancelled(block string) bool {
	status := findProperty(block, statusPattern)
	return status != nil && strings.EqualFold(status.value, "CANCELLED")
}

// isTransparent reports whether an event is marked as not blocking time (TRANSP).
func isTransparent(block string) bool {
	transp := findProperty(block, transpPattern)
	return transp != nil && strings.EqualFold(transp.value, "TRANSPARENT")
}

func sequenceOf(block string) int {
	if prop := findProperty(block, sequencePattern); prop != nil {
		if n, err := strconv.Atoi(prop.value); err == nil {
			return n
		}
	}
	return 0
}

// parseRDate parses one RDATE value: a date, a date-time, or a period with its own
// end or duration.
func parseRDate(value string, loc *time.Location, first *availability.Event) (start, end time.Time, err error) {
	value = strings.TrimSpace(value)
	startValue, endValue, isPeriod := strings.Cut(value, "/")

	start, err = parseICalDateTime(startValue, loc)
	if err != nil {
		return start, end, err
	}
	if !isPeriod {
		if len(value) == 8 && !first.AllDay {
			// A bare date added to a timed event: use the event's usual time of day.
			start = onDay(start, first.Start)
		}
		return start, occurrenceEnd(start, first), nil
	}

	if strings.HasPrefix(endValue, "P") {
		d, err := parseICalDuration(endValue)
		return start, start.Add(d), err
	}
	end, err = parseICalDateTime(endValue, loc)
	return start, end, err
}

// occurrenceEnd returns when an occurrence starting at start ends, given the first
// occurrence. All-day events last whole days, which aren't always 24 hours.
func occurrenceEnd(start time.Time, first *availability.Event) time.Time {
	if first.AllDay {
		return start.AddDate(0, 0, dayNumber(first.End)-dayNumber(first.Start))
	}
	return start.Add(first.End.Sub(first.Start))
}

// onDay returns the time on day's date with the wall-clock time and zone of clock.
// Building each occurrence this way, rather than adding 24-hour days, keeps a 09:00
// meeting at 09:00 when the clocks change.
func onDay(day, clock time.Time) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, clock.Hour(), clock.Minute(), clock.Second(), 0, clock.Location())
}

// rule is a parsed RRULE.
type rule struct {
	freq     string
	interval int
	count    int // 0 if there is no COUNT
	wkst     time.Weekday

	until     time.Time // zero if there is no UNTIL
	untilDate bool      // until is a whole day rather than an instant

	// Filters on the days in each period; an empty one lets every day through.
	months    map[int]bool
	monthDays map[int]bool // negative values count from the end of the month
	weekdays  map[weekdayNum]bool
	positions map[int]bool // BYSETPOS; negative values count from the end

	numberedWeekdays bool // weekdays has entries such as 2TU
}

// weekdayNum is a BYDAY entry: every such weekday if n is 0, otherwise the nth, or
// the nth from the end if n is negative.
type weekdayNum struct {
	n   int
	day time.Weekday
}

var weekdayCodes = map[string]time.Weekday{
	"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday,
}

// maxInterval is longer than any calendar needs in any frequency. Clamping to it
// keeps the arithmetic far away from overflowing.
const maxInterval = 10_000_000

// parseRule parses an RRULE value for a series whose first occurrence is first. It
// rejects anything it would have to guess at: a misread rule silently shows busy
// time as free, while a rejected one produces a warning.
func parseRule(value string, first *availability.Event) (*rule, error) {
	r := &rule{interval: 1, wkst: time.Monday}
	parts := make(map[string]string)

	for _, part := range strings.Split(strings.ToUpper(value), ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, val, found := strings.Cut(part, "=")
		if _, repeated := parts[name]; !found || repeated {
			return nil, fmt.Errorf("malformed or repeated rule part")
		}
		parts[name] = val

		var err error
		switch name {
		case "FREQ":
			r.freq = val
		case "INTERVAL":
			r.interval, err = parsePositive(val)
			r.interval = min(r.interval, maxInterval)
		case "COUNT":
			r.count, err = parsePositive(val)
		case "UNTIL":
			err = r.parseUntil(val, first)
		case "WKST":
			day, ok := weekdayCodes[val]
			if !ok {
				err = fmt.Errorf("invalid WKST")
			}
			r.wkst = day
		case "BYMONTH":
			r.months, err = parseNumbers(val, 1, 12, false)
		case "BYMONTHDAY":
			r.monthDays, err = parseNumbers(val, 1, 31, true)
		case "BYSETPOS":
			r.positions, err = parseNumbers(val, 1, 366, true)
		case "BYDAY":
			err = r.parseWeekdays(val)
		// Some clients restate the start time, which changes nothing. Any other
		// value would mean several occurrences a day or a different time.
		case "BYHOUR":
			err = requireValue(val, first.Start.Hour())
		case "BYMINUTE":
			err = requireValue(val, first.Start.Minute())
		case "BYSECOND":
			err = requireValue(val, first.Start.Second())
		default:
			err = fmt.Errorf("unsupported rule part")
		}
		if err != nil {
			return nil, err
		}
	}

	if r.count > 0 && !r.until.IsZero() {
		return nil, fmt.Errorf("COUNT and UNTIL can't be combined")
	}
	if len(r.positions) > 0 && len(r.months)+len(r.monthDays)+len(r.weekdays) == 0 {
		return nil, fmt.Errorf("BYSETPOS needs another BY part")
	}

	// Where the rule doesn't choose a day, it repeats on the first occurrence's.
	noDay := len(r.monthDays) == 0 && len(r.weekdays) == 0
	switch r.freq {
	case "DAILY", "WEEKLY":
		if r.numberedWeekdays || (r.freq == "WEEKLY" && len(r.monthDays) > 0) {
			return nil, fmt.Errorf("rule part not allowed with this frequency")
		}
		if r.freq == "WEEKLY" && noDay {
			r.weekdays = map[weekdayNum]bool{{day: first.Start.Weekday()}: true}
		}
	case "MONTHLY":
		if noDay {
			r.monthDays = map[int]bool{first.Start.Day(): true}
		}
	case "YEARLY":
		if noDay {
			r.monthDays = map[int]bool{first.Start.Day(): true}
			if len(r.months) == 0 {
				r.months = map[int]bool{int(first.Start.Month()): true}
			}
		}
	default:
		return nil, fmt.Errorf("missing or unsupported FREQ")
	}

	return r, nil
}

func parsePositive(val string) (int, error) {
	n, err := strconv.Atoi(val)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("not a positive number")
	}
	return n, nil
}

// parseNumbers parses a comma-separated list of numbers whose size is in [low, high].
func parseNumbers(val string, low, high int, allowNegative bool) (map[int]bool, error) {
	numbers := make(map[int]bool)
	for _, item := range strings.Split(val, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(item))
		size := n
		if allowNegative && n < 0 {
			size = -n
		}
		if err != nil || size < low || size > high {
			return nil, fmt.Errorf("invalid number in list")
		}
		numbers[n] = true
	}
	return numbers, nil
}

func requireValue(val string, want int) error {
	if n, err := strconv.Atoi(val); err != nil || n != want {
		return fmt.Errorf("unsupported time of day")
	}
	return nil
}

func (r *rule) parseWeekdays(val string) error {
	r.weekdays = make(map[weekdayNum]bool)
	for _, item := range strings.Split(val, ",") {
		item = strings.TrimSpace(item)
		if len(item) < 2 {
			return fmt.Errorf("invalid BYDAY")
		}
		number, code := item[:len(item)-2], item[len(item)-2:]
		day, ok := weekdayCodes[code]
		if !ok {
			return fmt.Errorf("invalid BYDAY")
		}
		entry := weekdayNum{day: day}
		if number != "" {
			n, err := strconv.Atoi(number)
			if err != nil || n == 0 || n < -53 || n > 53 {
				return fmt.Errorf("invalid BYDAY")
			}
			entry.n = n
			r.numberedWeekdays = true
		}
		r.weekdays[entry] = true
	}
	return nil
}

// parseUntil parses UNTIL, which is inclusive. A date covers the whole of that day,
// and for all-day events only the date part means anything.
func (r *rule) parseUntil(val string, first *availability.Event) error {
	if first.AllDay && len(val) > 8 {
		val = val[:8]
	}
	until, err := parseICalDateTime(val, first.Start.Location())
	r.until, r.untilDate = until, len(val) == 8
	return err
}

// ended reports whether an occurrence is past UNTIL.
func (r *rule) ended(start time.Time) bool {
	switch {
	case r.until.IsZero():
		return false
	case r.untilDate:
		return dayNumber(start) > dayNumber(r.until)
	default:
		return start.After(r.until)
	}
}

// each calls yield with every start the rule produces in [from, to]. It works
// through whole periods (days, weeks, months or years, depending on the frequency),
// picking the matching days from each. work is reduced as it goes; each returns
// false if that runs out before the rule is finished.
func (r *rule) each(first, from, to time.Time, work *int, yield func(time.Time)) bool {
	loc := first.Location()
	firstDay := dayNumber(first)
	period := r.periodOf(firstDay)
	last := r.periodOf(dayNumber(to.In(loc)))

	// COUNT runs from the start of the series, but otherwise the periods before the
	// range don't matter and can be skipped.
	if r.count == 0 {
		if target := r.periodOf(dayNumber(from.In(loc))); target > period {
			period += (target - period) / r.interval * r.interval
		}
	}

	produced := 0
	var days []int
	for ; period <= last; period += r.interval {
		start, end := r.periodDays(period)
		if *work -= end - start; *work < 0 {
			return false
		}

		days = days[:0]
		for day := start; day < end; day++ {
			if r.matches(day) {
				days = append(days, day)
			}
		}

		for i, day := range days {
			if len(r.positions) > 0 && !r.positions[i+1] && !r.positions[i-len(days)] {
				continue
			}
			if day < firstDay {
				continue
			}

			// If DTSTART doesn't match its own rule it isn't counted here. Clients
			// disagree on that; this way errs towards one repeat too many.
			produced++
			if r.count > 0 && produced > r.count {
				return true
			}

			occurrence := first
			if day != firstDay {
				occurrence = onDay(dateOf(day), first)
			}
			if r.ended(occurrence) || occurrence.After(to) {
				return true
			}
			if occurrence.Before(from) {
				continue
			}
			if *work -= occurrenceWork; *work < 0 {
				return false
			}
			yield(occurrence)
		}
	}
	return true
}

// Periods are numbered so that consecutive ones differ by 1. Days are numbered from
// 1 January 1970 and have no zone, so none of this is affected by clock changes.

// periodOf returns the number of the period that contains day.
func (r *rule) periodOf(day int) int {
	switch r.freq {
	case "DAILY":
		return day
	case "WEEKLY":
		return (r.weekStart(day) - r.weekStart(0)) / 7
	case "MONTHLY":
		date := dateOf(day)
		return date.Year()*12 + int(date.Month()) - 1
	default:
		return dateOf(day).Year()
	}
}

// periodDays returns the first day of a period and the first day after it.
func (r *rule) periodDays(period int) (start, end int) {
	switch r.freq {
	case "DAILY":
		return period, period + 1
	case "WEEKLY":
		start = r.weekStart(0) + period*7
		return start, start + 7
	case "MONTHLY":
		first := time.Date(0, time.Month(period+1), 1, 0, 0, 0, 0, time.UTC)
		return dayNumber(first), dayNumber(first.AddDate(0, 1, 0))
	default:
		return dayNumber(time.Date(period, 1, 1, 0, 0, 0, 0, time.UTC)),
			dayNumber(time.Date(period+1, 1, 1, 0, 0, 0, 0, time.UTC))
	}
}

func (r *rule) weekStart(day int) int {
	return day - (int(dateOf(day).Weekday()-r.wkst)+7)%7
}

// matches reports whether the rule's filters select a day.
func (r *rule) matches(day int) bool {
	date := dateOf(day)

	if len(r.months) > 0 && !r.months[int(date.Month())] {
		return false
	}
	if len(r.monthDays) > 0 {
		daysInMonth := time.Date(date.Year(), date.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		if !r.monthDays[date.Day()] && !r.monthDays[date.Day()-daysInMonth-1] {
			return false
		}
	}
	if len(r.weekdays) == 0 || r.weekdays[weekdayNum{day: date.Weekday()}] {
		return true
	}
	if !r.numberedWeekdays {
		return false
	}

	// 2TU counts within the month, or within the year for a yearly rule that
	// doesn't name any months.
	index, length := date.Day()-1, time.Date(date.Year(), date.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if r.freq == "YEARLY" && len(r.months) == 0 {
		index, length = date.YearDay()-1, time.Date(date.Year(), 12, 31, 0, 0, 0, 0, time.UTC).YearDay()
	}
	return r.weekdays[weekdayNum{index/7 + 1, date.Weekday()}] ||
		r.weekdays[weekdayNum{-((length-1-index)/7 + 1), date.Weekday()}]
}

// dayNumber returns the number of t's calendar date in its own zone.
func dayNumber(t time.Time) int {
	y, m, d := t.Date()
	return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

func dateOf(day int) time.Time {
	return time.Unix(int64(day)*86400, 0).UTC()
}
