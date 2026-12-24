package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Booking is one item of GET /v1/bookings, as the logged-in host sees it.
type Booking struct {
	ID              string            `json:"id"`
	Status          string            `json:"status"`
	StartsAt        time.Time         `json:"starts_at"`
	EndsAt          time.Time         `json:"ends_at"`
	Proposal        *BookingProposal  `json:"proposal"`
	ProposalOutcome *string           `json:"proposal_outcome"`
	Requester       BookingRequester  `json:"requester"`
	Host            BookingHostAnswer `json:"host"`
	Message         *string           `json:"message"`
	ExpiresAt       *time.Time        `json:"expires_at"`
	CancelledBy     *string           `json:"cancelled_by"`
	AllowedActions  []string          `json:"allowed_actions"`
}

// BookingProposal is a new time proposed by the requester, awaiting the host.
type BookingProposal struct {
	StartsAt  time.Time  `json:"starts_at"`
	EndsAt    time.Time  `json:"ends_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// BookingRequester is the other person in a booking.
type BookingRequester struct {
	DisplayName string  `json:"display_name"`
	Email       string  `json:"email,omitempty"` // only once invited
	Username    *string `json:"username"`
	Timezone    *string `json:"timezone"`
	Answer      string  `json:"answer"`
}

// BookingHostAnswer is the host's own answer.
type BookingHostAnswer struct {
	Answer string `json:"answer"`
}

// BookingActionResult is the response of the booking action routes.
type BookingActionResult struct {
	Booking Booking `json:"booking"`
	// EmailsFailed is true if the change was saved but an email it calls for
	// could not be sent.
	EmailsFailed bool `json:"emails_failed"`
}

// ListBookings returns the host's bookings with any of the given statuses.
// With no statuses the API default (pending and invited) applies.
func (c *Client) ListBookings(ctx context.Context, token string, statuses []string) ([]Booking, error) {
	path := "/v1/bookings"
	if len(statuses) > 0 {
		path += "?status=" + url.QueryEscape(strings.Join(statuses, ","))
	}
	body, err := c.do(ctx, http.MethodGet, path, token, nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Bookings []Booking `json:"bookings"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return resp.Bookings, nil
}

// ApproveBooking approves a pending request, or a requester's proposed time.
func (c *Client) ApproveBooking(ctx context.Context, token, id string) (*BookingActionResult, error) {
	return c.bookingAction(ctx, token, id, "approve", nil)
}

// DeclineBooking declines a pending request, or a requester's proposed time.
func (c *Client) DeclineBooking(ctx context.Context, token, id string) (*BookingActionResult, error) {
	return c.bookingAction(ctx, token, id, "decline", nil)
}

// CancelBooking cancels an invited booking.
func (c *Client) CancelBooking(ctx context.Context, token, id string) (*BookingActionResult, error) {
	return c.bookingAction(ctx, token, id, "cancel", nil)
}

// RescheduleBooking moves an invited booking to a new time.
func (c *Client) RescheduleBooking(ctx context.Context, token, id string, start, end time.Time) (*BookingActionResult, error) {
	return c.bookingAction(ctx, token, id, "reschedule", map[string]time.Time{
		"start": start.UTC(),
		"end":   end.UTC(),
	})
}

func (c *Client) bookingAction(ctx context.Context, token, id, action string, payload any) (*BookingActionResult, error) {
	body, err := c.do(ctx, http.MethodPost, "/v1/bookings/"+url.PathEscape(id)+"/"+action, token, payload)
	if err != nil {
		return nil, err
	}
	var res BookingActionResult
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return &res, nil
}

// do sends an authenticated request, with payload (if any) as a JSON body,
// and returns the response body of a 200 response.
func (c *Client) do(ctx context.Context, method, path, token string, payload any) ([]byte, error) {
	var reader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal request: %w", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "availability/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, handleHTTPError(resp.StatusCode, body)
	}
	return body, nil
}
