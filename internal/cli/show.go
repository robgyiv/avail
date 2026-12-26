package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/robgyiv/avail/pkg/engine"
)

// newShowCmd creates the show command.
func newShowCmd() *cobra.Command {
	var days int
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "show",
		Short: "Display your availability",
		Long:  "Shows your free time for the next N working days (num_days_ahead in config), based on your calendar. Time that has already passed is left out.",
		Example: `  avail show
  avail show --days 3
  avail show --json`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runShow(cmd, days, asJSON)
		},
	}

	cmd.Flags().IntVarP(&days, "days", "d", 0, "Number of working days to calculate availability for (default: num_days_ahead from config)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output availability as JSON")

	return cmd
}

func runShow(cmd *cobra.Command, days int, asJSON bool) error {
	data, err := LoadAvailabilityData(cmd.Context(), days)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()

	if asJSON {
		apiReq := transformToAPIFormat(data.Blocks, data.StartDate, data.EndDate, data.Cfg.Timezone)
		jsonBytes, err := json.MarshalIndent(apiReq, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal availability as JSON: %w", err)
		}
		fmt.Fprintln(out, string(jsonBytes))
		return nil
	}

	if len(data.Blocks) == 0 {
		fmt.Fprintf(out, "No free time in the next %s.\n", workingDays(data.NumDaysAhead))
		return nil
	}

	fmt.Fprintf(out, "Your availability (next %s):\n\n", workingDays(data.NumDaysAhead))
	for _, day := range engine.GroupBlocksByDay(data.Blocks, data.Location) {
		fmt.Fprintf(out, "%s\n", engine.FormatDate(day.Date, data.Location))
		for _, block := range day.Blocks {
			fmt.Fprintf(out, "  • %s\n", engine.FormatTimeBlock(block, data.Location))
		}
		fmt.Fprintln(out)
	}

	fmt.Fprintf(out, "Time zone: %s\n", data.Cfg.Timezone)
	return nil
}
