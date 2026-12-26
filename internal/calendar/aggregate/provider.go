package aggregate

import (
	"context"
	"fmt"
	neturl "net/url"
	"os"
	"strings"
	"time"

	cal "github.com/robgyiv/avail/internal/calendar"
	googlecal "github.com/robgyiv/avail/internal/calendar/google"
	localcal "github.com/robgyiv/avail/internal/calendar/local"
	urlcal "github.com/robgyiv/avail/internal/calendar/url"
	"github.com/robgyiv/avail/internal/config"
	"github.com/robgyiv/avail/pkg/availability"
)

// Provider aggregates multiple calendar providers and merges their events.
// When multiple calendars have overlapping busy times, the merged result treats
// the union of all busy times as busy (conservative approach).
type Provider struct {
	providers []cal.Provider
	labels    []string // description of each provider, for errors
	warnings  []string
}

// NewProvider creates a new aggregate provider from calendar configurations.
// It initializes all configured calendars and loads their credentials if needed.
// It fails closed: if any calendar can't be loaded, it returns an error naming
// each one, because silently dropping a calendar would show busy time as free.
func NewProvider(calendars []config.Calendar) (*Provider, error) {
	if len(calendars) == 0 {
		return nil, fmt.Errorf("no calendars configured")
	}

	p := &Provider{
		providers: make([]cal.Provider, 0, len(calendars)),
		warnings:  make([]string, 0),
	}
	var failures []string

	for i, calCfg := range calendars {
		provider, err := loadProvider(calCfg)
		if err != nil {
			failures = append(failures, describeFailure(i, calCfg, err))
			continue
		}
		p.providers = append(p.providers, provider)
		p.labels = append(p.labels, describeCalendar(i, calCfg))
	}

	if len(failures) > 0 {
		return nil, failureError("couldn't load", failures)
	}
	return p, nil
}

// loadProvider creates a provider and loads its credentials if it needs any.
func loadProvider(calCfg config.Calendar) (cal.Provider, error) {
	provider, err := createProvider(calCfg)
	if err != nil {
		return nil, err
	}
	if checker, ok := provider.(interface{ Check() error }); ok {
		if err := checker.Check(); err != nil {
			return nil, err
		}
	}
	// For providers that need authentication (google), load credentials
	if calCfg.Provider != "local" && !provider.IsAuthenticated() {
		loadable, ok := provider.(interface{ LoadToken(context.Context) error })
		if !ok {
			return nil, fmt.Errorf("not authenticated; run `avail auth`")
		}
		if err := loadable.LoadToken(context.Background()); err != nil {
			return nil, err
		}
	}
	return provider, nil
}

// describeCalendar names a calendar by its position in the config and where it is,
// without secrets: URLs are reduced to their host.
func describeCalendar(i int, calCfg config.Calendar) string {
	var where string
	switch calCfg.Provider {
	case "local":
		where = calCfg.Path
	case "network":
		if u, err := neturl.Parse(calCfg.URL); err == nil && u.Host != "" {
			where = u.Host
		}
	case "google":
		where = calCfg.CalendarID
		if where == "" {
			where = "primary"
		}
	}
	if where == "" {
		return fmt.Sprintf("calendar %d (%s)", i+1, calCfg.Provider)
	}
	return fmt.Sprintf("calendar %d (%s: %s)", i+1, calCfg.Provider, where)
}

func describeFailure(i int, calCfg config.Calendar, err error) string {
	return fmt.Sprintf("%s: %v", describeCalendar(i, calCfg), err)
}

func failureError(verb string, failures []string) error {
	noun := "a calendar"
	if len(failures) > 1 {
		noun = fmt.Sprintf("%d calendars", len(failures))
	}
	return fmt.Errorf("%s %s, so your free time can't be worked out reliably:\n  - %s",
		verb, noun, strings.Join(failures, "\n  - "))
}

// createProvider creates a single calendar provider based on configuration.
func createProvider(calCfg config.Calendar) (cal.Provider, error) {
	switch calCfg.Provider {
	case "google":
		provider := googlecal.NewProvider()
		// If calendar_id is specified, set it on the provider
		if calCfg.CalendarID != "" {
			provider.SetCalendarID(calCfg.CalendarID)
		}
		return provider, nil
	case "network":
		if calCfg.URL == "" {
			return nil, fmt.Errorf("url is required for network provider")
		}
		return urlcal.NewProviderFromURL(calCfg.URL), nil
	case "local":
		if calCfg.Path == "" {
			return nil, fmt.Errorf("path is required for local provider")
		}
		return localcal.NewProviderFromPath(calCfg.Path), nil
	default:
		return nil, fmt.Errorf("unknown provider: %s", calCfg.Provider)
	}
}

// ListEvents fetches events from all configured calendars and merges them.
// If any calendar fails, it returns an error naming every failure rather than
// partial results, which would show busy time as free.
func (p *Provider) ListEvents(ctx context.Context, start, end time.Time) ([]availability.Event, error) {
	allEvents := make([]availability.Event, 0)
	var failures []string

	for i, provider := range p.providers {
		events, err := provider.ListEvents(ctx, start, end)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", p.labels[i], err))
			continue
		}
		allEvents = append(allEvents, events...)
	}

	if len(failures) > 0 {
		return nil, failureError("couldn't read", failures)
	}
	return allEvents, nil
}

// Authenticate authenticates all providers that support it.
// Returns an error if authentication fails for any provider.
func (p *Provider) Authenticate(ctx context.Context) error {
	for i, provider := range p.providers {
		if err := provider.Authenticate(ctx); err != nil {
			return fmt.Errorf("failed to authenticate calendar %d: %w", i+1, err)
		}
	}
	return nil
}

// IsAuthenticated returns true if at least one provider is authenticated.
// In practice, since we skip unauthenticated providers in NewProvider,
// this should always return true for loaded providers.
func (p *Provider) IsAuthenticated() bool {
	for _, provider := range p.providers {
		if provider.IsAuthenticated() {
			return true
		}
	}
	return false
}

// Warnings returns any non-fatal warnings that occurred during provider initialization.
// These should be displayed to the user so they can verify all expected calendars are loaded.
func (p *Provider) Warnings() []string {
	return p.warnings
}

// PrintWarnings outputs any warnings to stderr.
func (p *Provider) PrintWarnings() {
	for _, warning := range p.warnings {
		fmt.Fprintf(os.Stderr, "⚠️  %s\n", warning)
	}
}
