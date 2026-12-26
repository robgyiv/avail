package google

import (
	"context"
	"fmt"
	"os"
	"time"

	"golang.org/x/oauth2"
	calendar "google.golang.org/api/calendar/v3"
	"google.golang.org/api/option"

	cal "github.com/robgyiv/avail/internal/calendar"
	"github.com/robgyiv/avail/internal/config"
	"github.com/robgyiv/avail/pkg/availability"
)

// Provider implements the calendar.Provider interface for Google Calendar.
type Provider struct {
	token      *oauth2.Token
	config     *oauth2.Config
	client     *calendar.Service
	calendarID string                // Calendar ID: "primary", email address, or other calendar ID
	apiOptions []option.ClientOption // extra service options (tests)
}

const reauthHint = "run `avail auth` to sign in to Google again"

// NewProvider creates a new Google Calendar provider.
// Defaults to "primary" calendar. Use SetCalendarID to change it.
func NewProvider() *Provider {
	// For MVP, we'll need OAuth credentials
	// In production, these would come from config or environment variables
	return &Provider{
		calendarID: "primary", // Default to primary calendar
	}
}

// SetCalendarID sets the calendar ID to fetch events from.
// Can be "primary" for the main calendar or an email address for other calendars.
func (p *Provider) SetCalendarID(calendarID string) {
	p.calendarID = calendarID
}

// Authenticate performs OAuth2 authentication and stores the token.
func (p *Provider) Authenticate(ctx context.Context) error {
	// Get OAuth credentials from environment
	clientID := os.Getenv("GOOGLE_CLIENT_ID")
	clientSecret := os.Getenv("GOOGLE_CLIENT_SECRET")

	if clientID == "" || clientSecret == "" {
		return fmt.Errorf("OAuth credentials required (set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET environment variables)")
	}

	// OAuthConfig will set redirect URL in Authenticate function
	oauthConfig := OAuthConfig(clientID, clientSecret, "")

	token, err := Authenticate(ctx, oauthConfig)
	if err != nil {
		return fmt.Errorf("authentication failed: %w", err)
	}

	p.token = token

	// Store token in keyring
	tokenJSON, err := StoredCredentialsToJSON(token, clientID, clientSecret)
	if err != nil {
		return fmt.Errorf("failed to serialize token: %w", err)
	}

	if err := config.StoreToken(tokenJSON); err != nil {
		return fmt.Errorf("failed to store token: %w", err)
	}

	// Create calendar service
	service, err := NewCalendarService(ctx, oauthConfig, token, p.apiOptions...)
	if err != nil {
		return fmt.Errorf("failed to create calendar service: %w", err)
	}

	p.client = service
	p.config = oauthConfig
	return nil
}

// IsAuthenticated checks if the provider has a valid token.
func (p *Provider) IsAuthenticated() bool {
	if p.token == nil {
		return false
	}
	return p.token.Valid()
}

// LoadToken loads a token from the keyring, refreshing it if it has expired.
func (p *Provider) LoadToken(ctx context.Context) error {
	stored, err := config.GetToken()
	if err != nil {
		if err == config.ErrTokenNotFound {
			return fmt.Errorf("not signed in to Google; %s", reauthHint)
		}
		return fmt.Errorf("couldn't read your Google sign-in from the keyring (%w); %s", err, reauthHint)
	}

	token, saved, err := StoredCredentialsFromJSON(stored)
	if err != nil || (token.AccessToken == "" && token.RefreshToken == "") {
		return fmt.Errorf("saved Google sign-in is unreadable; %s", reauthHint)
	}

	// Client credentials: environment first, then those saved at auth time.
	clientID, clientSecret := os.Getenv("GOOGLE_CLIENT_ID"), os.Getenv("GOOGLE_CLIENT_SECRET")
	if clientID == "" || clientSecret == "" {
		clientID, clientSecret = saved.ClientID, saved.ClientSecret
	}
	oauthConfig := OAuthConfig(clientID, clientSecret, "")

	if !token.Valid() {
		if clientID == "" || clientSecret == "" {
			return fmt.Errorf("your Google sign-in has expired and can't be renewed; %s", reauthHint)
		}
		token, err = RefreshToken(ctx, oauthConfig, token)
		if err != nil {
			return fmt.Errorf("couldn't renew your Google sign-in; %s", reauthHint)
		}
		// Save the refreshed token (and client credentials) for next time.
		if updated, err := StoredCredentialsToJSON(token, clientID, clientSecret); err == nil {
			_ = config.StoreToken(updated)
		}
	}

	p.token = token
	p.config = oauthConfig

	service, err := NewCalendarService(ctx, oauthConfig, token, p.apiOptions...)
	if err != nil {
		return fmt.Errorf("failed to create calendar service: %w", err)
	}
	p.client = service
	return nil
}

// ListEvents fetches events from the specified Google Calendar.
func (p *Provider) ListEvents(ctx context.Context, start, end time.Time) ([]availability.Event, error) {
	if p.client == nil {
		return nil, fmt.Errorf("not signed in to Google; %s", reauthHint)
	}

	call := p.client.Events.List(p.calendarID).
		TimeMin(start.Format(time.RFC3339)).
		TimeMax(end.Format(time.RFC3339)).
		SingleEvents(true).
		OrderBy("startTime").
		Context(ctx)

	var result []availability.Event
	for {
		page, err := call.Do()
		if err != nil {
			return nil, fmt.Errorf("failed to list events: %w", err)
		}

		for _, item := range page.Items {
			event, ok, err := toEvent(item)
			if err != nil {
				return nil, err
			}
			if ok {
				result = append(result, event)
			}
		}

		if page.NextPageToken == "" {
			break
		}
		call.PageToken(page.NextPageToken)
	}

	return result, nil
}

// toEvent converts an API event. ok is false for events that don't block time.
func toEvent(item *calendar.Event) (event availability.Event, ok bool, err error) {
	if item.Status == "cancelled" || item.Transparency == "transparent" {
		return event, false, nil
	}
	for _, a := range item.Attendees {
		if a.Self && a.ResponseStatus == "declined" {
			return event, false, nil
		}
	}
	if item.Start == nil || item.Start.DateTime == "" {
		// All-day events (a date with no time) deliberately don't block time:
		// they're often birthdays or reminders. The engine skips them too.
		return event, false, nil
	}
	if item.End == nil {
		return event, false, fmt.Errorf("Google returned an event with no end time")
	}

	startTime, err := time.Parse(time.RFC3339, item.Start.DateTime)
	if err != nil {
		return event, false, fmt.Errorf("couldn't read the start time of a Google event (%q): %w", item.Start.DateTime, err)
	}
	endTime, err := time.Parse(time.RFC3339, item.End.DateTime)
	if err != nil {
		return event, false, fmt.Errorf("couldn't read the end time of a Google event (%q): %w", item.End.DateTime, err)
	}

	return availability.Event{Start: startTime, End: endTime, Title: item.Summary}, true, nil
}

// Ensure Provider implements the calendar.Provider interface.
var _ cal.Provider = (*Provider)(nil)
