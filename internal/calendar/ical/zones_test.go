package ical

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// vtimezone builds a VTIMEZONE block with UK clock changes, written the way Outlook
// does, for a zone whose winter offset is hours ahead of UTC.
func vtimezone(tzid string, hours int) string {
	return strings.Join([]string{
		"BEGIN:VTIMEZONE",
		"TZID:" + tzid,
		"BEGIN:STANDARD",
		"DTSTART:16010101T020000",
		fmt.Sprintf("TZOFFSETFROM:%+03d00", hours+1),
		fmt.Sprintf("TZOFFSETTO:%+03d00", hours),
		"RRULE:FREQ=YEARLY;INTERVAL=1;BYDAY=-1SU;BYMONTH=10",
		"END:STANDARD",
		"BEGIN:DAYLIGHT",
		"DTSTART:16010101T010000",
		fmt.Sprintf("TZOFFSETFROM:%+03d00", hours),
		fmt.Sprintf("TZOFFSETTO:%+03d00", hours+1),
		"RRULE:FREQ=YEARLY;INTERVAL=1;BYDAY=-1SU;BYMONTH=3",
		"END:DAYLIGHT",
		"END:VTIMEZONE",
		"",
	}, "\r\n")
}

// TestParseCalendar_ZoneNames checks a weekly 09:00 meeting for a user in Melbourne,
// so that a zone that isn't recognised shows up as a wrong time.
func TestParseCalendar_ZoneNames(t *testing.T) {
	const (
		winter = "2026-03-23 09:00"
		summer = "2026-03-30 08:00" // the UK clocks go forward on 29 March
	)
	// Without a usable zone, 09:00 is read as Melbourne time (UTC+11 in March).
	fallback := []string{"2026-03-22 22:00", "2026-03-29 22:00"}
	brokenZone := strings.Replace(vtimezone("Office", 0), "TZOFFSETTO:+0000", "TZOFFSETTO:rubbish", 1)

	tests := []struct {
		name       string
		definition string
		param      string
		want       []string
	}{
		{"Windows name", "", "TZID=GMT Standard Time", []string{winter, summer}},
		{"quoted Windows name", "", `TZID="GMT Standard Time"`, []string{winter, summer}},
		{"defined in the calendar", vtimezone("Customized Time Zone", 0), "TZID=Customized Time Zone", []string{winter, summer}},
		{"defined with another offset", vtimezone("Office", 2), "TZID=Office", []string{"2026-03-23 07:00", "2026-03-30 06:00"}},
		{"quoted name with a colon", vtimezone("(UTC+00:00) Dublin, London", 0), `TZID="(UTC+00:00) Dublin, London"`, []string{winter, summer}},
		{"unquoted name with a colon", vtimezone("(UTC+00:00) Dublin, London", 0), "TZID=(UTC+00:00) Dublin, London", []string{winter, summer}},
		{"unquoted colon then another parameter", vtimezone("(UTC+00:00) Dublin", 0), "TZID=(UTC+00:00) Dublin;VALUE=DATE-TIME", []string{winter, summer}},
		{"escaped comma in the definition", vtimezone(`(UTC+00:00) Dublin\, London`, 0), `TZID="(UTC+00:00) Dublin, London"`, []string{winter, summer}},
		{"known name beats the calendar's definition", vtimezone("Europe/London", 5), "TZID=Europe/London", []string{winter, summer}},
		{"unknown name with a colon keeps the event", "", "TZID=(UTC+00:00) Dublin", fallback},
		{"unreadable definition", brokenZone, "TZID=Office", fallback},
		{"empty definition", "BEGIN:VTIMEZONE\r\nTZID:Office\r\nEND:VTIMEZONE\r\n", "TZID=Office", fallback},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The definition comes last, as nothing requires it to come first.
			data := vevent("UID:1@example.com", "DTSTART;"+tt.param+":20260302T090000", "DURATION:PT1H", "RRULE:FREQ=WEEKLY") + tt.definition
			events, _ := parseRange(t, data, "2026-03-22", "2026-03-31", melbourne(t))
			assertStarts(t, events, time.UTC, tt.want...)
		})
	}
}

// TestParseCalendar_ZoneNameWithColonOnEveryProperty checks lists and identifiers,
// not just DTSTART.
func TestParseCalendar_ZoneNameWithColonOnEveryProperty(t *testing.T) {
	const tz = ";TZID=(UTC+00:00) Dublin, London:"
	data := vtimezone("(UTC+00:00) Dublin, London", 0) +
		vevent("UID:1@example.com", "DTSTART"+tz+"20260302T090000", "DTEND"+tz+"20260302T100000", "RRULE:FREQ=WEEKLY",
			"EXDATE"+tz+"20260309T090000,20260316T090000", "RDATE"+tz+"20260311T090000,20260312T090000") +
		vevent("UID:1@example.com", "RECURRENCE-ID"+tz+"20260323T090000", "DTSTART"+tz+"20260324T150000", "DURATION:PT1H")

	events, warning := parseRange(t, data, "2026-03-02", "2026-03-27", london(t))

	assertStarts(t, events, time.UTC, "2026-03-02 09:00", "2026-03-11 09:00", "2026-03-12 09:00", "2026-03-24 15:00")
	if warning != "" {
		t.Errorf("unexpected warning %q", warning)
	}
}

// TestZoneDefinitions compares zones read from VTIMEZONE with the real ones.
func TestZoneDefinitions(t *testing.T) {
	newYork := []string{
		// Two eras, with UNTIL and RDATE, as Apple and Google write them.
		"BEGIN:DAYLIGHT", "TZOFFSETFROM:-0500", "TZOFFSETTO:-0400", "DTSTART:19870405T020000", "RRULE:FREQ=YEARLY;UNTIL=20060402T070000Z;BYMONTH=4;BYDAY=1SU", "END:DAYLIGHT",
		"BEGIN:STANDARD", "TZOFFSETFROM:-0400", "TZOFFSETTO:-0500", "DTSTART:19871025T020000", "RRULE:FREQ=YEARLY;UNTIL=20061029T060000Z;BYMONTH=10;BYDAY=-1SU", "END:STANDARD",
		"BEGIN:DAYLIGHT", "TZOFFSETFROM:-0500", "TZOFFSETTO:-0400", "DTSTART:20070311T020000", "RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU", "END:DAYLIGHT",
		"BEGIN:STANDARD", "TZOFFSETFROM:-0400", "TZOFFSETTO:-0500", "DTSTART:20071104T020000", "RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU", "END:STANDARD",
	}
	tests := []struct {
		name  string
		lines []string
		same  string // IANA zone it must match
		from  int    // first year to compare
	}{
		{"two eras", newYork, "America/New_York", 1988},
		{"no clock changes", []string{"BEGIN:STANDARD", "DTSTART:16010101T000000", "TZOFFSETFROM:+0530", "TZOFFSETTO:+0530", "END:STANDARD"}, "Asia/Kolkata", 1970},
		{"changes listed by date", []string{
			"BEGIN:STANDARD", "DTSTART:20251026T020000", "TZOFFSETFROM:+0100", "TZOFFSETTO:+0000", "RDATE:20261025T020000", "END:STANDARD",
			"BEGIN:DAYLIGHT", "DTSTART:20260329T010000", "TZOFFSETFROM:+0000", "TZOFFSETTO:+0100", "END:DAYLIGHT",
		}, "Europe/London", 2026},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want, err := time.LoadLocation(tt.same)
			if err != nil {
				t.Skip(err)
			}
			data := "BEGIN:VTIMEZONE\r\nTZID:Office\r\n" + strings.Join(tt.lines, "\r\n") + "\r\nEND:VTIMEZONE\r\n"
			end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
			work := maxWork
			got := newZones(data, time.UTC, end, &work).location("Office")

			for at := time.Date(tt.from, 1, 2, 0, 30, 0, 0, time.UTC); at.Before(end); at = at.Add(time.Hour) {
				if g, w := at.In(got).Format(time.DateTime), at.In(want).Format(time.DateTime); g != w {
					t.Fatalf("%v = %s, want %s", at, g, w)
				}
			}
		})
	}
}

func TestWindowsZonesLoad(t *testing.T) {
	for windows, iana := range windowsZones {
		if _, err := time.LoadLocation(iana); err != nil {
			t.Errorf("%s: %v", windows, err)
		}
	}
}

// TestParseCalendar_HostileZones checks that zone definitions share the work limit.
func TestParseCalendar_HostileZones(t *testing.T) {
	var data strings.Builder
	for i := range 50_000 {
		name := fmt.Sprintf("Zone %d", i)
		data.WriteString(vtimezone(name, 0))
		data.WriteString(vevent("DTSTART;TZID="+name+":20260302T090000", "DURATION:PT1H"))
	}

	began := time.Now()
	events, _ := parseRange(t, data.String(), "2026-03-01", "2026-03-03", time.UTC)
	t.Logf("%d events in %v", len(events), time.Since(began))

	if len(events) != 50_000 {
		t.Errorf("got %d events, want all of them kept", len(events))
	}
	if elapsed := time.Since(began); elapsed > 20*time.Second {
		t.Errorf("took %v", elapsed)
	}
}

func TestParseCalendar_UnknownZoneWarning(t *testing.T) {
	loc := london(t)
	timed := func(tzid, start string, extra ...string) string {
		return vevent(append([]string{"UID:secret-uid", "SUMMARY:Secret title", "DTSTART;TZID=" + tzid + ":" + start, "DURATION:PT1H"}, extra...)...)
	}
	var many strings.Builder
	for i := range 8 {
		many.WriteString(timed(fmt.Sprintf("Zone %d", i), "20260316T090000"))
	}

	tests := []struct {
		name string
		data string
		want []string // text the warning must contain; no warning if empty
		not  []string
	}{
		{"names the zone and the one used instead", timed("Office", "20260316T090000"), []string{`"Office"`, "Europe/London"}, nil},
		{"unreadable definition", timed("Office", "20260316T090000") + "BEGIN:VTIMEZONE\r\nTZID:Office\r\nEND:VTIMEZONE\r\n", []string{`"Office"`}, nil},
		{"each zone is named once", timed("Office", "20260316T090000") + timed("Office", "20260317T090000") + timed("Annex", "20260317T090000"), []string{`: "Office", "Annex".`}, nil},
		{"repeating event from years ago", timed("Office", "20200106T090000", "RRULE:FREQ=WEEKLY"), []string{`"Office"`}, nil},
		{"just before the range, so perhaps really in it", timed("Office", "20260315T140000"), []string{`"Office"`}, nil},
		{"just after the range, so perhaps really in it", timed("Office", "20260321T040000"), []string{`"Office"`}, nil},
		{"repeat just after the range", timed("Office", "20260314T040000", "RRULE:FREQ=WEEKLY"), []string{`"Office"`}, nil},
		{"long list is cut short", many.String(), []string{`"Zone 0"`, `"Zone 4"`, "3 more"}, []string{`"Zone 5"`}},
		{"long name is cut short", timed(strings.Repeat("é", 500), "20260316T090000"), []string{strings.Repeat("é", 60) + `…"`}, []string{strings.Repeat("é", 61)}},
		{"control characters are escaped", timed("Off\x1b[31mice\u202e", "20260316T090000"), []string{`"Off\x1b[31mice\u202e"`}, []string{"\x1b", "\u202e"}},

		{"finished event", timed("Office", "20200106T090000"), nil, nil},
		{"finished series", timed("Office", "20200106T090000", "RRULE:FREQ=WEEKLY;COUNT=3"), nil, nil},
		{"all-day event", vevent("DTSTART;VALUE=DATE;TZID=Office:20260316"), nil, nil},
		{"recognised zone", timed("GMT Standard Time", "20260316T090000"), nil, nil},
		{"no zone", vevent("DTSTART:20260316T090000"), nil, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, warning := parseRange(t, tt.data, "2026-03-16", "2026-03-20", loc)
			if len(tt.want) == 0 && warning != "" {
				t.Errorf("unexpected warning %q", warning)
			}
			for _, text := range tt.want {
				if !strings.Contains(warning, text) {
					t.Errorf("warning %q doesn't contain %q", warning, text)
				}
			}
			for _, text := range append(tt.not, "ecret") {
				if strings.Contains(warning, text) {
					t.Errorf("warning %q contains %q", warning, text)
				}
			}
		})
	}
}
