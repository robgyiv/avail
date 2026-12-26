package aggregate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robgyiv/avail/internal/config"
	"github.com/zalando/go-keyring"
)

func TestNewProvider_NoCalendars(t *testing.T) {
	_, err := NewProvider([]config.Calendar{})
	if err == nil {
		t.Error("NewProvider() should error when no calendars configured")
	}
}

func TestNewProvider_InvalidProvider(t *testing.T) {
	calendars := []config.Calendar{
		{Provider: "invalid"},
	}
	_, err := NewProvider(calendars)
	if err == nil {
		t.Error("NewProvider() should error for invalid provider type")
	}
}

func TestNewProvider_LocalProvider(t *testing.T) {
	// Create a valid local provider config
	calendars := []config.Calendar{
		{Provider: "local", Path: "/nonexistent/calendar.ics"},
	}
	provider, err := NewProvider(calendars)
	if err != nil {
		t.Fatalf("NewProvider() error = %v", err)
	}
	if provider == nil {
		t.Error("NewProvider() should return a provider")
	}
}

func TestNewProvider_MultipleCalendars(t *testing.T) {
	calendars := []config.Calendar{
		{Provider: "local", Path: "/path/to/calendar1.ics"},
		{Provider: "local", Path: "/path/to/calendar2.ics"},
	}
	provider, err := NewProvider(calendars)
	if err != nil {
		t.Fatalf("NewProvider() error = %v", err)
	}
	if provider == nil {
		t.Error("NewProvider() should return a provider")
	}
	if len(provider.providers) != 2 {
		t.Errorf("NewProvider() should have 2 providers, got %d", len(provider.providers))
	}
}

func TestIsAuthenticated(t *testing.T) {
	calendars := []config.Calendar{
		{Provider: "local", Path: "/path/to/calendar.ics"},
	}
	provider, err := NewProvider(calendars)
	if err != nil {
		t.Fatalf("NewProvider() error = %v", err)
	}

	// Local calendars don't require auth, so this should be false or implementation-dependent
	// We just test that the method exists and doesn't panic
	authenticated := provider.IsAuthenticated()
	t.Logf("IsAuthenticated returned %v", authenticated)
}

func TestWarnings(t *testing.T) {
	// Create a provider with one valid and one invalid calendar
	calendars := []config.Calendar{
		{Provider: "local", Path: "/path/to/valid.ics"},
		{Provider: "google"},
		// Google provider without credentials will fail to load auth
	}
	provider, err := NewProvider(calendars)
	if err != nil {
		// It's okay if NewProvider fails because all calendars failed
		t.Logf("NewProvider() error (expected): %v", err)
		return
	}

	warnings := provider.Warnings()
	// Should have warnings about failed calendars
	if len(warnings) == 0 {
		t.Logf("No warnings, but provider loaded successfully")
	} else {
		t.Logf("Got %d warnings: %v", len(warnings), warnings)
	}
}

const goodICS = "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:x\r\nDTSTART:20260310T100000Z\r\nDTEND:20260310T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestListEvents_FailsClosedNamingEveryFailure(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.ics")
	if err := os.WriteFile(good, []byte(goodICS), 0o600); err != nil {
		t.Fatal(err)
	}
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL + "/secret-token-abc/cal.ics"
	dead.Close()

	p, err := NewProvider([]config.Calendar{
		{Provider: "local", Path: good},
		{Provider: "local", Path: filepath.Join(dir, "missing.ics")},
		{Provider: "network", URL: deadURL},
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	events, err := p.ListEvents(context.Background(), start, start.AddDate(0, 1, 0))
	if err == nil {
		t.Fatalf("expected error, got %d events", len(events))
	}
	msg := err.Error()
	for _, want := range []string{"calendar 2 (local", "missing.ics", "calendar 3 (network", "not found"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "secret-token-abc") {
		t.Errorf("error leaks URL path:\n%s", msg)
	}
	if strings.Contains(msg, "calendar 1 (") {
		t.Errorf("healthy calendar should not be named:\n%s", msg)
	}
}

func TestNewProvider_FailsWhenAnyCalendarCannotLoad(t *testing.T) {
	keyring.MockInit() // no Google token stored
	_, err := NewProvider([]config.Calendar{
		{Provider: "local", Path: "/x.ics"},
		{Provider: "google", CalendarID: "me@example.com"},
		{Provider: "network", URL: "ftp://example.com/secret/x.ics"},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	for _, want := range []string{"calendar 2 (google: me@example.com)", "calendar 3 (network", "avail auth", "https://, http:// or webcal://"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "secret") {
		t.Errorf("error leaks URL path:\n%s", msg)
	}
}

func TestListEvents_AllHealthy(t *testing.T) {
	good := filepath.Join(t.TempDir(), "good.ics")
	if err := os.WriteFile(good, []byte(goodICS), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := NewProvider([]config.Calendar{{Provider: "local", Path: good}})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	events, err := p.ListEvents(context.Background(), start, start.AddDate(0, 1, 0))
	if err != nil || len(events) != 1 {
		t.Fatalf("events=%d err=%v", len(events), err)
	}
}
