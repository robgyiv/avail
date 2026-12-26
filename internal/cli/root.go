package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"

	"github.com/spf13/cobra"
)

// version is the CLI version. Release builds override it with
// -ldflags "-X github.com/robgyiv/avail/internal/cli.version=<tag>".
var version = "dev"

// resolveVersion returns the injected version, or for plain `go install ...@vX`
// builds the module version recorded in the build info.
func resolveVersion() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}

// usageError marks mistakes in how a command was invoked, so the user is pointed
// at --help.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

// noArgs rejects positional arguments.
func noArgs(cmd *cobra.Command, args []string) error {
	if err := cobra.NoArgs(cmd, args); err != nil {
		return usageError{err}
	}
	return nil
}

// NewRootCmd creates the root command for the CLI.
func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "avail",
		Short: "Turn your calendar into shareable free/busy text",
		Long: `avail reads your calendar and turns it into plain text you can paste anywhere
("I'm free: Tue 10:00-12:00 ..."), without making the recipient use a tool.

Event details never leave your machine: only the free time that is left
over is shown, copied or (with "avail push") published.`,
		Example: `  avail init --url https://example.com/calendar.ics
  avail show
  avail copy`,
		Version:       resolveVersion(),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return usageError{err}
	})

	cmd.AddCommand(newInitCmd())
	cmd.AddCommand(newAuthCmd())
	cmd.AddCommand(newShowCmd())
	cmd.AddCommand(newCopyCmd())
	cmd.AddCommand(newPushCmd())
	cmd.AddCommand(newInvitationsCmd())

	return cmd
}

// printError writes err to w as "Error: ...", with a --help hint for usage mistakes.
func printError(w io.Writer, cmd *cobra.Command, err error) {
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(w, "Error: interrupted")
		return
	}
	fmt.Fprintf(w, "Error: %s\n", err)
	var ue usageError
	if errors.As(err, &ue) && cmd != nil {
		fmt.Fprintf(w, "Run '%s --help' for usage.\n", cmd.CommandPath())
	}
}

// Execute runs the CLI and returns the process exit code. Ctrl-C cancels the
// command's context.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	root := NewRootCmd()
	cmd, err := root.ExecuteContextC(ctx)
	if err != nil {
		printError(os.Stderr, cmd, err)
		return 1
	}
	return 0
}
