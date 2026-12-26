package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/robgyiv/avail/internal/api"
	"github.com/robgyiv/avail/internal/config"
	"github.com/robgyiv/avail/pkg/availability"
)

// newPushCmd creates the push command.
func newPushCmd() *cobra.Command {
	var days int

	cmd := &cobra.Command{
		Use:   "push",
		Short: "Push availability to avail.website",
		Long:  "Calculates your free time and publishes it to avail.website. Only free time blocks are sent, never event details. Needs an API token in ~/.config/avail/credentials.",
		Example: `  avail push
  avail push --days 10`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPush(cmd, days)
		},
	}

	cmd.Flags().IntVarP(&days, "days", "d", 0, "Number of working days to calculate availability for (default: num_days_ahead from config)")

	return cmd
}

func runPush(cmd *cobra.Command, days int) error {
	if days < 0 {
		return usageError{errors.New("--days must not be negative")}
	}

	// Check the token first so a missing one fails before any calendar is fetched.
	token, err := config.LoadAPIToken()
	if err != nil {
		return err
	}

	data, err := LoadAvailabilityData(cmd.Context(), days)
	if err != nil {
		return err
	}

	apiReq := transformToAPIFormat(data.Blocks, data.StartDate, data.EndDate, data.Cfg.Timezone)

	if err := pushClient().PushAvailability(cmd.Context(), token, apiReq); err != nil {
		return fmt.Errorf("failed to push availability: %w", err)
	}

	fmt.Fprintf(cmd.OutOrStdout(), "Published %d free time blocks for the next %s to avail.website.\n", len(data.Blocks), workingDays(data.NumDaysAhead))
	return nil
}

// pushClient is swapped out in tests.
var pushClient = func() availabilityPusher { return api.NewClient() }

type availabilityPusher interface {
	PushAvailability(ctx context.Context, token string, req *api.UpdateAvailabilityRequest) error
}

// transformToAPIFormat converts availability blocks to the API request format.
func transformToAPIFormat(blocks []availability.TimeBlock, startDate, endDate time.Time, timezone string) *api.UpdateAvailabilityRequest {
	// Convert time blocks to API slots. Instants are emitted in UTC so a payload
	// never mixes offsets: block boundaries inherit their zone from whatever
	// produced them (work hours from the configured timezone, clipped edges from
	// the event that clipped them), and the timezone field already tells the
	// consumer which zone to display them in.
	slots := make([]api.AvailabilitySlotRequest, 0, len(blocks))
	for _, block := range blocks {
		slots = append(slots, api.AvailabilitySlotRequest{
			Start: block.Start.UTC().Format(time.RFC3339),
			End:   block.End.UTC().Format(time.RFC3339),
		})
	}

	// Create window range (ISO date format)
	window := api.WindowRange{
		Start: startDate.Format("2006-01-02"),
		End:   endDate.Format("2006-01-02"),
	}

	// Set generated_at to current time
	generatedAt := time.Now().UTC().Format(time.RFC3339)

	return &api.UpdateAvailabilityRequest{
		Slots:       slots,
		Timezone:    timezone,
		Window:      window,
		GeneratedAt: generatedAt,
	}
}
