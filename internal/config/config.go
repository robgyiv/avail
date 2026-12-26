package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/robgyiv/avail/pkg/availability"
)

// Calendar represents a single calendar configuration.
type Calendar struct {
	Provider   string `toml:"provider"`              // "google", "network", "local"
	CalendarID string `toml:"calendar_id,omitempty"` // For Google Calendar: "primary" or email address
	URL        string `toml:"url,omitempty"`         // For network provider: public calendar URL
	Path       string `toml:"path,omitempty"`        // For local provider: path to .ics file
}

// Config represents the application configuration.
type Config struct {
	Timezone        string        `toml:"timezone"`
	MeetingDuration time.Duration `toml:"meeting_duration"`
	BufferDuration  time.Duration `toml:"buffer_duration"`
	WorkHoursStart  string        `toml:"work_hours_start"` // e.g., "09:00"
	WorkHoursEnd    string        `toml:"work_hours_end"`   // e.g., "17:00"
	IncludeWeekends bool          `toml:"include_weekends"` // deprecated: use WeekStart/WeekEnd instead
	WeekStart       int           `toml:"week_start"`       // ISO weekday availability starts on (1=Monday .. 7=Sunday), default 1
	WeekEnd         int           `toml:"week_end"`         // ISO weekday availability ends on (1=Monday .. 7=Sunday), default 5
	NumDaysAhead    int           `toml:"num_days_ahead"`   // number of working days to show ahead, default 5
	Calendars       []Calendar    `toml:"calendars"`        // Multiple calendars to aggregate
}

// WorkHours returns the WorkHours struct from config.
func (c *Config) WorkHours() (availability.WorkHours, error) {
	start, err := parseTime(c.WorkHoursStart)
	if err != nil {
		return availability.WorkHours{}, fmt.Errorf("invalid work_hours_start: %w", err)
	}

	end, err := parseTime(c.WorkHoursEnd)
	if err != nil {
		return availability.WorkHours{}, fmt.Errorf("invalid work_hours_end: %w", err)
	}

	return availability.WorkHours{
		Start: start,
		End:   end,
	}, nil
}

// parseTime parses a time string in HH:MM format and returns a Duration.
func parseTime(s string) (time.Duration, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("invalid time %q (want HH:MM, e.g. 09:00)", s)
	}

	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
}

// configTOML is an intermediate struct for TOML unmarshaling that handles duration strings.
type configTOML struct {
	Timezone        string     `toml:"timezone"`
	MeetingDuration string     `toml:"meeting_duration"` // e.g., "30m"
	BufferDuration  string     `toml:"buffer_duration"`  // e.g., "15m"
	WorkHoursStart  string     `toml:"work_hours_start"`
	WorkHoursEnd    string     `toml:"work_hours_end"`
	IncludeWeekends bool       `toml:"include_weekends"`
	WeekStart       int        `toml:"week_start"`
	WeekEnd         int        `toml:"week_end"`
	NumDaysAhead    int        `toml:"num_days_ahead"`
	Calendars       []Calendar `toml:"calendars"`
}

// ErrNotConfigured is returned by LoadDefaultPath when no config file exists yet.
var ErrNotConfigured = errors.New(`avail isn't set up yet. Run "avail init" to connect a calendar.`)

// DetectTimezone returns the system's IANA time zone name: the TZ environment
// variable, then the /etc/localtime symlink target, then "UTC".
func DetectTimezone() string {
	if tz := os.Getenv("TZ"); tz != "" && tz != "Local" {
		tz = strings.TrimPrefix(tz, ":")
		if _, err := time.LoadLocation(tz); err == nil {
			return tz
		}
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.LastIndex(target, "zoneinfo/"); i >= 0 {
			name := target[i+len("zoneinfo/"):]
			if _, err := time.LoadLocation(name); err == nil && name != "" {
				return name
			}
		}
	}
	return "UTC"
}

// Load reads, parses, defaults and validates the config file at path.
// If the file doesn't exist, it returns the default config (without calendars).
func Load(path string) (*Config, error) {
	data, err := readFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Default(), nil
		}
		return nil, err
	}

	var cfgTOML configTOML
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfgTOML); err != nil {
		var strict *toml.StrictMissingError
		if errors.As(err, &strict) && len(strict.Errors) > 0 {
			var keys []string
			for _, e := range strict.Errors {
				keys = append(keys, fmt.Sprintf("%q", strings.Join(e.Key(), ".")))
			}
			return nil, fmt.Errorf("%s: unknown config key %s", path, strings.Join(keys, ", "))
		}
		return nil, fmt.Errorf("%s: failed to parse config: %w", path, err)
	}

	cfg := &Config{
		Timezone:        cfgTOML.Timezone,
		WorkHoursStart:  cfgTOML.WorkHoursStart,
		WorkHoursEnd:    cfgTOML.WorkHoursEnd,
		IncludeWeekends: cfgTOML.IncludeWeekends,
		WeekStart:       cfgTOML.WeekStart,
		WeekEnd:         cfgTOML.WeekEnd,
		NumDaysAhead:    cfgTOML.NumDaysAhead,
		Calendars:       cfgTOML.Calendars,
	}

	// Parse durations from string format (e.g., "30m", "15m")
	cfg.MeetingDuration = 30 * time.Minute
	if cfgTOML.MeetingDuration != "" {
		d, err := time.ParseDuration(cfgTOML.MeetingDuration)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid meeting_duration %q: %w", path, cfgTOML.MeetingDuration, err)
		}
		cfg.MeetingDuration = d
	}
	// An explicit buffer_duration = "0m" is honoured; only an omitted key defaults.
	cfg.BufferDuration = 15 * time.Minute
	if cfgTOML.BufferDuration != "" {
		d, err := time.ParseDuration(cfgTOML.BufferDuration)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid buffer_duration %q: %w", path, cfgTOML.BufferDuration, err)
		}
		cfg.BufferDuration = d
	}

	if cfg.Timezone == "" {
		cfg.Timezone = DetectTimezone()
	}
	if cfg.WorkHoursStart == "" {
		cfg.WorkHoursStart = "09:00"
	}
	if cfg.WorkHoursEnd == "" {
		cfg.WorkHoursEnd = "17:00"
	}
	if cfg.WeekStart == 0 {
		cfg.WeekStart = 1 // Monday
	}
	if cfg.WeekEnd == 0 {
		if cfgTOML.IncludeWeekends {
			// Preserve the behavior of the deprecated include_weekends flag
			// for configs that haven't migrated to week_start/week_end yet.
			cfg.WeekEnd = 7 // Sunday
		} else {
			cfg.WeekEnd = 5 // Friday
		}
	}
	if cfg.NumDaysAhead == 0 {
		cfg.NumDaysAhead = 5
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return cfg, nil
}

// LoadDefaultPath loads the config from the default path. It returns
// ErrNotConfigured if there is no config file yet, and never writes anything.
func LoadDefaultPath() (*Config, error) {
	configPath, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return nil, ErrNotConfigured
	}
	cfg, err := Load(configPath)
	if err != nil {
		return nil, err
	}
	if len(cfg.Calendars) == 0 {
		return nil, fmt.Errorf("%s: no calendars configured; add a [[calendars]] section or run \"avail init --force\"", configPath)
	}
	return cfg, nil
}

// Validate checks that the config values are valid, including that at least
// one calendar is configured.
func (c *Config) Validate() error {
	if err := c.validate(); err != nil {
		return err
	}
	if len(c.Calendars) == 0 {
		return fmt.Errorf("at least one calendar must be configured in [[calendars]] section")
	}
	return nil
}

// validate checks everything except that calendars are present.
func (c *Config) validate() error {
	if c.Timezone == "" {
		return fmt.Errorf("timezone is required")
	}

	if c.MeetingDuration <= 0 {
		return fmt.Errorf("meeting_duration must be positive")
	}

	if c.BufferDuration < 0 {
		return fmt.Errorf("buffer_duration must be non-negative")
	}

	if c.WorkHoursStart == "" || c.WorkHoursEnd == "" {
		return fmt.Errorf("work hours start and end are required")
	}

	// Zero means "unset" (Load fills in the default before Validate would normally
	// see it), so only reject explicit out-of-range values here.
	if c.WeekStart != 0 && (c.WeekStart < 1 || c.WeekStart > 7) {
		return fmt.Errorf("week_start must be between 1 (Monday) and 7 (Sunday)")
	}

	if c.WeekEnd != 0 && (c.WeekEnd < 1 || c.WeekEnd > 7) {
		return fmt.Errorf("week_end must be between 1 (Monday) and 7 (Sunday)")
	}

	if c.NumDaysAhead < 0 {
		return fmt.Errorf("num_days_ahead must not be negative")
	}

	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return fmt.Errorf("timezone %q is not a valid IANA time zone (e.g. Europe/London)", c.Timezone)
	}

	for i, cal := range c.Calendars {
		if cal.Provider == "" {
			return fmt.Errorf("calendars[%d]: provider is required", i)
		}
		switch cal.Provider {
		case "google":
			// Google provider doesn't require calendar_id in config; defaults to "primary"
		case "network":
			if cal.URL == "" {
				return fmt.Errorf("calendars[%d]: url is required for network provider", i)
			}
		case "local":
			if cal.Path == "" {
				return fmt.Errorf("calendars[%d]: path is required for local provider", i)
			}
		default:
			return fmt.Errorf("calendars[%d]: unknown provider '%s' (supported: google, network, local)", i, cal.Provider)
		}
	}

	wh, err := c.WorkHours()
	if err != nil {
		return err
	}
	if wh.End <= wh.Start {
		return fmt.Errorf("work_hours_end (%s) must be after work_hours_start (%s)", c.WorkHoursEnd, c.WorkHoursStart)
	}

	return nil
}

// Save writes the config to a file.
// Durations are saved in human-readable string format (e.g., "30m", "15m").
func (c *Config) Save(path string) error {
	// Create a struct with string durations for TOML marshaling
	type configSave struct {
		Timezone        string     `toml:"timezone"`
		MeetingDuration string     `toml:"meeting_duration"`
		BufferDuration  string     `toml:"buffer_duration"`
		WorkHoursStart  string     `toml:"work_hours_start"`
		WorkHoursEnd    string     `toml:"work_hours_end"`
		IncludeWeekends bool       `toml:"include_weekends"`
		WeekStart       int        `toml:"week_start"`
		WeekEnd         int        `toml:"week_end"`
		NumDaysAhead    int        `toml:"num_days_ahead"`
		Calendars       []Calendar `toml:"calendars"`
	}

	cfgSave := configSave{
		Timezone:        c.Timezone,
		MeetingDuration: c.MeetingDuration.String(),
		BufferDuration:  c.BufferDuration.String(),
		WorkHoursStart:  c.WorkHoursStart,
		WorkHoursEnd:    c.WorkHoursEnd,
		IncludeWeekends: c.IncludeWeekends,
		WeekStart:       c.WeekStart,
		WeekEnd:         c.WeekEnd,
		NumDaysAhead:    c.NumDaysAhead,
		Calendars:       c.Calendars,
	}

	data, err := toml.Marshal(cfgSave)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	return writeFile(path, data)
}

// Default returns a default configuration with no calendars.
func Default() *Config {
	return &Config{
		Timezone:        DetectTimezone(),
		MeetingDuration: 30 * time.Minute,
		BufferDuration:  15 * time.Minute,
		WorkHoursStart:  "09:00",
		WorkHoursEnd:    "17:00",
		IncludeWeekends: false,
		WeekStart:       1,
		WeekEnd:         5,
		NumDaysAhead:    5,
	}
}

// readFile reads a file from disk.
func readFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// writeFile writes data to a file.
func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0600)
}

// NormalizeClock validates an HH:MM time and returns it zero-padded ("9:00" -> "09:00").
func NormalizeClock(s string) (string, error) {
	d, err := parseTime(strings.TrimSpace(s))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%02d:%02d", int(d.Hours()), int(d.Minutes())%60), nil
}

// ValidateTimezone checks that name is an IANA zone such as Europe/London.
func ValidateTimezone(name string) error {
	if name == "" || name == "Local" {
		return fmt.Errorf("timezone %q is not a valid IANA time zone (e.g. Europe/London)", name)
	}
	if _, err := time.LoadLocation(name); err != nil {
		return fmt.Errorf("timezone %q is not a valid IANA time zone (e.g. Europe/London)", name)
	}
	return nil
}
