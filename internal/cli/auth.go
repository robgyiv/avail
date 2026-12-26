package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"

	"github.com/spf13/cobra"

	googlecal "github.com/robgyiv/avail/internal/calendar/google"
	"github.com/robgyiv/avail/internal/config"
)

// googleSignIn runs the Google OAuth flow. It is swapped out in tests.
var googleSignIn = func(ctx context.Context) error {
	return googlecal.NewProvider().Authenticate(ctx)
}

// newAuthCmd creates the auth command.
func newAuthCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "auth",
		Short: "Sign in to Google Calendar (if you use it)",
		Long: `Signs in to Google Calendar once, in your browser. The token is stored in your
system keyring and shared by every Google calendar in your config.

Calendar links and local .ics files need no sign-in.

Google sign-in needs an OAuth client of type "Desktop app", created at
https://console.cloud.google.com/apis/credentials. Export its credentials as
GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET before running this command.`,
		Example: "  avail auth",
		Args:    noArgs,
		RunE:    runAuth,
	}
}

func runAuth(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadDefaultPath()
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()

	google := 0
	for i, c := range cfg.Calendars {
		switch c.Provider {
		case "google":
			google++
		case "network":
			// Only the host: calendar links are often secret addresses.
			host := "calendar link"
			if u, err := url.Parse(c.URL); err == nil && u.Host != "" {
				host = "link on " + u.Host
			}
			fmt.Fprintf(out, "Calendar %d (%s): no sign-in needed\n", i+1, host)
		case "local":
			fmt.Fprintf(out, "Calendar %d (file %s): no sign-in needed\n", i+1, c.Path)
		}
	}
	if google == 0 {
		return nil
	}

	if os.Getenv("GOOGLE_CLIENT_ID") == "" || os.Getenv("GOOGLE_CLIENT_SECRET") == "" {
		return errors.New(`Google sign-in needs OAuth credentials.

1. Go to https://console.cloud.google.com/apis/credentials
2. Create an OAuth client ID with application type "Desktop app"
3. Set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET in your environment, then run "avail auth" again`)
	}

	if err := googleSignIn(cmd.Context()); err != nil {
		return fmt.Errorf("Google sign-in failed: %w", err)
	}
	fmt.Fprintln(out, `Signed in to Google Calendar. Next: run "avail show" to see your free time.`)
	return nil
}
