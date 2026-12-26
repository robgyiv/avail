package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/spf13/cobra"

	"github.com/robgyiv/avail/pkg/engine"
)

// writeClipboard is swapped out in tests.
var writeClipboard = clipboard.WriteAll

// newCopyCmd creates the copy command.
func newCopyCmd() *cobra.Command {
	var days int
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "copy",
		Short: "Copy availability to clipboard",
		Long:  "Copies your free time as plain text to the clipboard, ready to paste into an email or chat. The text ends with your time zone so the recipient knows how to read it.",
		Example: `  avail copy
  avail copy --days 3`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCopy(cmd, days, asJSON)
		},
	}

	cmd.Flags().IntVarP(&days, "days", "d", 0, "Number of working days to calculate availability for (default: num_days_ahead from config)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Copy availability as JSON instead of formatted text")

	return cmd
}

func runCopy(cmd *cobra.Command, days int, asJSON bool) error {
	data, err := LoadAvailabilityData(cmd.Context(), days)
	if err != nil {
		return err
	}

	var output string
	if asJSON {
		apiReq := transformToAPIFormat(data.Blocks, data.StartDate, data.EndDate, data.Cfg.Timezone)
		jsonBytes, err := json.MarshalIndent(apiReq, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal availability as JSON: %w", err)
		}
		output = string(jsonBytes)
	} else {
		if len(data.Blocks) == 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "No free time in the next %s, so there is nothing to copy.\n", workingDays(data.NumDaysAhead))
			return nil
		}
		lines := []string{"I'm free:"}
		for _, day := range engine.GroupBlocksByDay(data.Blocks, data.Location) {
			times := make([]string, 0, len(day.Blocks))
			for _, block := range day.Blocks {
				times = append(times, engine.FormatTimeBlock(block, data.Location))
			}
			lines = append(lines, fmt.Sprintf("• %s %s", engine.FormatDate(day.Date, data.Location), strings.Join(times, ", ")))
		}
		lines = append(lines, fmt.Sprintf("(times in %s)", data.Cfg.Timezone))
		output = strings.Join(lines, "\n")
	}

	if err := writeClipboard(output); err != nil {
		return fmt.Errorf("couldn't copy to the clipboard (%v)\nOn Linux, install xclip, xsel or wl-clipboard. Or run \"avail show\" and copy the text yourself", err)
	}

	fmt.Fprintln(cmd.ErrOrStderr(), "Copied to clipboard:")
	fmt.Fprintln(cmd.OutOrStdout(), output)
	return nil
}
