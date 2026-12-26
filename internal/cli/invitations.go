package cli

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robgyiv/avail/internal/api"
	"github.com/robgyiv/avail/internal/config"
)

// bookingsClient is the part of the API client the invitations command uses.
type bookingsClient interface {
	ListBookings(ctx context.Context, token string, statuses []string) ([]api.Booking, error)
	ApproveBooking(ctx context.Context, token, id string) (*api.BookingActionResult, error)
	DeclineBooking(ctx context.Context, token, id string) (*api.BookingActionResult, error)
	CancelBooking(ctx context.Context, token, id string) (*api.BookingActionResult, error)
	RescheduleBooking(ctx context.Context, token, id string, start, end time.Time) (*api.BookingActionResult, error)
}

// invitations holds what the invitations subcommands need to run.
type invitations struct {
	client bookingsClient
	token  string
	loc    *time.Location
	out    io.Writer
}

// newInvitationsCmd creates the invitations command.
func newInvitationsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "invitations",
		Short: "Review booking requests and upcoming bookings",
		Long:  "Lists the booking requests waiting for you and your upcoming bookings, with each person's answer. The subcommands act on one booking by its ID (a unique prefix is enough).",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			inv, err := loadInvitations(cmd.OutOrStdout())
			if err != nil {
				return err
			}
			return inv.list(cmd.Context())
		},
	}

	for _, action := range []string{"approve", "decline", "cancel"} {
		action := action
		cmd.AddCommand(&cobra.Command{
			Use:   action + " ID",
			Short: actionShort[action],
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				inv, err := loadInvitations(cmd.OutOrStdout())
				if err != nil {
					return err
				}
				return inv.act(cmd.Context(), action, args[0])
			},
		})
	}

	var start, duration string
	resched := &cobra.Command{
		Use:   "reschedule ID --start 2026-12-23T11:00 [--duration 30m]",
		Short: "Move an invited booking to a new time",
		Long:  "Moves an invited booking to a new time. Both people get an updated invite and their answers reset. The start is in your configured timezone; the duration defaults to the booking's current length.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inv, err := loadInvitations(cmd.OutOrStdout())
			if err != nil {
				return err
			}
			return inv.reschedule(cmd.Context(), args[0], start, duration)
		},
	}
	resched.Flags().StringVar(&start, "start", "", "New start time, e.g. 2026-12-23T11:00 (your timezone)")
	resched.Flags().StringVar(&duration, "duration", "", "Meeting length, e.g. 30m (default: the current length)")
	_ = resched.MarkFlagRequired("start")
	cmd.AddCommand(resched)

	return cmd
}

var actionShort = map[string]string{
	"approve": "Approve a request, or a proposed new time",
	"decline": "Decline a request, or a proposed new time",
	"cancel":  "Cancel a booking and notify both people",
}

func loadInvitations(out io.Writer) (*invitations, error) {
	// Invitations only need an API token, so a missing config file just means
	// defaults (nothing is written).
	configPath, err := config.ConfigPath()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", cfg.Timezone, err)
	}
	token, err := config.LoadAPIToken()
	if err != nil {
		return nil, err
	}
	return &invitations{client: api.NewClient(), token: token, loc: loc, out: out}, nil
}

// list prints the requests waiting for the host, then upcoming bookings.
func (v *invitations) list(ctx context.Context) error {
	all, err := v.client.ListBookings(ctx, v.token, []string{"pending", "invited"})
	if err != nil {
		return fmt.Errorf("failed to list invitations: %w", err)
	}

	var waiting, upcoming []api.Booking
	for _, b := range all {
		if b.Status == "pending" || b.Proposal != nil {
			waiting = append(waiting, b)
		} else {
			upcoming = append(upcoming, b)
		}
	}
	if len(waiting)+len(upcoming) == 0 {
		fmt.Fprintln(v.out, "No pending requests or upcoming bookings.")
		return nil
	}

	byStart := func(bs []api.Booking) {
		sort.SliceStable(bs, func(i, j int) bool { return bs[i].StartsAt.Before(bs[j].StartsAt) })
	}
	byStart(waiting)
	byStart(upcoming)

	ids := shortIDs(all)
	if len(waiting) > 0 {
		fmt.Fprintln(v.out, "Waiting for you:")
		for _, b := range waiting {
			v.printBooking(b, ids[b.ID])
		}
		fmt.Fprintln(v.out)
	}
	if len(upcoming) > 0 {
		fmt.Fprintln(v.out, "Upcoming:")
		for _, b := range upcoming {
			v.printBooking(b, ids[b.ID])
		}
		fmt.Fprintln(v.out)
	}
	fmt.Fprintf(v.out, "Time zone: %s\n", v.loc)
	return nil
}

func (v *invitations) printBooking(b api.Booking, id string) {
	fmt.Fprintf(v.out, "  %s  %s  %s\n", id, v.formatRange(b.StartsAt, b.EndsAt, b.Requester.Timezone), b.Requester.DisplayName)

	switch {
	case b.Status == "pending":
		fmt.Fprintln(v.out, "      request: approve or decline")
	case b.Proposal != nil:
		fmt.Fprintf(v.out, "      proposed new time: %s\n", v.formatRange(b.Proposal.StartsAt, b.Proposal.EndsAt, b.Requester.Timezone))
	default:
		fmt.Fprintf(v.out, "      you: %s, %s: %s\n", answerLabel(b.Host.Answer), b.Requester.DisplayName, answerLabel(b.Requester.Answer))
	}
	if b.Message != nil && *b.Message != "" {
		fmt.Fprintf(v.out, "      message: %s\n", oneLine(*b.Message))
	}
}

// act runs approve, decline or cancel on one booking.
func (v *invitations) act(ctx context.Context, action, idArg string) error {
	b, err := v.resolve(ctx, idArg)
	if err != nil {
		return err
	}

	var res *api.BookingActionResult
	switch action {
	case "approve":
		res, err = v.client.ApproveBooking(ctx, v.token, b.ID)
	case "decline":
		res, err = v.client.DeclineBooking(ctx, v.token, b.ID)
	case "cancel":
		res, err = v.client.CancelBooking(ctx, v.token, b.ID)
	default:
		return fmt.Errorf("unknown action %q", action)
	}
	if err != nil {
		return fmt.Errorf("failed to %s booking: %w", action, err)
	}

	fmt.Fprintf(v.out, "✓ %s: %s with %s\n", pastTense(action, b), v.formatRange(b.StartsAt, b.EndsAt, b.Requester.Timezone), b.Requester.DisplayName)
	v.warnEmails(res)
	return nil
}

// reschedule moves an invited booking to the start (and optional duration) given.
func (v *invitations) reschedule(ctx context.Context, idArg, startArg, durationArg string) error {
	start, err := parseLocalTime(startArg, v.loc)
	if err != nil {
		return err
	}
	b, err := v.resolve(ctx, idArg)
	if err != nil {
		return err
	}

	length := b.EndsAt.Sub(b.StartsAt)
	if durationArg != "" {
		length, err = time.ParseDuration(durationArg)
		if err != nil || length <= 0 {
			return fmt.Errorf("invalid --duration %q: use a positive length like 30m or 1h", durationArg)
		}
	}

	res, err := v.client.RescheduleBooking(ctx, v.token, b.ID, start, start.Add(length))
	if err != nil {
		return fmt.Errorf("failed to reschedule booking: %w", err)
	}
	fmt.Fprintf(v.out, "✓ Rescheduled to %s with %s\n", v.formatRange(start, start.Add(length), b.Requester.Timezone), b.Requester.DisplayName)
	v.warnEmails(res)
	return nil
}

func (v *invitations) warnEmails(res *api.BookingActionResult) {
	if res != nil && res.EmailsFailed {
		fmt.Fprintln(v.out, "Warning: the change was saved, but an email could not be sent.")
	}
}

// resolve finds the pending or invited booking whose ID starts with idArg.
func (v *invitations) resolve(ctx context.Context, idArg string) (*api.Booking, error) {
	all, err := v.client.ListBookings(ctx, v.token, []string{"pending", "invited"})
	if err != nil {
		return nil, fmt.Errorf("failed to list invitations: %w", err)
	}
	return matchBooking(all, idArg)
}

// matchBooking returns the one booking whose ID starts with prefix.
func matchBooking(bookings []api.Booking, prefix string) (*api.Booking, error) {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	if prefix == "" {
		return nil, fmt.Errorf("booking ID is required")
	}
	var found []int
	for i, b := range bookings {
		if strings.HasPrefix(strings.ToLower(b.ID), prefix) {
			found = append(found, i)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no pending or invited booking matches %q (run 'avail invitations' to list them)", prefix)
	case 1:
		return &bookings[found[0]], nil
	default:
		return nil, fmt.Errorf("%q matches %d bookings; use more of the ID", prefix, len(found))
	}
}

// shortIDs gives each booking the shortest ID prefix (at least 8 characters)
// that no other booking shares, so the list output can be pasted into a command.
func shortIDs(bookings []api.Booking) map[string]string {
	out := make(map[string]string, len(bookings))
	for _, b := range bookings {
		n := 8
		for n < len(b.ID) && sharesPrefix(bookings, b.ID, n) {
			n++
		}
		if n > len(b.ID) {
			n = len(b.ID)
		}
		out[b.ID] = b.ID[:n]
	}
	return out
}

func sharesPrefix(bookings []api.Booking, id string, n int) bool {
	for _, o := range bookings {
		if o.ID != id && len(o.ID) >= n && o.ID[:n] == id[:n] {
			return true
		}
	}
	return false
}

// parseLocalTime reads a start time in the given location. A trailing zone
// (RFC 3339) is honoured; otherwise the time is taken in loc.
func parseLocalTime(s string, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid --start %q: use a form like 2026-12-23T11:00", s)
}

// formatRange renders a time range in the host's timezone and, when the other
// person's timezone is known and different, theirs too.
func (v *invitations) formatRange(start, end time.Time, otherTZ *string) string {
	s := fmt.Sprintf("%s %s–%s", start.In(v.loc).Format("Mon 2 Jan"), start.In(v.loc).Format("15:04"), end.In(v.loc).Format("15:04"))
	if otherTZ == nil || *otherTZ == "" || *otherTZ == v.loc.String() {
		return s
	}
	other, err := time.LoadLocation(*otherTZ)
	if err != nil {
		return s
	}
	ostart := start.In(other)
	oend := end.In(other)
	if ostart.Format("2006-01-02") == start.In(v.loc).Format("2006-01-02") {
		return fmt.Sprintf("%s (%s–%s %s)", s, ostart.Format("15:04"), oend.Format("15:04"), cityName(*otherTZ))
	}
	return fmt.Sprintf("%s (%s %s–%s %s)", s, ostart.Format("Mon 2 Jan"), ostart.Format("15:04"), oend.Format("15:04"), cityName(*otherTZ))
}

func cityName(tz string) string {
	if i := strings.LastIndex(tz, "/"); i >= 0 {
		tz = tz[i+1:]
	}
	return strings.ReplaceAll(tz, "_", " ")
}

func answerLabel(a string) string {
	switch a {
	case "ACCEPTED":
		return "accepted"
	case "TENTATIVE":
		return "maybe"
	case "DECLINED":
		return "declined"
	default:
		return "awaiting reply"
	}
}

func pastTense(action string, b *api.Booking) string {
	switch action {
	case "approve":
		if b.Proposal != nil {
			return "Approved new time"
		}
		return "Approved"
	case "decline":
		if b.Proposal != nil {
			return "Declined new time"
		}
		return "Declined"
	default:
		return "Cancelled"
	}
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return s
}
