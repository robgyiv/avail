package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	localcal "github.com/robgyiv/avail/internal/calendar/local"
	urlcal "github.com/robgyiv/avail/internal/calendar/url"
	"github.com/robgyiv/avail/internal/config"
)

// checkCalendar reads a calendar once, so a wrong link or file is caught during
// setup rather than later. Google calendars can't be read until after sign-in.
// It is swapped out in tests.
var checkCalendar = func(ctx context.Context, c config.Calendar) error {
	now := time.Now()
	var err error
	switch c.Provider {
	case "network":
		_, err = urlcal.NewProviderFromURL(c.URL).ListEvents(ctx, now, now.AddDate(0, 0, 1))
	case "local":
		_, err = localcal.NewProviderFromPath(c.Path).ListEvents(ctx, now, now.AddDate(0, 0, 1))
	}
	return err
}

type initOptions struct {
	url, file, calendarID string
	google                bool
	timezone, start, end  string
	force                 bool
}

// newInitCmd creates the init command.
func newInitCmd() *cobra.Command {
	var o initOptions

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Set up avail by connecting a calendar",
		Long: `Creates your config file. With no flags it asks a few questions; with --url,
--file or --google it runs without prompting.

Your config is written to ~/.config/avail/config.toml (or $XDG_CONFIG_HOME/avail).`,
		Example: `  avail init
  avail init --url https://example.com/calendar.ics --timezone Europe/London
  avail init --file ~/calendar.ics --work-start 08:00 --work-end 16:00
  avail init --google`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInit(cmd, o)
		},
	}

	f := cmd.Flags()
	f.StringVar(&o.url, "url", "", "calendar link (.ics URL; webcal:// is fine)")
	f.StringVar(&o.file, "file", "", "path to a local .ics file")
	f.BoolVar(&o.google, "google", false, "use Google Calendar")
	f.StringVar(&o.calendarID, "calendar-id", "", "Google calendar ID, with --google (default: primary)")
	f.StringVar(&o.timezone, "timezone", "", "IANA time zone, e.g. Europe/London (default: detected)")
	f.StringVar(&o.start, "work-start", "", "start of your working day, HH:MM (default: 09:00)")
	f.StringVar(&o.end, "work-end", "", "end of your working day, HH:MM (default: 17:00)")
	f.BoolVar(&o.force, "force", false, "overwrite an existing config file")

	return cmd
}

func runInit(cmd *cobra.Command, o initOptions) error {
	out := cmd.OutOrStdout()

	sources := 0
	for _, set := range []bool{o.url != "", o.file != "", o.google} {
		if set {
			sources++
		}
	}
	if sources > 1 {
		return usageError{errors.New("--url, --file and --google can't be combined; pick one")}
	}
	if o.calendarID != "" && !o.google {
		return usageError{errors.New("--calendar-id only applies with --google")}
	}

	path, err := config.ConfigPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil && !o.force {
		return fmt.Errorf("a config already exists at %s\nEdit it directly, or re-run with --force to replace it", path)
	}

	cfg := config.Default()
	var cal config.Calendar

	if sources == 1 {
		cal, err = calendarFromFlags(o)
		if err != nil {
			return err
		}
		if err := checkCalendar(cmd.Context(), cal); err != nil {
			return fmt.Errorf("couldn't read that calendar, so nothing was saved: %w", err)
		}
		if o.timezone != "" {
			if err := config.ValidateTimezone(o.timezone); err != nil {
				return err
			}
			cfg.Timezone = o.timezone
		}
		if o.start != "" {
			if cfg.WorkHoursStart, err = normalizeFlagClock("--work-start", o.start); err != nil {
				return err
			}
		}
		if o.end != "" {
			if cfg.WorkHoursEnd, err = normalizeFlagClock("--work-end", o.end); err != nil {
				return err
			}
		}
	} else {
		p := &prompter{ctx: cmd.Context(), in: bufio.NewReader(cmd.InOrStdin()), out: out}
		if cal, err = p.askCalendar(); err != nil {
			return err
		}
		if cfg.Timezone, err = p.ask("Time zone", cfg.Timezone, o.timezone, config.ValidateTimezone); err != nil {
			return err
		}
		clock := func(s string) error { _, err := config.NormalizeClock(s); return err }
		if cfg.WorkHoursStart, err = p.ask("Work day starts (HH:MM)", cfg.WorkHoursStart, o.start, clock); err != nil {
			return err
		}
		if cfg.WorkHoursEnd, err = p.ask("Work day ends (HH:MM)", cfg.WorkHoursEnd, o.end, clock); err != nil {
			return err
		}
		cfg.WorkHoursStart, _ = config.NormalizeClock(cfg.WorkHoursStart)
		cfg.WorkHoursEnd, _ = config.NormalizeClock(cfg.WorkHoursEnd)
	}

	cfg.Calendars = []config.Calendar{cal}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := config.EnsureConfigDir(); err != nil {
		return fmt.Errorf("couldn't create the config directory: %w", err)
	}
	if err := cfg.Save(path); err != nil {
		return fmt.Errorf("couldn't write %s: %w", path, err)
	}

	fmt.Fprintf(out, "\nSaved your config to %s\n\n", path)
	if cal.Provider == "google" {
		fmt.Fprintln(out, `Next: set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET (an OAuth client of type
"Desktop app"), run "avail auth", then "avail show".`)
	} else {
		fmt.Fprintln(out, `Next: run "avail show" to see your free time.`)
	}
	return nil
}

func normalizeFlagClock(flag, v string) (string, error) {
	s, err := config.NormalizeClock(v)
	if err != nil {
		return "", fmt.Errorf("%s: %w", flag, err)
	}
	return s, nil
}

func calendarFromFlags(o initOptions) (config.Calendar, error) {
	switch {
	case o.url != "":
		u, err := checkURL(o.url)
		if err != nil {
			return config.Calendar{}, fmt.Errorf("--url: %w", err)
		}
		return config.Calendar{Provider: "network", URL: u}, nil
	case o.file != "":
		p, err := checkFile(o.file)
		if err != nil {
			return config.Calendar{}, fmt.Errorf("--file: %w", err)
		}
		return config.Calendar{Provider: "local", Path: p}, nil
	}
	id := strings.TrimSpace(o.calendarID)
	if id == "" {
		id = "primary"
	}
	return config.Calendar{Provider: "google", CalendarID: id}, nil
}

// checkURL accepts http(s) and webcal links and returns an https/http URL.
func checkURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "webcal://"); ok {
		s = "https://" + rest
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%q isn't a calendar link: it should start with https:// (or webcal://)", s)
	}
	return s, nil
}

// checkFile expands ~, makes the path absolute and checks that the file exists.
func checkFile(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "~" || strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			s = filepath.Join(home, strings.TrimPrefix(s, "~"))
		}
	}
	abs, err := filepath.Abs(s)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("can't read %s: %w", abs, errors.Unwrap(err))
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a folder, not an .ics file", abs)
	}
	return abs, nil
}

// prompter asks questions on out and reads answers from in.
type prompter struct {
	ctx context.Context
	in  *bufio.Reader
	out io.Writer
}

var errInputEnded = errors.New(`input ended before setup finished. Run "avail init --help" for the non-interactive flags`)

// line reads one answer. EOF with nothing typed is an error.
func (p *prompter) line() (string, error) {
	s, err := p.in.ReadString('\n')
	if err != nil && (err != io.EOF || strings.TrimSpace(s) == "") {
		if err == io.EOF {
			return "", errInputEnded
		}
		return "", err
	}
	return strings.TrimSpace(s), nil
}

// ask prompts until validate accepts the answer. An empty answer takes def. If
// preset is non-empty it is used without prompting (and must validate).
func (p *prompter) ask(label, def, preset string, validate func(string) error) (string, error) {
	if preset != "" {
		if err := validate(preset); err != nil {
			return "", err
		}
		return preset, nil
	}
	for {
		if def != "" {
			fmt.Fprintf(p.out, "%s [%s]: ", label, def)
		} else {
			fmt.Fprintf(p.out, "%s: ", label)
		}
		s, err := p.line()
		if err != nil {
			return "", err
		}
		if s == "" {
			s = def
		}
		if err := validate(s); err != nil {
			fmt.Fprintf(p.out, "  %v\n", err)
			continue
		}
		return s, nil
	}
}

func (p *prompter) askCalendar() (config.Calendar, error) {
	fmt.Fprint(p.out, `Welcome to avail. Let's connect a calendar.

Where does your calendar live?
  1) A calendar link (an .ics URL, e.g. a secret iCal address)
  2) A local .ics file
  3) Google Calendar
`)
	choice, err := p.ask("Choose 1, 2 or 3", "", "", func(s string) error {
		if s != "1" && s != "2" && s != "3" {
			return errors.New("please enter 1, 2 or 3")
		}
		return nil
	})
	if err != nil {
		return config.Calendar{}, err
	}
	switch choice {
	case "1":
		u, err := p.ask("Calendar link", "", "", func(s string) error {
			u, err := checkURL(s)
			if err != nil {
				return err
			}
			return checkCalendar(p.ctx, config.Calendar{Provider: "network", URL: u})
		})
		if err != nil {
			return config.Calendar{}, err
		}
		u, _ = checkURL(u)
		return config.Calendar{Provider: "network", URL: u}, nil
	case "2":
		f, err := p.ask("Path to .ics file", "", "", func(s string) error {
			f, err := checkFile(s)
			if err != nil {
				return err
			}
			return checkCalendar(p.ctx, config.Calendar{Provider: "local", Path: f})
		})
		if err != nil {
			return config.Calendar{}, err
		}
		f, _ = checkFile(f)
		return config.Calendar{Provider: "local", Path: f}, nil
	}
	id, err := p.ask("Google calendar ID", "primary", "", func(s string) error {
		if strings.ContainsAny(s, " \t") {
			return errors.New("a calendar ID has no spaces (use \"primary\" or an email address)")
		}
		return nil
	})
	if err != nil {
		return config.Calendar{}, err
	}
	return config.Calendar{Provider: "google", CalendarID: id}, nil
}
