package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robgyiv/avail/internal/api"
)

type fakePusher struct {
	got *api.UpdateAvailabilityRequest
}

func (f *fakePusher) PushAvailability(_ context.Context, _ string, r *api.UpdateAvailabilityRequest) error {
	f.got = r
	return nil
}

func TestPush_TokenCheckedBeforeCalendars(t *testing.T) {
	// The calendar file is missing, but the token error must come first.
	setupEnv(t, `timezone = "UTC"
[[calendars]]
provider = "local"
path = "/nonexistent/cal.ics"
`)
	_, _, err := runCLI(t, "", "push")
	if err == nil || !strings.Contains(err.Error(), "credentials file not found") {
		t.Errorf("got %v", err)
	}
}

func TestPush_SuccessMessage(t *testing.T) {
	setupEnv(t, openWeekCfg)
	if err := os.WriteFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "avail", "credentials"), []byte("avail_testtoken"), 0600); err != nil {
		t.Fatal(err)
	}
	f := &fakePusher{}
	orig := pushClient
	pushClient = func() availabilityPusher { return f }
	defer func() { pushClient = orig }()

	out, _, err := runCLI(t, "", "push", "--days", "2")
	if err != nil {
		t.Fatal(err)
	}
	if f.got == nil || !strings.HasPrefix(out, "Published ") || strings.Contains(out, "http") || strings.Count(out, "\n") != 1 {
		t.Errorf("out=%q", out)
	}
}
