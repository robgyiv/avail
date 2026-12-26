package engine

import (
	"sort"
	"time"

	"github.com/robgyiv/avail/pkg/availability"
)

// StartOfDay returns midnight of t's calendar date in t's own location.
//
// This is not the same as t.Truncate(24 * time.Hour): Truncate rounds down to
// a multiple of 24h since the absolute zero time, which aligns to UTC-day
// boundaries rather than local midnight. For any location with a non-zero
// UTC offset that shifts the computed day boundary (and, downstream, work
// hours) by that offset.
func StartOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// atClock returns the wall-clock time offset after midnight on day's date, in
// day's location. Unlike day.Add(offset) it stays correct on days that are 23 or
// 25 hours long, where 09:00 is not nine elapsed hours after midnight.
func atClock(day time.Time, offset time.Duration) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, 0, 0, int(offset/time.Second), int(offset%time.Second), day.Location())
}

// CalculateAvailability computes free time blocks from calendar events.
// It takes events, a date range, work hours, meeting duration, and buffer duration
// to determine available time slots.
func CalculateAvailability(
	events []availability.Event,
	startDate, endDate time.Time,
	workHours availability.WorkHours,
	meetingDuration time.Duration,
	bufferDuration time.Duration,
) []availability.TimeBlock {
	// Sort events by start time
	sortedEvents := make([]availability.Event, len(events))
	copy(sortedEvents, events)
	sort.Slice(sortedEvents, func(i, j int) bool {
		return sortedEvents[i].Start.Before(sortedEvents[j].Start)
	})

	var freeBlocks []availability.TimeBlock

	// Iterate through each day in the range
	currentDate := StartOfDay(startDate)
	for currentDate.Before(endDate) {
		dayStart := atClock(currentDate, workHours.Start)
		dayEnd := atClock(currentDate, workHours.End)

		// Find events that overlap with this day
		dayEvents := filterEventsForDay(sortedEvents, currentDate)

		// Calculate free time blocks for this day
		dayBlocks := calculateFreeBlocksForDay(dayStart, dayEnd, dayEvents, meetingDuration, bufferDuration)
		freeBlocks = append(freeBlocks, dayBlocks...)

		// Move to next day
		currentDate = currentDate.AddDate(0, 0, 1)
	}

	return freeBlocks
}

// filterEventsForDay returns events that overlap with the given day.
func filterEventsForDay(events []availability.Event, day time.Time) []availability.Event {
	dayStart := StartOfDay(day)
	dayEnd := dayStart.AddDate(0, 0, 1)

	var dayEvents []availability.Event
	for _, event := range events {
		// All-day events deliberately don't block time: they're often birthdays
		// or reminders. To block a day, use a timed event covering work hours.
		if event.AllDay {
			continue
		}

		// Check if event overlaps with this day
		if event.End.After(dayStart) && event.Start.Before(dayEnd) {
			dayEvents = append(dayEvents, event)
		}
	}

	return dayEvents
}

// calculateFreeBlocksForDay calculates free time blocks for a single day.
func calculateFreeBlocksForDay(
	dayStart, dayEnd time.Time,
	events []availability.Event,
	meetingDuration time.Duration,
	bufferDuration time.Duration,
) []availability.TimeBlock {
	var blocks []availability.TimeBlock

	// Sort events by start time
	sortedEvents := make([]availability.Event, len(events))
	copy(sortedEvents, events)
	sort.Slice(sortedEvents, func(i, j int) bool {
		return sortedEvents[i].Start.Before(sortedEvents[j].Start)
	})

	// Start from the beginning of the day
	currentTime := dayStart

	for _, event := range sortedEvents {
		// Skip events that start after work hours end
		if event.Start.After(dayEnd) {
			continue
		}

		eventStart := event.Start
		if eventStart.Before(dayStart) {
			eventStart = dayStart
		}
		eventEnd := event.End
		if eventEnd.After(dayEnd) {
			eventEnd = dayEnd
		}

		// Calculate the buffer zone before the event
		// Only apply buffer before if the event's original start is within work hours
		bufferStart := currentTime
		if event.Start.Before(dayEnd) && event.Start.After(dayStart) {
			// Event starts within work hours, apply buffer before it
			bufferStart = eventStart.Add(-bufferDuration)
			if bufferStart.Before(dayStart) {
				bufferStart = dayStart
			}
		}

		// If there's a gap before the buffer zone, add it as a free block
		if currentTime.Before(bufferStart) {
			gapDuration := bufferStart.Sub(currentTime)
			if gapDuration >= meetingDuration {
				blocks = append(blocks, availability.TimeBlock{
					Start: currentTime,
					End:   bufferStart,
				})
			}
		}

		// Move current time to the end of the event plus buffer (or later if events overlap)
		// Ensure we don't go beyond dayEnd
		nextTime := eventEnd.Add(bufferDuration)
		if nextTime.After(dayEnd) {
			nextTime = dayEnd
		}
		if nextTime.After(currentTime) {
			currentTime = nextTime
		}
	}

	// Add remaining time after the last event
	if currentTime.Before(dayEnd) {
		remainingDuration := dayEnd.Sub(currentTime)
		if remainingDuration >= meetingDuration {
			blocks = append(blocks, availability.TimeBlock{
				Start: currentTime,
				End:   dayEnd,
			})
		}
	}

	return blocks
}
