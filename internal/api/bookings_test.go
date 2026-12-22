package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{baseURL: srv.URL, httpClient: &http.Client{Timeout: 5 * time.Second}}
}

func TestClient_ListBookings(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/bookings" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.Query().Get("status"); got != "pending,invited" {
			t.Errorf("status = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		w.Write([]byte(`{"bookings":[{"id":"abc","status":"invited","starts_at":"2026-12-23T10:00:00Z","ends_at":"2026-12-23T10:30:00Z",
			"proposal":{"starts_at":"2026-12-24T10:00:00Z","ends_at":"2026-12-24T10:30:00Z"},
			"requester":{"display_name":"Alex","email":"a@example.com","username":null,"timezone":"Asia/Jakarta","answer":"ACCEPTED"},
			"host":{"answer":"NEEDS-ACTION"},"message":"hi","allowed_actions":["approve","decline"]}]}`))
	})
	got, err := c.ListBookings(context.Background(), "tok", []string{"pending", "invited"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "abc" || got[0].Proposal == nil || got[0].Requester.Answer != "ACCEPTED" ||
		got[0].Requester.Timezone == nil || *got[0].Requester.Timezone != "Asia/Jakarta" {
		t.Errorf("unexpected bookings: %+v", got)
	}
}

func TestClient_ListBookings_NoStatusUsesAPIDefault(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query %q", r.URL.RawQuery)
		}
		w.Write([]byte(`{"bookings":[]}`))
	})
	if _, err := c.ListBookings(context.Background(), "tok", nil); err != nil {
		t.Fatal(err)
	}
}

func TestClient_BookingActions(t *testing.T) {
	for _, action := range []string{"approve", "decline", "cancel"} {
		t.Run(action, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/bookings/id-1/"+action {
					t.Errorf("got %s %s", r.Method, r.URL.Path)
				}
				if r.ContentLength > 0 {
					t.Errorf("unexpected body for %s", action)
				}
				w.Write([]byte(`{"booking":{"id":"id-1","status":"invited"},"emails_failed":true}`))
			})
			var res *BookingActionResult
			var err error
			switch action {
			case "approve":
				res, err = c.ApproveBooking(context.Background(), "tok", "id-1")
			case "decline":
				res, err = c.DeclineBooking(context.Background(), "tok", "id-1")
			case "cancel":
				res, err = c.CancelBooking(context.Background(), "tok", "id-1")
			}
			if err != nil {
				t.Fatal(err)
			}
			if res.Booking.ID != "id-1" || !res.EmailsFailed {
				t.Errorf("unexpected result: %+v", res)
			}
		})
	}
}

func TestClient_RescheduleBooking(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/bookings/id-1/reschedule" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["start"] != "2026-12-23T11:00:00Z" || body["end"] != "2026-12-23T11:30:00Z" {
			t.Errorf("body = %v", body)
		}
		w.Write([]byte(`{"booking":{"id":"id-1"},"emails_failed":false}`))
	})
	loc := time.FixedZone("X", 3600)
	start := time.Date(2026, 12, 23, 12, 0, 0, 0, loc) // 11:00Z
	if _, err := c.RescheduleBooking(context.Background(), "tok", "id-1", start, start.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
}

func TestClient_BookingErrors(t *testing.T) {
	tests := []struct {
		status int
		body   string
		want   string
	}{
		{404, `{"error":{"code":"not_found","message":"Booking not found"}}`, "not found: Booking not found"},
		{409, `{"error":{"code":"slot_taken","message":"That time was just taken"}}`, "conflict: That time was just taken"},
		{403, `{"error":{"code":"forbidden","message":"You cannot do that on this booking"}}`, "forbidden: You cannot"},
		{401, `{}`, "unauthorized"},
	}
	for _, tt := range tests {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tt.status)
			w.Write([]byte(tt.body))
		})
		_, err := c.CancelBooking(context.Background(), "tok", "x")
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("status %d: err = %v, want containing %q", tt.status, err, tt.want)
		}
	}
}
