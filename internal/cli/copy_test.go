package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/robgyiv/avail/pkg/availability"
)

// setupEnv points the config at a temp dir and writes config.toml (plus an empty
// .ics file it references via {{ICS}}).
func setupEnv(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	if body == "" {
		return
	}
	ics := filepath.Join(dir, "cal.ics")
	if err := os.WriteFile(ics, []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\nEND:VCALENDAR\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	body = strings.ReplaceAll(body, "{{ICS}}", ics)
	cfgDir := filepath.Join(dir, "avail")
	if err := os.MkdirAll(cfgDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

// runCLI runs the root command and returns stdout, stderr and the error.
func runCLI(t *testing.T, stdin string, args ...string) (string, string, error) {
	t.Helper()
	root := NewRootCmd()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), errOut.String(), err
}

const openWeekCfg = `timezone = "UTC"
week_start = 1
week_end = 7
num_days_ahead = 1
meeting_duration = "15m"
buffer_duration = "0m"
work_hours_start = "00:00"
work_hours_end = "23:45"

[[calendars]]
provider = "local"
path = "{{ICS}}"
`

func TestCopy_CopiesTextWithTimezoneAndEchoes(t *testing.T) {
	setupEnv(t, openWeekCfg)
	var copied string
	orig := writeClipboard
	writeClipboard = func(s string) error { copied = s; return nil }
	defer func() { writeClipboard = orig }()

	// Run mid-week so there is always time left today or tomorrow.
	out, errOut, err := runCLI(t, "", "copy", "--days", "3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(copied, "I'm free:\n") || !strings.HasSuffix(copied, "\n(times in UTC)") {
		t.Errorf("unexpected clipboard text: %q", copied)
	}
	if !strings.Contains(out, copied) {
		t.Errorf("stdout should echo the copied text, got %q", out)
	}
	if !strings.Contains(errOut, "Copied") {
		t.Errorf("confirmation should go to stderr, got %q", errOut)
	}
}

func TestCopy_NothingToCopy(t *testing.T) {
	orig := writeClipboard
	called := false
	writeClipboard = func(string) error { called = true; return nil }
	defer func() { writeClipboard = orig }()

	// A 9h meeting can never fit in 09:00-17:00.
	setupEnv(t, `timezone = "UTC"
meeting_duration = "9h"
work_hours_start = "09:00"
work_hours_end = "17:00"
[[calendars]]
provider = "local"
path = "{{ICS}}"
`)
	out, _, err := runCLI(t, "", "copy")
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("clipboard must not be touched when there is nothing to copy")
	}
	if !strings.Contains(out, "nothing to copy") {
		t.Errorf("got %q", out)
	}
}

func TestCopy_ClipboardFailureHint(t *testing.T) {
	setupEnv(t, openWeekCfg)
	orig := writeClipboard
	writeClipboard = func(string) error { return errors.New("no clipboard utilities available") }
	defer func() { writeClipboard = orig }()

	_, _, err := runCLI(t, "", "copy", "--days", "3")
	if err == nil || !strings.Contains(err.Error(), "avail show") {
		t.Errorf("want hint to use avail show, got %v", err)
	}
}

func TestShow_NoFreeTime(t *testing.T) {
	setupEnv(t, `timezone = "UTC"
meeting_duration = "9h"
num_days_ahead = 1
[[calendars]]
provider = "local"
path = "{{ICS}}"
`)
	out, _, err := runCLI(t, "", "show")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "No free time in the next 1 working day." {
		t.Errorf("got %q", out)
	}
}

func TestShow_Output(t *testing.T) {
	setupEnv(t, openWeekCfg)
	out, _, err := runCLI(t, "", "show", "--days", "2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "Your availability (next 2 working days):") || !strings.Contains(out, "Time zone: UTC") {
		t.Errorf("got %q", out)
	}
}

func TestCommands_NotSetUp(t *testing.T) {
	for _, c := range []string{"show", "copy", "auth"} {
		setupEnv(t, "")
		_, _, err := runCLI(t, "", c)
		if err == nil || !strings.Contains(err.Error(), `Run "avail init"`) {
			t.Errorf("%s: got %v", c, err)
		}
		if _, statErr := os.Stat(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "avail")); statErr == nil {
			t.Errorf("%s: must not create config", c)
		}
	}
}

func TestShow_NegativeDays(t *testing.T) {
	setupEnv(t, openWeekCfg)
	_, _, err := runCLI(t, "", "show", "--days", "-1")
	if err == nil || !strings.Contains(err.Error(), "--days") {
		t.Errorf("got %v", err)
	}
}

func TestDropPast(t *testing.T) {
	utc := time.UTC
	at := func(h, m int) time.Time { return time.Date(2026, 9, 1, h, m, 0, 0, utc) }
	blocks := []availability.TimeBlock{
		{Start: at(9, 0), End: at(10, 0)},   // entirely past
		{Start: at(10, 0), End: at(12, 0)},  // begun: clipped
		{Start: at(12, 0), End: at(12, 45)}, // remainder too short after clipping
		{Start: at(13, 0), End: at(14, 0)},  // future: untouched
	}
	now := at(10, 7) // rounds up to 10:15
	got := dropPast(blocks, now, 30*time.Minute)
	if len(got) != 3 {
		t.Fatalf("got %v", got)
	}
	if !got[0].Start.Equal(at(10, 15)) || !got[0].End.Equal(at(12, 0)) {
		t.Errorf("clipped block = %v", got[0])
	}
	if !got[2].Start.Equal(at(13, 0)) {
		t.Errorf("future block changed: %v", got[2])
	}
	// Remainder shorter than the meeting is dropped.
	got = dropPast(blocks, at(11, 45), 30*time.Minute)
	if len(got) != 2 || !got[0].Start.Equal(at(12, 0)) {
		t.Errorf("got %v", got)
	}
}

func TestRoot_UnknownCommandAndFlagHint(t *testing.T) {
	root := NewRootCmd()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"bogus"})
	cmd, err := root.ExecuteC()
	var buf bytes.Buffer
	printError(&buf, cmd, err)
	if !strings.HasPrefix(buf.String(), "Error: ") || !strings.Contains(buf.String(), "--help") {
		t.Errorf("got %q", buf.String())
	}

	root = NewRootCmd()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"show", "--nope"})
	cmd, err = root.ExecuteC()
	buf.Reset()
	printError(&buf, cmd, err)
	if !strings.Contains(buf.String(), "avail show --help") {
		t.Errorf("got %q", buf.String())
	}
	_ = cobra.NoArgs
}

func TestResolveVersion(t *testing.T) {
	old := version
	defer func() { version = old }()
	version = "v1.2.3"
	if resolveVersion() != "v1.2.3" {
		t.Error("injected version should win")
	}
}
