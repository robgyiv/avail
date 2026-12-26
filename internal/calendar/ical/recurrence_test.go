package ical

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robgyiv/avail/pkg/availability"
	"github.com/robgyiv/avail/pkg/engine"
)

func london(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skipf("Europe/London unavailable: %v", err)
	}
	return loc
}

// vevent builds a VEVENT block from its property lines.
func vevent(lines ...string) string {
	return "BEGIN:VEVENT\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VEVENT\r\n"
}

// parseRange parses data for the dates from first to last inclusive, and returns the
// events with whatever was written to stderr.
func parseRange(t *testing.T, data, first, last string, loc *time.Location) ([]availability.Event, string) {
	t.Helper()
	start, err := time.ParseInLocation("2006-01-02", first, loc)
	if err != nil {
		t.Fatal(err)
	}
	end, err := time.ParseInLocation("2006-01-02", last, loc)
	if err != nil {
		t.Fatal(err)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = w
	events, parseErr := ParseCalendar(data, start, end.AddDate(0, 0, 1).Add(-time.Second))
	os.Stderr = stderr
	w.Close()
	warning, _ := io.ReadAll(r)

	if parseErr != nil {
		t.Fatalf("ParseCalendar() error = %v", parseErr)
	}
	return events, string(warning)
}

// startsIn formats the start of each event in loc, in order.
func startsIn(events []availability.Event, loc *time.Location) []string {
	starts := []string{}
	for _, event := range events {
		starts = append(starts, event.Start.In(loc).Format("2006-01-02 15:04"))
	}
	slices.Sort(starts)
	return starts
}

func assertStarts(t *testing.T, events []availability.Event, loc *time.Location, want ...string) {
	t.Helper()
	if got := startsIn(events, loc); !slices.Equal(got, want) {
		t.Errorf("starts = %q\nwant     %q", got, want)
	}
}

func TestParseCalendar_WeeklyMeetingRepeats(t *testing.T) {
	data := vevent("UID:1@example.com", "DTSTART:20260302T090000Z", "DTEND:20260302T100000Z", "RRULE:FREQ=WEEKLY")

	events, warning := parseRange(t, data, "2026-03-16", "2026-03-20", time.UTC)

	assertStarts(t, events, time.UTC, "2026-03-16 09:00")
	if got := events[0].End.Sub(events[0].Start); got != time.Hour {
		t.Errorf("duration = %v, want 1h", got)
	}
	if warning != "" {
		t.Errorf("unexpected warning %q", warning)
	}
}

// TestParseCalendar_Rules checks which dates a rule selects. Each series is a timed
// event at 09:00 UTC, so only the dates are listed.
func TestParseCalendar_Rules(t *testing.T) {
	tests := []struct {
		name        string
		dtstart     string
		rule        string
		first, last string
		want        []string
	}{
		{"daily", "20260301", "FREQ=DAILY", "2026-03-10", "2026-03-12", []string{"2026-03-10", "2026-03-11", "2026-03-12"}},
		{"daily interval", "20260301", "FREQ=DAILY;INTERVAL=3", "2026-03-08", "2026-03-14", []string{"2026-03-10", "2026-03-13"}},
		{"daily on weekdays", "20260302", "FREQ=DAILY;BYDAY=MO,TU,WE,TH,FR", "2026-03-06", "2026-03-10", []string{"2026-03-06", "2026-03-09", "2026-03-10"}},
		{"daily in one month", "20250101", "FREQ=DAILY;BYMONTH=3", "2026-02-27", "2026-03-02", []string{"2026-03-01", "2026-03-02"}},
		{"weekly interval", "20260302", "FREQ=WEEKLY;INTERVAL=2", "2026-03-09", "2026-03-31", []string{"2026-03-16", "2026-03-30"}},
		{"weekly on several days", "20260302", "FREQ=WEEKLY;BYDAY=MO,WE,FR", "2026-03-16", "2026-03-22", []string{"2026-03-16", "2026-03-18", "2026-03-20"}},
		// The RFC 5545 3.8.5.3 example where only WKST differs.
		{"week starts Monday", "19970805", "FREQ=WEEKLY;INTERVAL=2;COUNT=4;BYDAY=TU,SU;WKST=MO", "1997-08-01", "1997-09-30", []string{"1997-08-05", "1997-08-10", "1997-08-19", "1997-08-24"}},
		{"week starts Sunday", "19970805", "FREQ=WEEKLY;INTERVAL=2;COUNT=4;BYDAY=TU,SU;WKST=SU", "1997-08-01", "1997-09-30", []string{"1997-08-05", "1997-08-17", "1997-08-19", "1997-08-31"}},
		{"monthly", "20260115", "FREQ=MONTHLY", "2026-03-01", "2026-04-30", []string{"2026-03-15", "2026-04-15"}},
		{"monthly interval", "20251115", "FREQ=MONTHLY;INTERVAL=3", "2026-01-01", "2026-06-30", []string{"2026-02-15", "2026-05-15"}},
		{"monthly skips short months", "20260131", "FREQ=MONTHLY", "2026-02-01", "2026-05-31", []string{"2026-03-31", "2026-05-31"}},
		{"second Tuesday", "20260113", "FREQ=MONTHLY;BYDAY=2TU", "2026-03-01", "2026-04-30", []string{"2026-03-10", "2026-04-14"}},
		{"last Friday", "20260130", "FREQ=MONTHLY;BYDAY=-1FR", "2026-03-01", "2026-04-30", []string{"2026-03-27", "2026-04-24"}},
		{"days of the month", "20260101", "FREQ=MONTHLY;BYMONTHDAY=1,-1", "2026-02-01", "2026-03-31", []string{"2026-02-01", "2026-02-28", "2026-03-01", "2026-03-31"}},
		{"Friday the 13th", "20260213", "FREQ=MONTHLY;BYDAY=FR;BYMONTHDAY=13", "2026-03-01", "2026-12-31", []string{"2026-03-13", "2026-11-13"}},
		{"last weekday of the month", "20260130", "FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1", "2026-02-01", "2026-05-31", []string{"2026-02-27", "2026-03-31", "2026-04-30", "2026-05-29"}},
		{"yearly", "20200317", "FREQ=YEARLY", "2025-01-01", "2026-12-31", []string{"2025-03-17", "2026-03-17"}},
		{"yearly on 29 February", "20200229", "FREQ=YEARLY", "2021-01-01", "2028-12-31", []string{"2024-02-29", "2028-02-29"}},
		{"yearly by month and weekday", "20250330", "FREQ=YEARLY;BYMONTH=3,10;BYDAY=-1SU", "2026-01-01", "2026-12-31", []string{"2026-03-29", "2026-10-25"}},
		{"yearly numbered weekday", "19970519", "FREQ=YEARLY;BYDAY=20MO", "1998-01-01", "1999-12-31", []string{"1998-05-18", "1999-05-17"}},
		{"count", "20260302", "FREQ=WEEKLY;COUNT=3", "2026-03-01", "2026-04-30", []string{"2026-03-02", "2026-03-09", "2026-03-16"}},
		{"count starts from the series", "20260302", "FREQ=WEEKLY;COUNT=3", "2026-03-10", "2026-04-30", []string{"2026-03-16"}},
		{"until an instant is inclusive", "20260302", "FREQ=WEEKLY;UNTIL=20260316T090000Z", "2026-03-10", "2026-04-30", []string{"2026-03-16"}},
		{"until just before an occurrence", "20260302", "FREQ=WEEKLY;UNTIL=20260316T085959Z", "2026-03-10", "2026-04-30", nil},
		{"until a date covers that day", "20260302", "FREQ=WEEKLY;UNTIL=20260316", "2026-03-10", "2026-04-30", []string{"2026-03-16"}},
		{"started years ago", "19990104", "FREQ=WEEKLY", "2026-03-16", "2026-03-20", []string{"2026-03-16"}},
		{"ended before the range", "20200106", "FREQ=WEEKLY;UNTIL=20201231T000000Z", "2026-03-16", "2026-03-20", nil},
		{"starts after the range", "20270104", "FREQ=WEEKLY", "2026-03-16", "2026-03-20", nil},
		{"first occurrence outside its own rule", "20260302", "FREQ=WEEKLY;BYDAY=TU", "2026-03-01", "2026-03-11", []string{"2026-03-02", "2026-03-03", "2026-03-10"}},
		{"restated start time", "20260302", "FREQ=WEEKLY;BYHOUR=9;BYMINUTE=0;BYSECOND=0", "2026-03-16", "2026-03-20", []string{"2026-03-16"}},
		{"lower case with trailing separator", "20260302", "freq=weekly;byday=mo;", "2026-03-16", "2026-03-20", []string{"2026-03-16"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := vevent("UID:1@example.com", "DTSTART:"+tt.dtstart+"T090000Z", "DURATION:PT1H", "RRULE:"+tt.rule)
			events, warning := parseRange(t, data, tt.first, tt.last, time.UTC)

			var want []string
			for _, date := range tt.want {
				want = append(want, date+" 09:00")
			}
			assertStarts(t, events, time.UTC, want...)
			if warning != "" {
				t.Errorf("unexpected warning %q", warning)
			}
		})
	}
}

// TestParseCalendar_AddedAndRemovedDates covers EXDATE and RDATE on a weekly 09:00
// London meeting, over the four weeks from 2 March 2026.
func TestParseCalendar_AddedAndRemovedDates(t *testing.T) {
	loc := london(t)

	tests := []struct {
		name  string
		lines []string
		want  []string
	}{
		{
			name:  "EXDATE in the event's zone",
			lines: []string{"EXDATE;TZID=Europe/London:20260309T090000"},
			want:  []string{"2026-03-02 09:00", "2026-03-16 09:00", "2026-03-23 09:00"},
		},
		{
			name:  "EXDATE as the same instant in UTC",
			lines: []string{"EXDATE:20260309T090000Z"},
			want:  []string{"2026-03-02 09:00", "2026-03-16 09:00", "2026-03-23 09:00"},
		},
		{
			name:  "EXDATE lists on several lines",
			lines: []string{"EXDATE;TZID=Europe/London:20260302T090000,20260309T090000", "EXDATE;TZID=Europe/London:20260323T090000"},
			want:  []string{"2026-03-16 09:00"},
		},
		{
			name:  "EXDATE that matches nothing leaves the time busy",
			lines: []string{"EXDATE;TZID=Europe/London:20260309T100000", "EXDATE:rubbish"},
			want:  []string{"2026-03-02 09:00", "2026-03-09 09:00", "2026-03-16 09:00", "2026-03-23 09:00"},
		},
		{
			name:  "folded EXDATE",
			lines: []string{"EXDATE;TZID=Europe/London:20260302T090000,202603\r\n 09T090000,20260316T09\r\n\t0000"},
			want:  []string{"2026-03-23 09:00"},
		},
		{
			name:  "RDATE lists on several lines",
			lines: []string{"EXDATE;TZID=Europe/London:20260309T090000,20260316T090000,20260323T090000", "RDATE;TZID=Europe/London:20260304T140000,20260305T140000", "RDATE:20260306T150000Z"},
			want:  []string{"2026-03-02 09:00", "2026-03-04 14:00", "2026-03-05 14:00", "2026-03-06 15:00"},
		},
		{
			name:  "RDATE that repeats an occurrence adds nothing",
			lines: []string{"RDATE;TZID=Europe/London:20260309T090000"},
			want:  []string{"2026-03-02 09:00", "2026-03-09 09:00", "2026-03-16 09:00", "2026-03-23 09:00"},
		},
		{
			name:  "RDATE given as a date keeps the time of day",
			lines: []string{"RDATE;VALUE=DATE:20260304"},
			want:  []string{"2026-03-02 09:00", "2026-03-04 09:00", "2026-03-09 09:00", "2026-03-16 09:00", "2026-03-23 09:00"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := append([]string{"UID:1@example.com", "DTSTART;TZID=Europe/London:20260302T090000", "DTEND;TZID=Europe/London:20260302T100000", "RRULE:FREQ=WEEKLY"}, tt.lines...)
			events, warning := parseRange(t, vevent(lines...), "2026-03-02", "2026-03-28", loc)
			assertStarts(t, events, loc, tt.want...)
			if warning != "" {
				t.Errorf("unexpected warning %q", warning)
			}
		})
	}
}

func TestParseCalendar_RDatePeriods(t *testing.T) {
	data := vevent("UID:1@example.com", "DTSTART:20260302T090000Z", "DURATION:PT1H",
		"RDATE;VALUE=PERIOD:20260303T090000Z/20260303T120000Z,20260304T090000Z/PT2H")

	events, _ := parseRange(t, data, "2026-03-03", "2026-03-04", time.UTC)

	assertStarts(t, events, time.UTC, "2026-03-03 09:00", "2026-03-04 09:00")
	for i, want := range []time.Duration{3 * time.Hour, 2 * time.Hour} {
		if got := events[i].End.Sub(events[i].Start); got != want {
			t.Errorf("event %d lasts %v, want %v", i, got, want)
		}
	}
}

func TestParseCalendar_FoldedRule(t *testing.T) {
	for name, fold := range map[string]string{"CRLF and space": "\r\n ", "CRLF and tab": "\r\n\t", "LF and space": "\n ", "LF and tab": "\n\t"} {
		t.Run(name, func(t *testing.T) {
			data := vevent("UID:1@example.com", "DTSTART:20260302T090000Z", "RRULE:FREQ=WEEKLY;BYDAY=MO,"+fold+"WE,F"+fold+"R")
			events, _ := parseRange(t, data, "2026-03-16", "2026-03-22", time.UTC)
			assertStarts(t, events, time.UTC, "2026-03-16 09:00", "2026-03-18 09:00", "2026-03-20 09:00")
		})
	}
}

// TestParseCalendar_ChangedOccurrences covers RECURRENCE-ID on a weekly Monday 09:00
// meeting, looking only at the week of 16 March 2026.
func TestParseCalendar_ChangedOccurrences(t *testing.T) {
	loc := london(t)
	series := vevent("UID:1@example.com", "DTSTART;TZID=Europe/London:20260302T090000", "DTEND;TZID=Europe/London:20260302T100000", "RRULE:FREQ=WEEKLY")
	changeFor := func(uid, recurrenceID, start string, extra ...string) string {
		return vevent(append([]string{"UID:" + uid, recurrenceID, "DTSTART;TZID=Europe/London:" + start, "DURATION:PT1H"}, extra...)...)
	}
	const (
		id     = "1@example.com"
		on9th  = "RECURRENCE-ID;TZID=Europe/London:20260309T090000"
		on16th = "RECURRENCE-ID;TZID=Europe/London:20260316T090000"
	)

	tests := []struct {
		name string
		data string
		want []string
	}{
		{"moved within the range", series + changeFor(id, on16th, "20260317T140000"), []string{"2026-03-17 14:00"}},
		{"change listed before the series", changeFor(id, on16th, "20260317T140000") + series, []string{"2026-03-17 14:00"}},
		{"identified in UTC", series + changeFor(id, "RECURRENCE-ID:20260316T090000Z", "20260317T140000"), []string{"2026-03-17 14:00"}},
		{"moved into the range", series + changeFor(id, on9th, "20260318T140000"), []string{"2026-03-16 09:00", "2026-03-18 14:00"}},
		{"moved out of the range", series + changeFor(id, on16th, "20260324T140000"), []string{}},
		{"cancelled", series + changeFor(id, on16th, "20260316T090000", "STATUS:CANCELLED"), []string{}},
		{"cancelled without a start", series + vevent("UID:"+id, on16th, "STATUS:CANCELLED"), []string{}},
		{"other series are unaffected", series + changeFor("2@example.com", on16th, "20260317T140000"), []string{"2026-03-16 09:00", "2026-03-17 14:00"}},
		{"newest of two changes wins", series + changeFor(id, on16th, "20260318T140000", "SEQUENCE:2") + changeFor(id, on16th, "20260317T140000", "SEQUENCE:1"), []string{"2026-03-18 14:00"}},
		{"unreadable change keeps the original", series + changeFor(id, on16th, "rubbish"), []string{"2026-03-16 09:00"}},
		{"alarm with its own UID", series + changeFor(id, on16th, "20260317T140000") + strings.Replace(series, "UID:", "BEGIN:VALARM\r\nUID:alarm\r\nEND:VALARM\r\nUID:", 1), []string{"2026-03-17 14:00"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, warning := parseRange(t, tt.data, "2026-03-16", "2026-03-22", loc)
			assertStarts(t, events, loc, tt.want...)
			if warning != "" {
				t.Errorf("unexpected warning %q", warning)
			}
		})
	}

	t.Run("this and all later occurrences warns", func(t *testing.T) {
		data := series + changeFor(id, "RECURRENCE-ID;RANGE=THISANDFUTURE;TZID=Europe/London:20260309T090000", "20260309T140000")
		events, warning := parseRange(t, data, "2026-03-09", "2026-03-20", loc)
		assertStarts(t, events, loc, "2026-03-09 14:00", "2026-03-16 09:00")
		if warning == "" {
			t.Error("no warning, want one")
		}
	})

	t.Run("without UIDs events don't affect each other", func(t *testing.T) {
		data := strings.ReplaceAll(series+changeFor(id, on16th, "20260317T140000"), "UID:"+id+"\r\n", "")
		events, _ := parseRange(t, data, "2026-03-16", "2026-03-22", loc)
		assertStarts(t, events, loc, "2026-03-16 09:00", "2026-03-17 14:00")
	})
}

// TestParseCalendar_ClockChanges checks that a 09:00 London meeting stays at 09:00
// London time over both UK clock changes in 2026 (29 March and 25 October).
func TestParseCalendar_ClockChanges(t *testing.T) {
	loc := london(t)

	tests := []struct {
		name        string
		dtstart     string
		first, last string
		wantUTC     []string
	}{
		{"clocks go forward", "20260323T090000", "2026-03-23", "2026-03-30", []string{"2026-03-23 09:00", "2026-03-30 08:00"}},
		{"clocks go back", "20261019T090000", "2026-10-19", "2026-10-26", []string{"2026-10-19 08:00", "2026-10-26 09:00"}},
	}

	for _, tt := range tests {
		// The user's own zone must make no difference to when the meeting is.
		for _, userLoc := range []*time.Location{loc, melbourne(t)} {
			t.Run(tt.name+" for a user in "+userLoc.String(), func(t *testing.T) {
				data := vevent("UID:1@example.com", "DTSTART;TZID=Europe/London:"+tt.dtstart, "DURATION:PT1H", "RRULE:FREQ=WEEKLY")
				events, _ := parseRange(t, data, tt.first, tt.last, userLoc)
				assertStarts(t, events, time.UTC, tt.wantUTC...)
			})
		}
	}
}

func TestParseCalendar_OverlapsStartOfRange(t *testing.T) {
	// 22:00 on Sunday to 02:00 on Monday, for a range that starts on a Monday.
	data := vevent("UID:1@example.com", "DTSTART:20260301T220000Z", "DURATION:PT4H", "RRULE:FREQ=WEEKLY")
	events, _ := parseRange(t, data, "2026-03-16", "2026-03-20", time.UTC)
	assertStarts(t, events, time.UTC, "2026-03-15 22:00")
}

func TestParseCalendar_RepeatingAllDayEvent(t *testing.T) {
	loc := london(t)
	data := vevent("UID:1@example.com", "DTSTART;VALUE=DATE:20260301", "DTEND;VALUE=DATE:20260303", "RRULE:FREQ=WEEKLY;UNTIL=20260405", "EXDATE;VALUE=DATE:20260315", "RDATE;VALUE=DATE:20260318")

	events, warning := parseRange(t, data, "2026-03-13", "2026-04-30", loc)

	// The occurrence on 29 March spans the clock change and must still last two days.
	assertStarts(t, events, loc, "2026-03-18 00:00", "2026-03-22 00:00", "2026-03-29 00:00", "2026-04-05 00:00")
	for _, event := range events {
		if !event.AllDay {
			t.Errorf("AllDay = false for %v, want true", event.Start)
		}
		if want := event.Start.AddDate(0, 0, 2); !event.End.Equal(want) {
			t.Errorf("end = %v, want %v", event.End, want)
		}
	}
	if warning != "" {
		t.Errorf("unexpected warning %q", warning)
	}
}

func TestParseCalendar_UnreadableRule(t *testing.T) {
	rules := []string{
		"RRULE:rubbish",
		"RRULE:",
		"RRULE:INTERVAL=2",
		"RRULE:FREQ=FORTNIGHTLY",
		"RRULE:FREQ=HOURLY",
		"RRULE:FREQ=WEEKLY;INTERVAL=0",
		"RRULE:FREQ=WEEKLY;INTERVAL=-1",
		"RRULE:FREQ=WEEKLY;COUNT=0",
		"RRULE:FREQ=WEEKLY;COUNT=99999999999999999999",
		"RRULE:FREQ=WEEKLY;UNTIL=soon",
		"RRULE:FREQ=WEEKLY;COUNT=2;UNTIL=20260401",
		"RRULE:FREQ=WEEKLY;FREQ=DAILY",
		"RRULE:FREQ=WEEKLY;WKST=XX",
		"RRULE:FREQ=WEEKLY;BYDAY=XX",
		"RRULE:FREQ=WEEKLY;BYDAY=",
		"RRULE:FREQ=WEEKLY;BYDAY=2MO",
		"RRULE:FREQ=WEEKLY;BYMONTHDAY=1",
		"RRULE:FREQ=MONTHLY;BYDAY=0MO",
		"RRULE:FREQ=MONTHLY;BYDAY=99MO",
		"RRULE:FREQ=MONTHLY;BYMONTHDAY=32",
		"RRULE:FREQ=MONTHLY;BYSETPOS=1",
		"RRULE:FREQ=YEARLY;BYMONTH=13",
		"RRULE:FREQ=YEARLY;BYYEARDAY=100",
		"RRULE:FREQ=YEARLY;BYWEEKNO=20",
		"RRULE:FREQ=DAILY;BYHOUR=9,17",
		"RDATE:rubbish",
		"RDATE;VALUE=PERIOD:20260304T090000Z/rubbish",
	}

	for _, line := range rules {
		t.Run(line, func(t *testing.T) {
			data := vevent("UID:secret-uid@example.com", "DTSTART:20260302T090000Z", "DURATION:PT1H", "SUMMARY:Secret title", "LOCATION:Secret place", line)
			events, warning := parseRange(t, data, "2026-03-02", "2026-03-31", time.UTC)

			assertStarts(t, events, time.UTC, "2026-03-02 09:00")
			if !strings.Contains(warning, "repeats may be missing") {
				t.Errorf("warning = %q, want one about missing repeats", warning)
			}
			_, value, _ := strings.Cut(line, ":")
			for _, detail := range []string{"ecret", "example.com", "2026", value} {
				if detail != "" && strings.Contains(warning, detail) {
					t.Errorf("warning %q leaks %q", warning, detail)
				}
			}
		})
	}
}

// TestParseCalendar_HostileRules checks that no rule takes long, however it's
// written, and that giving up on one is reported.
func TestParseCalendar_HostileRules(t *testing.T) {
	repeat := func(n int, lines ...string) string {
		return strings.Repeat(vevent(lines...), n)
	}

	tests := []struct {
		name        string
		data        string
		wantWarning bool
	}{
		{"every second", repeat(1, "DTSTART:20200101T000000Z", "RRULE:FREQ=SECONDLY"), true},
		{"endless from year 1", repeat(1, "DTSTART:00010101T000000Z", "RRULE:FREQ=DAILY"), false},
		{"huge count from year 1", repeat(1, "DTSTART:00010101T000000Z", "RRULE:FREQ=DAILY;COUNT=2000000000"), false},
		{"huge interval", repeat(1, "DTSTART:20200101T000000Z", "RRULE:FREQ=YEARLY;INTERVAL=9223372036854775807"), false},
		{"date that never comes", repeat(1, "DTSTART:20200101T000000Z", "RRULE:FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=30;COUNT=5"), false},
		{"very long list", repeat(1, "DTSTART:00010101T000000Z", "RRULE:FREQ=DAILY;COUNT=2000000000;BYMONTHDAY=1"+strings.Repeat(",2", 1_000_000)), false},
		{"many slow rules", repeat(2000, "DTSTART:00010101T000000Z", "RRULE:FREQ=YEARLY;COUNT=2000000000;BYDAY=1MO,-1FR"), true},
		{"occurrences that last centuries", repeat(200, "DTSTART:00010101T000000Z", "DTEND:20300101T000000Z", "RRULE:FREQ=DAILY"), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			began := time.Now()
			events, warning := parseRange(t, tt.data, "2026-03-02", "2026-03-08", time.UTC)
			elapsed := time.Since(began)
			t.Logf("%d events in %v", len(events), elapsed)

			if elapsed > 20*time.Second {
				t.Errorf("took %v", elapsed)
			}
			if len(events) > maxWork/occurrenceWork+2000 {
				t.Errorf("produced %d events", len(events))
			}
			if (warning != "") != tt.wantWarning {
				t.Errorf("warning = %q, want one: %v", warning, tt.wantWarning)
			}
		})
	}
}

// TestRepeatingMeetingBlocksAvailability follows a weekly meeting from an .ics file
// through to the free time that's offered in a later week.
func TestRepeatingMeetingBlocksAvailability(t *testing.T) {
	loc := london(t)
	data := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" +
		vevent("UID:1@example.com", "DTSTART;TZID=Europe/London:20260302T110000", "DTEND;TZID=Europe/London:20260302T120000", "RRULE:FREQ=WEEKLY", "SUMMARY:Team meeting") +
		"END:VCALENDAR\r\n"

	// Four weeks later, just after the clocks go forward.
	events, _ := parseRange(t, data, "2026-03-30", "2026-03-30", loc)
	monday := time.Date(2026, 3, 30, 0, 0, 0, 0, loc)
	blocks := engine.CalculateAvailability(events, monday, monday.AddDate(0, 0, 1),
		availability.WorkHours{Start: 9 * time.Hour, End: 17 * time.Hour}, 30*time.Minute, 0)

	got := []string{}
	for _, block := range blocks {
		got = append(got, fmt.Sprintf("%s-%s", block.Start.In(loc).Format("15:04"), block.End.In(loc).Format("15:04")))
	}
	if want := []string{"09:00-11:00", "12:00-17:00"}; !slices.Equal(got, want) {
		t.Errorf("free blocks = %q, want %q", got, want)
	}
}

func transpTestRange() (time.Time, time.Time) {
	return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
}

func TestParseCalendar_TransparentAndCancelledDontBlock(t *testing.T) {
	data := "BEGIN:VCALENDAR\r\n" +
		"BEGIN:VEVENT\r\nUID:a\r\nDTSTART:20260310T100000Z\r\nDTEND:20260310T110000Z\r\nTRANSP:TRANSPARENT\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:b\r\nDTSTART:20260311T100000Z\r\nDTEND:20260311T110000Z\r\nSTATUS:CANCELLED\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:c\r\nDTSTART:20260312T100000Z\r\nDTEND:20260312T110000Z\r\nTRANSP:OPAQUE\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	s, e := transpTestRange()
	events, err := ParseCalendar(data, s, e)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Start.Day() != 12 {
		t.Fatalf("want only the opaque event, got %v", events)
	}
}

func TestParseCalendar_TransparentOverrideRemovesOriginal(t *testing.T) {
	data := "BEGIN:VCALENDAR\r\n" +
		"BEGIN:VEVENT\r\nUID:s\r\nDTSTART:20260302T100000Z\r\nDTEND:20260302T110000Z\r\nRRULE:FREQ=DAILY;COUNT=3\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:s\r\nRECURRENCE-ID:20260303T100000Z\r\nDTSTART:20260303T100000Z\r\nDTEND:20260303T110000Z\r\nTRANSP:TRANSPARENT\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:s\r\nRECURRENCE-ID:20260304T100000Z\r\nDTSTART:20260304T100000Z\r\nDTEND:20260304T110000Z\r\nSTATUS:CANCELLED\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	s, e := transpTestRange()
	events, err := ParseCalendar(data, s, e)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Start.Day() != 2 {
		t.Fatalf("want only the 2nd, got %v", events)
	}
}
