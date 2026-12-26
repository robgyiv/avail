package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func stubSignIn(t *testing.T, err error) *int {
	t.Helper()
	calls := 0
	orig := googleSignIn
	googleSignIn = func(context.Context) error { calls++; return err }
	t.Cleanup(func() { googleSignIn = orig })
	return &calls
}

func TestAuth_NoSignInNeededForLinksAndFiles(t *testing.T) {
	setupEnv(t, `timezone = "UTC"
[[calendars]]
provider = "network"
url = "https://example.com/a.ics"
[[calendars]]
provider = "local"
path = "/tmp/x.ics"
`)
	calls := stubSignIn(t, nil)
	out, _, err := runCLI(t, "", "auth")
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || strings.Contains(out, "authenticated") || strings.Count(out, "no sign-in needed") != 2 {
		t.Errorf("calls=%d out=%q", *calls, out)
	}
}

const twoGoogle = `timezone = "UTC"
[[calendars]]
provider = "google"
[[calendars]]
provider = "google"
calendar_id = "me@example.com"
`

func TestAuth_GoogleSignInOnce(t *testing.T) {
	setupEnv(t, twoGoogle)
	t.Setenv("GOOGLE_CLIENT_ID", "x")
	t.Setenv("GOOGLE_CLIENT_SECRET", "y")
	calls := stubSignIn(t, nil)
	if _, _, err := runCLI(t, "", "auth"); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 {
		t.Errorf("sign-in ran %d times, want 1", *calls)
	}
}

func TestAuth_GoogleFailureIsNonzero(t *testing.T) {
	setupEnv(t, twoGoogle)
	t.Setenv("GOOGLE_CLIENT_ID", "x")
	t.Setenv("GOOGLE_CLIENT_SECRET", "y")
	stubSignIn(t, errors.New("denied"))
	_, _, err := runCLI(t, "", "auth")
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("got %v", err)
	}
}

func TestAuth_MissingCredentialsMentionsDesktopApp(t *testing.T) {
	setupEnv(t, twoGoogle)
	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("GOOGLE_CLIENT_SECRET", "")
	calls := stubSignIn(t, nil)
	_, _, err := runCLI(t, "", "auth")
	if err == nil || !strings.Contains(err.Error(), "Desktop app") || strings.Contains(err.Error(), "redirect") {
		t.Errorf("got %v", err)
	}
	if *calls != 0 {
		t.Error("must not attempt sign-in")
	}
}
