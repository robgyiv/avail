package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robgyiv/avail/internal/config"
)

func loadSaved(t *testing.T) *config.Config {
	t.Helper()
	p, _ := config.ConfigPath()
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestInit_URLFlags(t *testing.T) {
	setupEnv(t, "")
	out, _, err := runCLI(t, "", "init", "--url", "webcal://example.com/a.ics", "--timezone", "Europe/London", "--work-start", "8:30", "--work-end", "16:00")
	if err != nil {
		t.Fatal(err)
	}
	cfg := loadSaved(t)
	c := cfg.Calendars[0]
	if c.Provider != "network" || c.URL != "https://example.com/a.ics" || cfg.Timezone != "Europe/London" || cfg.WorkHoursStart != "08:30" || cfg.WorkHoursEnd != "16:00" {
		t.Errorf("cfg = %+v", cfg)
	}
	if !strings.Contains(out, "config.toml") || !strings.Contains(out, "avail show") {
		t.Errorf("out = %q", out)
	}
	info, _ := os.Stat(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "avail"))
	if info.Mode().Perm() != 0700 {
		t.Errorf("config dir mode = %v", info.Mode().Perm())
	}
}

func TestInit_GoogleFlagsNextStep(t *testing.T) {
	setupEnv(t, "")
	out, _, err := runCLI(t, "", "init", "--google", "--calendar-id", "me@example.com", "--timezone", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if got := loadSaved(t).Calendars[0]; got.Provider != "google" || got.CalendarID != "me@example.com" {
		t.Errorf("calendar = %+v", got)
	}
	if !strings.Contains(out, "GOOGLE_CLIENT_ID") || !strings.Contains(out, "avail auth") {
		t.Errorf("out = %q", out)
	}
}

func TestInit_Errors(t *testing.T) {
	setupEnv(t, "")
	cases := map[string][]string{
		"can't be combined": {"init", "--url", "https://a.com/x.ics", "--google"},
		"--google":          {"init", "--calendar-id", "x"},
		"calendar link":     {"init", "--url", "not a url"},
		"can't read":        {"init", "--file", "/nonexistent/x.ics"},
		"IANA":              {"init", "--google", "--timezone", "Nowhere/Land"},
		"--work-start":      {"init", "--google", "--work-start", "25:00"},
		"must be after":     {"init", "--google", "--work-start", "17:00", "--work-end", "09:00"},
	}
	for want, args := range cases {
		_, _, err := runCLI(t, "", args...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: got %v, want %q", args, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "avail", "config.toml")); err == nil {
		t.Error("failed init must not write a config")
	}
}

func TestInit_RefusesOverwriteUnlessForce(t *testing.T) {
	setupEnv(t, "")
	if _, _, err := runCLI(t, "", "init", "--google"); err != nil {
		t.Fatal(err)
	}
	_, _, err := runCLI(t, "", "init", "--url", "https://a.com/x.ics")
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("got %v", err)
	}
	if _, _, err := runCLI(t, "", "init", "--url", "https://a.com/x.ics", "--force"); err != nil {
		t.Fatal(err)
	}
	if loadSaved(t).Calendars[0].Provider != "network" {
		t.Error("--force should replace the config")
	}
}

func TestInit_Interactive(t *testing.T) {
	setupEnv(t, "")
	ics := filepath.Join(t.TempDir(), "my.ics")
	os.WriteFile(ics, []byte("x"), 0600)
	// Bad choice, then file choice; a missing path re-prompts; bad tz and times re-prompt.
	in := strings.Join([]string{"9", "2", "/nonexistent.ics", ics, "Mars/Base", "Asia/Tokyo", "", "99:00", "10:00"}, "\n") + "\n"
	out, _, err := runCLI(t, in, "init")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	cfg := loadSaved(t)
	if cfg.Calendars[0].Provider != "local" || cfg.Calendars[0].Path != ics || cfg.Timezone != "Asia/Tokyo" || cfg.WorkHoursStart != "09:00" || cfg.WorkHoursEnd != "10:00" {
		t.Errorf("cfg = %+v", cfg)
	}
	if !strings.Contains(out, "please enter 1, 2 or 3") {
		t.Errorf("expected re-prompt, out = %q", out)
	}
}

func TestInit_InteractiveGoogleDefaultsAndEOF(t *testing.T) {
	setupEnv(t, "")
	if _, _, err := runCLI(t, "3\n\n\n\n\n", "init"); err != nil {
		t.Fatal(err)
	}
	cfg := loadSaved(t)
	if cfg.Calendars[0].CalendarID != "primary" || cfg.WorkHoursStart != "09:00" || cfg.WorkHoursEnd != "17:00" || cfg.Timezone != config.DetectTimezone() {
		t.Errorf("cfg = %+v", cfg)
	}

	setupEnv(t, "")
	_, _, err := runCLI(t, "1\n", "init")
	if err == nil || !strings.Contains(err.Error(), "input ended") {
		t.Errorf("got %v", err)
	}
}
