package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/robgyiv/avail/internal/config"
)

var realCheckCalendar = checkCalendar

// TestMain keeps init tests off the network; tests of the check itself restore it.
func TestMain(m *testing.M) {
	checkCalendar = func(context.Context, config.Calendar) error { return nil }
	os.Exit(m.Run())
}

func TestInitRejectsUnreadableCalendar(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stub := checkCalendar
	checkCalendar = realCheckCalendar
	t.Cleanup(func() { checkCalendar = stub })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/good.ics" {
			w.Write([]byte("BEGIN:VCALENDAR\nEND:VCALENDAR\n"))
			return
		}
		w.Write([]byte("<html>login</html>"))
	}))
	defer srv.Close()

	_, _, err := runCLI(t, "", "init", "--url", srv.URL+"/login")
	if err == nil || !strings.Contains(err.Error(), "nothing was saved") {
		t.Fatalf("expected an unreadable calendar error, got %v", err)
	}
	// Succeeds without --force, so the failed attempt wrote nothing.
	if _, _, err := runCLI(t, "", "init", "--url", srv.URL+"/good.ics"); err != nil {
		t.Fatal(err)
	}
}

func TestAuthHidesSecretLink(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, _, err := runCLI(t, "", "init", "--url", "https://example.com/private-abc123/basic.ics"); err != nil {
		t.Fatal(err)
	}
	out, _, err := runCLI(t, "", "auth")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "abc123") || !strings.Contains(out, "example.com") {
		t.Errorf("auth should show only the link's host, got %q", out)
	}
}
