package url

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strings"
	"time"

	cal "github.com/robgyiv/avail/internal/calendar"
	"github.com/robgyiv/avail/internal/calendar/ical"
	"github.com/robgyiv/avail/pkg/availability"
)

// Provider implements the calendar.Provider interface for public calendar URLs.
// Works with any public calendar that serves iCalendar (.ics) format:
// - Apple/iCloud public calendars
// - Google Calendar public feeds
// - CalDAV server public calendars
// - Any HTTP/HTTPS endpoint serving .ics format
type Provider struct {
	calendarURL string
	urlErr      error // set when the configured URL is unusable
	client      *http.Client
}

// NewProvider creates a new URL provider for public calendars.
func NewProvider() *Provider {
	return &Provider{
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// NewProviderFromURL creates a provider with a specific public calendar URL.
func NewProviderFromURL(calendarURL string) *Provider {
	normalized, urlErr := normalizeCalendarURL(calendarURL)
	return &Provider{
		calendarURL: normalized,
		urlErr:      urlErr,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// errBadScheme explains the URL schemes that are accepted.
var errBadScheme = errors.New("url must start with https://, http:// or webcal://")

// normalizeCalendarURL converts webcal:// URLs to https:// and checks the scheme.
func normalizeCalendarURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "webcal://"):
		return "https://" + raw[len("webcal://"):], nil
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"):
		return raw, nil
	}
	return "", errBadScheme
}

// Check reports why the configured URL can't be used, if so.
func (p *Provider) Check() error {
	return p.urlErr
}

// describeFetchError describes a failed request without the URL, which may hold a
// secret token (the text of a *url.Error includes it).
func describeFetchError(err error) error {
	var urlErr *neturl.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return fmt.Errorf("failed to fetch calendar: %w", err)
}

// fetch downloads the calendar and returns its text.
func (p *Provider) fetch(ctx context.Context) (string, error) {
	if p.urlErr != nil {
		return "", p.urlErr
	}
	if p.calendarURL == "" {
		return "", fmt.Errorf("public calendar URL required")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", p.calendarURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", describeFetchError(err))
	}
	req.Header.Set("User-Agent", "availability/1.0")

	resp, err := p.client.Do(req)
	if err != nil {
		return "", describeFetchError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to fetch calendar: server replied %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read calendar data: %w", describeFetchError(err))
	}
	if err := ical.ValidateFeed(string(body)); err != nil {
		return "", err
	}
	return string(body), nil
}

// Authenticate checks that the public calendar URL can be fetched (no actual
// authentication is needed).
func (p *Provider) Authenticate(ctx context.Context) error {
	_, err := p.fetch(ctx)
	return err
}

// IsAuthenticated checks if the provider has a calendar URL.
func (p *Provider) IsAuthenticated() bool {
	return p.calendarURL != "" && p.urlErr == nil
}

// ListEvents fetches events from the public calendar URL.
func (p *Provider) ListEvents(ctx context.Context, start, end time.Time) ([]availability.Event, error) {
	data, err := p.fetch(ctx)
	if err != nil {
		return nil, err
	}
	events, err := ical.ParseCalendar(data, start, end)
	if err != nil {
		return nil, fmt.Errorf("failed to parse calendar: %w", err)
	}
	return events, nil
}

// Ensure Provider implements the calendar.Provider interface.
var _ cal.Provider = (*Provider)(nil)
