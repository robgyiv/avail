package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robgyiv/avail/internal/api"
)

type fakeBookings struct {
	list      []api.Booking
	listErr   error
	calls     []string
	start     time.Time
	end       time.Time
	actionErr error
	result    *api.BookingActionResult
}

func (f *fakeBookings) ListBookings(ctx context.Context, token string, statuses []string) ([]api.Booking, error) {
	return f.list, f.listErr
}
func (f *fakeBookings) act(name, id string) (*api.BookingActionResult, error) {
	f.calls = append(f.calls, name+" "+id)
	if f.actionErr != nil {
		return nil, f.actionErr
	}
	return f.result, nil
}
func (f *fakeBookings) ApproveBooking(_ context.Context, _, id string) (*api.BookingActionResult, error) {
	return f.act("approve", id)
}
func (f *fakeBookings) DeclineBooking(_ context.Context, _, id string) (*api.BookingActionResult, error) {
	return f.act("decline", id)
}
func (f *fakeBookings) CancelBooking(_ context.Context, _, id string) (*api.BookingActionResult, error) {
	return f.act("cancel", id)
}
func (f *fakeBookings) RescheduleBooking(_ context.Context, _, id string, s, e time.Time) (*api.BookingActionResult, error) {
	f.start, f.end = s, e
	return f.act("reschedule", id)
}

func ptr(s string) *string { return &s }

func testInvitations(f *fakeBookings) (*invitations, *bytes.Buffer) {
	var out bytes.Buffer
	loc, _ := time.LoadLocation("Europe/London")
	return &invitations{client: f, token: "tok", loc: loc, out: &out}, &out
}

func sampleBookings() []api.Booking {
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) }
	return []api.Booking{
		{
			ID: "11111111-aaaa", Status: "invited", StartsAt: at(24, 10), EndsAt: at(24, 10).Add(30 * time.Minute),
			Requester: api.BookingRequester{DisplayName: "Sam", Answer: "TENTATIVE"},
			Host:      api.BookingHostAnswer{Answer: "ACCEPTED"},
		},
		{
			ID: "22222222-bbbb", Status: "pending", StartsAt: at(23, 10), EndsAt: at(23, 10).Add(30 * time.Minute),
			Requester: api.BookingRequester{DisplayName: "@alex", Timezone: ptr("Asia/Jakarta")},
			Message:   ptr("Quick  chat\nabout the plan"),
		},
		{
			ID: "33333333-cccc", Status: "invited", StartsAt: at(29, 10), EndsAt: at(29, 10).Add(30 * time.Minute),
			Proposal:  &api.BookingProposal{StartsAt: at(30, 10), EndsAt: at(30, 10).Add(30 * time.Minute)},
			Requester: api.BookingRequester{DisplayName: "Jo", Answer: "ACCEPTED"},
		},
	}
}

func TestInvitations_List(t *testing.T) {
	inv, out := testInvitations(&fakeBookings{list: sampleBookings()})
	if err := inv.list(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"Waiting for you:",
		"22222222  Wed 23 Dec 10:00–10:30 (17:00–17:30 Jakarta)  @alex",
		"message: Quick chat about the plan",
		"proposed new time: Wed 30 Dec 10:00–10:30",
		"Upcoming:",
		"11111111  Thu 24 Dec 10:00–10:30  Sam",
		"you: accepted, Sam: maybe",
		"Time zone: Europe/London",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "Waiting for you:") > strings.Index(got, "Upcoming:") {
		t.Errorf("waiting section should come first:\n%s", got)
	}
}

func TestInvitations_ListEmpty(t *testing.T) {
	inv, out := testInvitations(&fakeBookings{})
	if err := inv.list(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No pending requests") {
		t.Errorf("output = %q", out.String())
	}
}

func TestInvitations_ListError(t *testing.T) {
	inv, _ := testInvitations(&fakeBookings{listErr: errors.New("boom")})
	if err := inv.list(context.Background()); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

func TestInvitations_Act(t *testing.T) {
	tests := []struct{ action, id, wantCall, wantOut string }{
		{"approve", "2222", "approve 22222222-bbbb", "✓ Approved: Wed 23 Dec 10:00–10:30 (17:00–17:30 Jakarta) with @alex"},
		{"decline", "22222222", "decline 22222222-bbbb", "✓ Declined:"},
		{"cancel", "1111", "cancel 11111111-aaaa", "✓ Cancelled:"},
		{"approve", "3333", "approve 33333333-cccc", "✓ Approved new time:"},
		{"decline", "3333", "decline 33333333-cccc", "✓ Declined new time:"},
	}
	for _, tt := range tests {
		f := &fakeBookings{list: sampleBookings(), result: &api.BookingActionResult{}}
		inv, out := testInvitations(f)
		if err := inv.act(context.Background(), tt.action, tt.id); err != nil {
			t.Fatalf("%s %s: %v", tt.action, tt.id, err)
		}
		if len(f.calls) != 1 || f.calls[0] != tt.wantCall {
			t.Errorf("calls = %v, want %q", f.calls, tt.wantCall)
		}
		if !strings.Contains(out.String(), tt.wantOut) {
			t.Errorf("output %q missing %q", out.String(), tt.wantOut)
		}
	}
}

func TestInvitations_ActErrors(t *testing.T) {
	f := &fakeBookings{list: sampleBookings(), actionErr: errors.New("conflict: no longer allowed")}
	inv, _ := testInvitations(f)
	if err := inv.act(context.Background(), "approve", "1111"); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Errorf("err = %v", err)
	}
	if err := inv.act(context.Background(), "approve", "9999"); err == nil || !strings.Contains(err.Error(), "no pending or invited booking matches") {
		t.Errorf("err = %v", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("unmatched ID must not call the API: %v", f.calls)
	}
}

func TestInvitations_ActWarnsWhenEmailFailed(t *testing.T) {
	f := &fakeBookings{list: sampleBookings(), result: &api.BookingActionResult{EmailsFailed: true}}
	inv, out := testInvitations(f)
	if err := inv.act(context.Background(), "cancel", "1111"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "email could not be sent") {
		t.Errorf("output = %q", out.String())
	}
}

func TestInvitations_Reschedule(t *testing.T) {
	f := &fakeBookings{list: sampleBookings(), result: &api.BookingActionResult{}}
	inv, out := testInvitations(f)
	// 11:00 London on 23 Dec 2026 is 11:00 UTC (GMT); keep the booking's 30m length.
	if err := inv.reschedule(context.Background(), "1111", "2026-12-23T11:00", ""); err != nil {
		t.Fatal(err)
	}
	if f.calls[0] != "reschedule 11111111-aaaa" ||
		!f.start.Equal(time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC)) || f.end.Sub(f.start) != 30*time.Minute {
		t.Errorf("calls=%v start=%v end=%v", f.calls, f.start, f.end)
	}
	if !strings.Contains(out.String(), "✓ Rescheduled to Wed 23 Dec 11:00–11:30 with Sam") {
		t.Errorf("output = %q", out.String())
	}

	if err := inv.reschedule(context.Background(), "1111", "2026-12-23T11:00", "1h"); err != nil {
		t.Fatal(err)
	}
	if f.end.Sub(f.start) != time.Hour {
		t.Errorf("duration = %v", f.end.Sub(f.start))
	}
}

func TestInvitations_RescheduleInvalidInput(t *testing.T) {
	f := &fakeBookings{list: sampleBookings(), result: &api.BookingActionResult{}}
	inv, _ := testInvitations(f)
	for _, tt := range []struct{ start, dur, want string }{
		{"tomorrow", "", "invalid --start"},
		{"2026-12-23T11:00", "soon", "invalid --duration"},
		{"2026-12-23T11:00", "-5m", "invalid --duration"},
	} {
		err := inv.reschedule(context.Background(), "1111", tt.start, tt.dur)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("start=%q dur=%q: err = %v, want %q", tt.start, tt.dur, err, tt.want)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("invalid input must not call the API: %v", f.calls)
	}
}

func TestMatchBooking_Ambiguous(t *testing.T) {
	bs := []api.Booking{{ID: "abcd1111"}, {ID: "abcd2222"}}
	if _, err := matchBooking(bs, "abcd"); err == nil || !strings.Contains(err.Error(), "matches 2 bookings") {
		t.Errorf("err = %v", err)
	}
	if b, err := matchBooking(bs, "ABCD2"); err != nil || b.ID != "abcd2222" {
		t.Errorf("b=%v err=%v", b, err)
	}
	if _, err := matchBooking(bs, " "); err == nil {
		t.Error("empty prefix should fail")
	}
}

func TestShortIDs_ExtendsUntilUnique(t *testing.T) {
	bs := []api.Booking{{ID: "abcdefgh-1"}, {ID: "abcdefgh-2"}, {ID: "zzzzzzzz-3"}}
	ids := shortIDs(bs)
	if ids["abcdefgh-1"] != "abcdefgh-1" || ids["abcdefgh-2"] != "abcdefgh-2" || ids["zzzzzzzz-3"] != "zzzzzzzz" {
		t.Errorf("ids = %v", ids)
	}
}

func TestFormatRange_NextDayInOtherZone(t *testing.T) {
	inv, _ := testInvitations(&fakeBookings{})
	start := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	got := inv.formatRange(start, start.Add(30*time.Minute), ptr("Asia/Jakarta"))
	if want := "Wed 23 Dec 20:00–20:30 (Thu 24 Dec 03:00–03:30 Jakarta)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := inv.formatRange(start, start.Add(30*time.Minute), ptr("Not/AZone")); !strings.HasSuffix(got, "20:30") {
		t.Errorf("bad tz should be ignored, got %q", got)
	}
}

func TestParseLocalTime(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	got, err := parseLocalTime("2026-12-23T11:00", loc)
	if err != nil || !got.Equal(time.Date(2026, 12, 23, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("got %v, %v", got, err)
	}
	got, err = parseLocalTime("2026-12-23T11:00:00Z", loc)
	if err != nil || !got.Equal(time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("RFC3339: got %v, %v", got, err)
	}
}
