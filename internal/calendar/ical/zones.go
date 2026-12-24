package ical

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robgyiv/avail/pkg/availability"
)

// zones finds the time zones that a calendar's TZID parameters name.
type zones struct {
	// defaultLoc is the user's zone, used where a value names no zone or one that
	// can't be found. That keeps the event, and the busy time it represents, rather
	// than dropping it.
	defaultLoc *time.Location

	definitions map[string]string         // VTIMEZONE blocks by TZID
	found       map[string]*time.Location // results so far; nil if a name can't be found
	until       time.Time                 // how far ahead they need to reach
	work        *int                      // what remains of the calendar's maxWork

	// missing lists the names that couldn't be found since it was last cleared.
	missing []string
}

var (
	vtimezonePattern  = regexp.MustCompile(`(?i)BEGIN:VTIMEZONE[\s\S]*?END:VTIMEZONE`)
	observancePattern = regexp.MustCompile(`(?i)BEGIN:(?:STANDARD|DAYLIGHT)[\s\S]*?END:(?:STANDARD|DAYLIGHT)`)
	offsetPattern     = regexp.MustCompile(`^([+-])(\d{2})(\d{2})(\d{2})?$`)

	tzidPattern       = propertyPattern("TZID")
	offsetFromPattern = propertyPattern("TZOFFSETFROM")
	offsetToPattern   = propertyPattern("TZOFFSETTO")
)

// newZones indexes the VTIMEZONE blocks in unfolded iCalendar data.
func newZones(data string, defaultLoc *time.Location, until time.Time, work *int) *zones {
	z := &zones{
		defaultLoc:  defaultLoc,
		definitions: make(map[string]string),
		found:       make(map[string]*time.Location),
		until:       until,
		work:        work,
	}
	for _, block := range vtimezonePattern.FindAllString(data, -1) {
		if tzid := findProperty(block, tzidPattern); tzid != nil {
			// Commas are escaped here but not in the parameters that refer to it.
			name := strings.Trim(unescapeICalText(tzid.value), `"`)
			if _, found := z.definitions[name]; !found {
				z.definitions[name] = block
			}
		}
	}
	return z
}

// location returns the zone named by a TZID parameter. A name that Go or Windows
// knows is preferred to the calendar's own definition, which is often approximate.
func (z *zones) location(tzid string) *time.Location {
	if tzid == "" {
		return z.defaultLoc
	}
	loc, tried := z.found[tzid]
	if !tried {
		if *z.work -= zoneWork; *z.work > 0 {
			loc = namedLocation(tzid)
			if definition, defined := z.definitions[tzid]; loc == nil && defined {
				loc, _ = z.build(definition) // nil if it can't be read
			}
		}
		z.found[tzid] = loc
	}
	if loc == nil {
		z.missing = append(z.missing, tzid)
		return z.defaultLoc
	}
	return loc
}

// describeZones lists zone names for a warning. They can come from anyone's calendar,
// so it limits their length and escapes anything that could disrupt a terminal.
func describeZones(names []string) string {
	const maxNames, maxLength = 5, 60

	var quoted []string
	for _, name := range names[:min(len(names), maxNames)] {
		if runes := []rune(name); len(runes) > maxLength {
			name = string(runes[:maxLength]) + "…"
		}
		quoted = append(quoted, strconv.Quote(name))
	}
	list := strings.Join(quoted, ", ")
	if extra := len(names) - maxNames; extra > 0 {
		list += fmt.Sprintf(" and %d more", extra)
	}
	return list
}

// namedLocation returns the location for a well-known zone name, or nil.
func namedLocation(tzid string) *time.Location {
	if loc, err := time.LoadLocation(tzid); err == nil {
		return loc
	}
	if iana, found := windowsZones[tzid]; found {
		if loc, err := time.LoadLocation(iana); err == nil {
			return loc
		}
	}

	// Some clients prefix the IANA name, either with a leading "/" for global ids
	// or with a vendor path like "/mozilla.org/20050126_1/Europe/Berlin".
	trimmed := strings.Trim(tzid, "/")
	if loc, err := time.LoadLocation(trimmed); err == nil {
		return loc
	}
	if segments := strings.Split(trimmed, "/"); len(segments) > 2 {
		suffix := strings.Join(segments[len(segments)-2:], "/")
		if loc, err := time.LoadLocation(suffix); err == nil {
			return loc
		}
	}
	return nil
}

// transition is a moment when a zone's offset from UTC, in seconds, changes.
type transition struct {
	at       int64
	from, to int
}

// build turns a VTIMEZONE block into a location. It lists the clock changes since
// 1970; earlier times may be out, which no one's availability depends on. Nothing is
// returned if any part can't be read, as half a zone would be wrong half the year.
func (z *zones) build(definition string) (*time.Location, error) {
	since := time.Unix(0, 0)
	var transitions []transition

	for _, block := range observancePattern.FindAllString(definition, -1) {
		from, err := parseOffset(findProperty(block, offsetFromPattern))
		if err != nil {
			return nil, err
		}
		to, err := parseOffset(findProperty(block, offsetToPattern))
		if err != nil {
			return nil, err
		}
		add := func(at time.Time) {
			transitions = append(transitions, transition{at.Unix(), from, to})
		}

		// Clock changes are given in the local time in force just before them.
		before := time.FixedZone("", from)
		dtstart := findProperty(block, dtstartPattern)
		if dtstart == nil {
			return nil, fmt.Errorf("missing DTSTART")
		}
		start, err := parseICalDateTime(dtstart.value, before)
		if err != nil {
			return nil, err
		}
		add(start)

		for _, prop := range findProperties(block, rdatePattern) {
			for _, value := range strings.Split(prop.value, ",") {
				at, err := parseICalDateTime(value, before)
				if err != nil {
					return nil, err
				}
				add(at)
			}
		}
		for _, prop := range findProperties(block, rrulePattern) {
			r, err := parseRule(prop.value, &availability.Event{Start: start})
			if err != nil {
				return nil, err
			}
			if !r.each(start, since, z.until, z.work, add) {
				return nil, fmt.Errorf("too much work")
			}
		}
	}

	return newLocation(transitions)
}

// parseOffset parses a UTC offset such as +0100 into seconds.
func parseOffset(prop *icalProperty) (int, error) {
	if prop == nil {
		return 0, fmt.Errorf("missing UTC offset")
	}
	match := offsetPattern.FindStringSubmatch(prop.value)
	if match == nil {
		return 0, fmt.Errorf("invalid UTC offset")
	}
	hours, _ := strconv.Atoi(match[2])
	minutes, _ := strconv.Atoi(match[3])
	seconds, _ := strconv.Atoi(match[4]) // 0 if absent
	if hours > 23 || minutes > 59 || seconds > 59 {
		return 0, fmt.Errorf("invalid UTC offset")
	}
	offset := hours*3600 + minutes*60 + seconds
	if match[1] == "-" {
		offset = -offset
	}
	return offset, nil
}

// newLocation builds a location from its clock changes. The only way to give Go a
// zone with changing offsets is in the TZif format (RFC 8536) that the time zone
// database uses, so this writes the minimum that format allows.
func newLocation(transitions []transition) (*time.Location, error) {
	if len(transitions) == 0 {
		return nil, fmt.Errorf("no offsets defined")
	}
	slices.SortStableFunc(transitions, func(a, b transition) int {
		switch {
		case a.at < b.at:
			return -1
		case a.at > b.at:
			return 1
		}
		return 0
	})
	// State the offset before the first change, or Go has to guess it.
	first := transitions[0]
	transitions = slices.Insert(transitions, 0, transition{at: first.at - 1, to: first.from})

	var offsets []int
	var times, indexes, types []byte
	for _, t := range transitions {
		index := slices.Index(offsets, t.to)
		if index < 0 {
			index = len(offsets)
			if index > 255 {
				return nil, fmt.Errorf("too many offsets")
			}
			offsets = append(offsets, t.to)
			types = binary.BigEndian.AppendUint32(types, uint32(int32(t.to)))
			types = append(types, 0, 0) // not marked as daylight saving; first abbreviation
		}
		times = binary.BigEndian.AppendUint64(times, uint64(t.at))
		indexes = append(indexes, byte(index))
	}

	header := func(changes, types, abbreviation int) []byte {
		h := append([]byte("TZif2"), make([]byte, 15)...)
		for _, count := range []int{0, 0, 0, changes, types, abbreviation} {
			h = binary.BigEndian.AppendUint32(h, uint32(count))
		}
		return h
	}
	// An empty 32-bit section, then the 64-bit one, with a single blank abbreviation.
	data := slices.Concat(header(0, 0, 0), header(len(transitions), len(offsets), 1),
		times, indexes, types, []byte{0})
	return time.LoadLocationFromTZData("", data)
}
