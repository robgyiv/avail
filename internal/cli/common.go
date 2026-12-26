package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	cal "github.com/robgyiv/avail/internal/calendar"
	"github.com/robgyiv/avail/internal/calendar/aggregate"
	"github.com/robgyiv/avail/internal/config"
	"github.com/robgyiv/avail/pkg/availability"
	"github.com/robgyiv/avail/pkg/engine"
)

// AvailabilityData contains all the data needed for availability calculations.
type AvailabilityData struct {
	Ctx          context.Context
	Cfg          *config.Config
	Location     *time.Location
	WorkHours    availability.WorkHours
	Provider     cal.Provider
	Events       []availability.Event
	StartDate    time.Time
	EndDate      time.Time
	NumDaysAhead int
	// Blocks are the free blocks still ahead of now, within working days.
	Blocks []availability.TimeBlock
}

// LoadAvailabilityData loads configuration, creates a calendar provider, authenticates,
// fetches events covering the next numDaysAhead working days (as defined by the
// config's week_start/week_end) and computes the free blocks. If numDaysAhead is 0,
// the config's num_days_ahead is used.
func LoadAvailabilityData(ctx context.Context, numDaysAhead int) (*AvailabilityData, error) {
	if numDaysAhead < 0 {
		return nil, usageError{errors.New("--days must not be negative")}
	}

	cfg, err := config.LoadDefaultPath()
	if err != nil {
		return nil, err
	}

	if numDaysAhead == 0 {
		numDaysAhead = cfg.NumDaysAhead
	}

	location, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", cfg.Timezone, err)
	}

	workHours, err := cfg.WorkHours()
	if err != nil {
		return nil, err
	}

	provider, err := aggregate.NewProvider(cfg.Calendars)
	if err != nil {
		return nil, err
	}

	// endDate is walked forward far enough to cover numDaysAhead working days, not
	// just numDaysAhead calendar days, so that e.g. running on a Thursday with a
	// Mon-Fri week still shows a full working week.
	now := time.Now().In(location)
	startDate := engine.StartOfDay(now)
	endDate := calculateEndDate(startDate, numDaysAhead, cfg.WeekStart, cfg.WeekEnd)

	events, err := provider.ListEvents(ctx, startDate, endDate)
	if err != nil {
		return nil, err
	}

	data := &AvailabilityData{
		Ctx:          ctx,
		Cfg:          cfg,
		Location:     location,
		WorkHours:    workHours,
		Provider:     provider,
		Events:       events,
		StartDate:    startDate,
		EndDate:      endDate,
		NumDaysAhead: numDaysAhead,
	}
	data.Blocks = computeBlocks(data, now)
	return data, nil
}

// computeBlocks calculates the free blocks for data, keeping only working days and
// dropping time that has already passed.
func computeBlocks(data *AvailabilityData, now time.Time) []availability.TimeBlock {
	blocks := engine.CalculateAvailability(
		data.Events,
		data.StartDate,
		data.EndDate,
		data.WorkHours,
		data.Cfg.MeetingDuration,
		data.Cfg.BufferDuration,
	)
	blocks = FilterAvailabilityBlocks(blocks, data.Cfg.WeekStart, data.Cfg.WeekEnd, data.Location)
	return dropPast(blocks, now, data.Cfg.MeetingDuration)
}

// dropPast removes time before now (rounded up to the next 15 minutes). Blocks that
// began earlier are clipped, and remainders shorter than minLen are dropped.
func dropPast(blocks []availability.TimeBlock, now time.Time, minLen time.Duration) []availability.TimeBlock {
	from := now.Truncate(15 * time.Minute)
	if from.Before(now) {
		from = from.Add(15 * time.Minute)
	}
	out := make([]availability.TimeBlock, 0, len(blocks))
	for _, b := range blocks {
		if b.Start.Before(from) {
			b.Start = from
		}
		if b.End.Sub(b.Start) < minLen {
			continue
		}
		out = append(out, b)
	}
	return out
}

// calculateEndDate walks forward from startDate (inclusive), counting only days whose
// ISO weekday falls within [weekStart, weekEnd], until numWorkingDays such days have
// been counted. It returns the (exclusive) end of that range.
func calculateEndDate(startDate time.Time, numWorkingDays, weekStart, weekEnd int) time.Time {
	current := startDate
	counted := 0
	// Bounded so an out-of-range week can never loop forever.
	for i := 0; counted < numWorkingDays && i < numWorkingDays*7+7; i++ {
		if inWeekRange(isoWeekday(current.Weekday()), weekStart, weekEnd) {
			counted++
		}
		current = current.AddDate(0, 0, 1)
	}
	return current
}

// isoWeekday converts a time.Weekday to ISO 8601 weekday numbering (Monday=1 .. Sunday=7).
func isoWeekday(w time.Weekday) int {
	if w == time.Sunday {
		return 7
	}
	return int(w)
}

// inWeekRange reports whether the ISO weekday d falls within [start, end]. The range
// wraps around the week when start > end (e.g. start=6, end=2 covers Sat, Sun, Mon).
func inWeekRange(d, start, end int) bool {
	if start <= end {
		return d >= start && d <= end
	}
	return d >= start || d <= end
}

// FilterAvailabilityBlocks keeps only the blocks whose start day falls within the
// [weekStart, weekEnd] ISO weekday range (1=Monday .. 7=Sunday).
func FilterAvailabilityBlocks(blocks []availability.TimeBlock, weekStart, weekEnd int, location *time.Location) []availability.TimeBlock {
	filtered := make([]availability.TimeBlock, 0, len(blocks))
	for _, block := range blocks {
		if !inWeekRange(isoWeekday(block.Start.In(location).Weekday()), weekStart, weekEnd) {
			continue
		}
		filtered = append(filtered, block)
	}

	return filtered
}

// workingDays returns "1 working day" or "N working days".
func workingDays(n int) string {
	if n == 1 {
		return "1 working day"
	}
	return fmt.Sprintf("%d working days", n)
}
