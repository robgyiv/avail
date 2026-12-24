# avail

Remove manual checking and generate up-to-date availability you can share.

## What avail is

- A local-first availability generator
- Privacy-first by design
- Works in your terminal
- Produces text you can share with guests easily

## What avail is not

- A scheduler
- A booking system
- A calendar writer

## How it works

1. Read your calendar (locally where possible)
2. Derive free/busy availability
3. Generate human-friendly output
4. Optionally publish a live link

## Privacy model

**This CLI is local-first and privacy-first by design:**

- Event details never leave your machine
- Only derived availability is shared, and only if you choose to `avail push`
- Read-only access wherever possible

`avail push` sends:

- The start and end time of each free block
- Your configured timezone
- The date range the blocks cover
- A timestamp of when the data was generated

It never sends event titles, attendees, locations or descriptions. Your avail.website API token goes with the request to authenticate it.

The hosted service (avail.website) may separately offer an optional Google Calendar link for people who don't want to run a CLI. That's a convenience trade-off, not a replacement — the local-first workflow described here remains fully supported and requires no calendar access on our servers at all.

## Philosophy

Avail assists conversations — it does not automate them.

**NOTE**: This project is under active development and breaking changes are likely.

---

## Setup

### Install

Prebuilt binaries for macOS and Linux (amd64 and arm64) are attached to every
[release](https://github.com/robgyiv/avail/releases). No Go toolchain required.

```bash
# Pick your version, OS and architecture
VERSION=v0.1.0
OS=darwin   # or linux
ARCH=arm64  # or amd64

curl -fsSLO "https://github.com/robgyiv/avail/releases/download/${VERSION}/avail_${VERSION}_${OS}_${ARCH}.tar.gz"
tar -xzf "avail_${VERSION}_${OS}_${ARCH}.tar.gz"
sudo mv avail /usr/local/bin/avail

avail --version
```

Each release also ships a `checksums.txt` you can verify against:

```bash
curl -fsSLO "https://github.com/robgyiv/avail/releases/download/${VERSION}/checksums.txt"
shasum -a 256 -c checksums.txt --ignore-missing
```

On macOS, Gatekeeper may block the binary on first run because the release
archives are not notarized. Clear the quarantine attribute with:

```bash
xattr -d com.apple.quarantine /usr/local/bin/avail
```

Alternatively, install with Go directly:

```bash
go install github.com/robgyiv/avail/cmd/avail@latest
```

### Prerequisites for building from source

- Go 1.21 or later

### Building from Source

```bash
# Clone the repository
git clone https://github.com/robgyiv/avail.git
cd avail

# Build the binary
go build -o bin/avail ./cmd/avail

# Or install directly
go install ./cmd/avail
```

Source builds report `avail version dev`; release archives report their tag.

### Development

```bash
# Run tests
go test ./...

# Build for multiple platforms
GOOS=darwin GOARCH=arm64 go build -o bin/avail-darwin-arm64 ./cmd/avail
GOOS=linux GOARCH=amd64 go build -o bin/avail-linux-amd64 ./cmd/avail
GOOS=windows GOARCH=amd64 go build -o bin/avail-windows-amd64.exe ./cmd/avail
```

---

## Usage

Currently, the following commands are implemented:

### Configuration

On first run, `avail` will create a default configuration file at `~/.config/avail/config.toml`. You can customize:

- `timezone` - Your timezone (default: "UTC")
- `meeting_duration` - Default meeting duration (default: 30 minutes)
- `work_hours_start` - Start of work day (default: "09:00")
- `work_hours_end` - End of work day (default: "17:00")
- `week_start` - First day of your working week, ISO weekday `1`-`7` (Monday=1 .. Sunday=7) (default: 1)
- `week_end` - Last day of your working week, ISO weekday `1`-`7` (default: 5)
- `num_days_ahead` - Number of working days to show ahead (default: 5)
- `include_weekends` - Deprecated, use `week_start`/`week_end` instead. Include Saturday/Sunday availability (default: false)
- `[[calendars]]` - Array of calendar configurations (supports multiple calendars)

`avail show`, `avail copy`, and `avail push` always look ahead by *working* days, not calendar days — running `avail show` on a Thursday with the default `week_start`/`week_end` shows Thu, Fri, Mon, Tue, Wed (5 working days), skipping the weekend in between. Set `week_end = 7` to include weekends, or set `num_days_ahead` higher (e.g. `10`) to look further ahead, e.g. into next week.

Each calendar entry requires:
- `provider` - Calendar provider: `"google"`, `"network"`, or `"local"`
- `calendar_id` - (Google only, optional) Calendar ID: `"primary"` or email address (default: "primary")
- `url` - (Network only) Public calendar URL
- `path` - (Local only) Path to .ics file

Example config with multiple calendars (Google + Network + Local):

```toml
timezone = "America/New_York"
meeting_duration = "30m"
work_hours_start = "09:00"
work_hours_end = "17:00"
week_start = 1
week_end = 5
num_days_ahead = 5

[[calendars]]
provider = "google"
calendar_id = "primary"

[[calendars]]
provider = "google"
calendar_id = "work@example.com"

[[calendars]]
provider = "network"
url = "https://calendar.example.com/public.ics"

[[calendars]]
provider = "local"
path = "~/Desktop/calendar.ics"
```

Example config for single Google Calendar:

```toml
timezone = "America/New_York"
meeting_duration = "30m"
work_hours_start = "09:00"
work_hours_end = "17:00"
week_start = 1
week_end = 5
num_days_ahead = 5

[[calendars]]
provider = "google"
calendar_id = "primary"
```

Example config for single public calendar URL:

```toml
timezone = "America/New_York"

[[calendars]]
provider = "network"
url = "https://calendar.example.com/public.ics"
```

Example config for single local file:

```toml
[[calendars]]
provider = "local"
path = "~/Desktop/calendar.ics"
```

### Authentication

Before using `avail`, you need to configure and authenticate with your calendar providers. The tool supports:

- **Google Calendar** (OAuth2) - supports multiple calendars per account
- **Public Calendar URLs** (any service serving iCalendar format - privacy-first, read-only)
- **Local Calendar Files** (.ics files)

You can mix and match providers - configure multiple calendars of different types and avail will fetch from all of them.

**Configuration-first approach:** Add all your calendars to the config file first, then run `avail auth` to authenticate.

#### Google Calendar Setup (OAuth2)

Avail requires you to create your own OAuth application for privacy. We don't provide shared credentials to ensure your calendar data never passes through third-party servers when using this library.

1. **Configure calendars:**
   Edit `~/.config/avail/config.toml` and add one or more Google Calendar entries:

   ```toml
   [[calendars]]
   provider = "google"
   calendar_id = "primary"

   [[calendars]]
   provider = "google"
   calendar_id = "work@example.com"
   ```

   - `calendar_id = "primary"` - Your main calendar
   - `calendar_id = "email@gmail.com"` - Other calendars you own (using their email address)

2. **Create OAuth credentials:**

   - Go to [Google Cloud Console](https://console.cloud.google.com/apis/credentials)
   - Create a new project (or select existing)
   - Enable the Google Calendar API
   - Create OAuth 2.0 Client ID
     - Application type: **Desktop app**
     - Name: "Avail CLI" (or any name you prefer)
   - Note your Client ID and Client Secret

3. **Set environment variables:**

   ```bash
   export GOOGLE_CLIENT_ID="your-client-id"
   export GOOGLE_CLIENT_SECRET="your-client-secret"
   ```

4. **Authenticate:**

   ```bash
   avail auth
   ```

   This opens a browser for OAuth authentication once (the token covers all your Google Calendars). The token is stored securely in your system keyring.

**Privacy:** Your OAuth credentials are used only by your local CLI. Calendar data is processed locally and never sent to any third-party servers.

#### Public Calendar URL Setup

Avail can fetch events from any publicly accessible calendar URL that serves iCalendar (.ics) format. You can add multiple public calendars.

**Supported sources:**

- Apple/iCloud public calendars
- Google Calendar public feeds
- CalDAV server public calendars
- Any HTTP/HTTPS endpoint serving `.ics` format

**Setup:**

1. **Configure calendars:**
   Edit `~/.config/avail/config.toml` and add one or more public calendar entries:

   ```toml
   [[calendars]]
   provider = "network"
   url = "https://calendar.example.com/public.ics"

   [[calendars]]
   provider = "network"
   url = "https://another-calendar.example.com/feed.ics"
   ```

   To get your public calendar URL:

   - **Apple/iCloud**: Open Calendar app → Calendars → Info icon → Toggle "Public Calendar" → "Share Link"
   - **Google Calendar**: Calendar Settings → Integrate calendar → Public URL
   - **Other services**: Check your calendar provider's documentation for public feed URLs

2. **Use directly:**

   ```bash
   avail show
   ```

   No authentication needed - public calendars are read directly from the URLs.

**Privacy Note:** Only works with calendars explicitly made public. Private calendars require OAuth authentication (see Google Calendar setup). Public calendar URLs are readable by anyone with the URL.

**URL formats:**

- `https://` URLs (recommended)
- `http://` URLs (if server doesn't support HTTPS)
- `webcal://` URLs (automatically converted to `https://`)

#### Local Calendar File Setup

Use one or more local `.ics` files on your filesystem. You can mix different exported calendars together.

To export your calendar:

1. Open your calendar application:

   - macOS: Calendar.app (File > Export > Export...)
   - Google Calendar: Settings > Export calendar
   - Other: Check your calendar app's export options

2. Export as .ics format and note the filepath(s).

3. **Configure calendars:**
   Edit `~/.config/avail/config.toml` and add one or more local calendar entries:

   ```toml
   [[calendars]]
   provider = "local"
   path = "~/Desktop/personal.ics"

   [[calendars]]
   provider = "local"
   path = "~/Desktop/work.ics"
   ```

   You can use `~` to refer to your home directory.

4. **Use directly:**

   ```bash
   avail show
   ```

   No authentication needed - files are read directly from the filesystem.

### Show Availability

Display your availability for the next 5 days:

```bash
avail show
```

Output example:

```
Your availability (next 5 days):

Tue 12 Mar
  • 14:00–16:00

Wed 13 Mar
  • 10:00–11:30

Fri 15 Mar
  • after 13:00

Time zone: UTC
```

You can also limit or extend the window with `--days` (`-d`):

```bash
avail show --days 10
```

#### All-day events

All-day events don't block time, because they're often birthdays or reminders.
To block a day, such as a holiday, add a timed event that covers your work hours.

#### Repeating events

Repeating events block time on every date they fall on, including any moved or
cancelled occurrences. For `.ics` calendars (`network` and `local`), these aren't
supported:

- Events that repeat hourly or more often, or several times a day
- Yearly rules based on week numbers or days of the year
- Changes made to "this and all later" occurrences, where the calendar app doesn't
  save them as a new series

If `avail` can't fully read a repeating event, it prints a warning, because some of
its repeats may show as free.

#### Unrecognised time zones

If an event in an `.ics` calendar uses a time zone `avail` doesn't recognise, it's read
in your configured timezone, and a warning names the zone.

#### JSON output

Pass `--json` to print machine-readable output instead of the human-friendly
listing:

```bash
avail show --json
```

```json
{
  "slots": [
    {
      "start": "2026-09-23T23:00:00Z",
      "end": "2026-09-24T07:00:00Z"
    },
    {
      "start": "2026-09-24T23:00:00Z",
      "end": "2026-09-25T07:00:00Z"
    }
  ],
  "timezone": "Australia/Melbourne",
  "window": {
    "start": "2026-09-24",
    "end": "2026-09-26"
  },
  "generated_at": "2026-09-24T01:57:21Z"
}
```

| Field | Description |
| --- | --- |
| `slots` | Free time blocks, each with RFC 3339 `start` and `end` timestamps in UTC |
| `timezone` | The IANA timezone from your config — the zone these slots are meant to be displayed in |
| `window` | The `start`/`end` dates (`YYYY-MM-DD`) of the range that was calculated, in your timezone |
| `generated_at` | RFC 3339 timestamp (UTC) of when the output was produced |

Timestamps are always UTC: the two slots above are 09:00–17:00 on the 24th and
25th in `Australia/Melbourne`. Convert them with the `timezone` field for
display — `avail show` without `--json` already does this for you.

This is the same payload `avail push` sends to the API, so `--json` is a way to
preview or pipe a push without publishing anything. It pairs well with `jq`:

```bash
avail show --json | jq '.slots | length'
```

Only derived availability appears in the JSON — no event titles, attendees, or
other calendar details.

### Copy to Clipboard

Copy formatted availability text to your clipboard:

```bash
avail copy
```

This copies text in the following format:

```
I'm free:
• Tue 12 Mar 14:00–16:00
• Wed 13 Mar 10:00–11:30
• Fri 15 Mar after 13:00
```

Perfect for pasting into emails, Slack, or other messaging apps.

`--days` (`-d`) works here too:

```bash
avail copy --days 10
```

#### JSON output

Pass `--json` to put the machine-readable payload on the clipboard instead of
the prose version:

```bash
avail copy --json
```

The clipboard then contains the same JSON structure documented under
[`avail show --json`](#json-output) — useful for pasting into an API client, a
scratch file, or a ticket.

### Push to API

Push your availability to avail.website to create a shareable link:

```bash
avail push
```

By default, this pushes availability for the next 5 days. You can customize the number of days:

```bash
avail push --days 7
```

**Setup:**

1. **Sign up and generate a token:**

   - Visit [https://avail.website/](https://avail.website/)
   - Sign up for an account
   - Generate an API token

2. **Store your API token:**
   Create a file at `~/.config/avail/credentials` with your token:

   ```bash
   echo "avail_your_token_here" > ~/.config/avail/credentials
   chmod 600 ~/.config/avail/credentials
   ```

   The token should start with `avail_`. The credentials file is stored with restricted permissions (read/write for owner only).

3. **Push your availability:**

   ```bash
   avail push
   ```

The command will:

- Calculate your availability using the same logic as `avail show`
- Transform it to the API format (inspect it beforehand with `avail show --json`)
- POST it to `https://api.avail.website/v1/availability`
- Display a success message

**Note:** Your calendar event details never leave your machine. Only the derived availability time slots are sent to the API.

### Invitations

When someone picks a time on your avail.website page, you approve the request and both of you get a calendar invite. Review and answer requests from the terminal (this uses the same API token as `avail push`):

```bash
avail invitations                     # requests waiting for you, and upcoming bookings with each person's answer
avail invitations approve ID          # approve a request, or a proposed new time
avail invitations decline ID
avail invitations cancel ID           # cancel an invited booking; both people are notified
avail invitations reschedule ID --start 2026-12-23T11:00 [--duration 30m]
```

`ID` can be any unique prefix of the ID shown in the list. Times are shown in your configured timezone, plus the other person's when known. `--start` is read in your configured timezone, and `--duration` defaults to the booking's current length.

### Help

View available commands and options:

```bash
avail --help
avail show --help
avail copy --help
avail push --help
avail invitations --help
```

Check which version you're running:

```bash
avail --version
```

---

## Current Status

**Implemented:**

- ✅ Core availability engine
- ✅ Configuration system
- ✅ `avail show` command
- ✅ `avail copy` command
- ✅ `avail push` command (sync availability to avail.website API)
- ✅ `avail auth` command (OAuth flow for Google, public URL for Apple)
- ✅ Google Calendar API integration
- ✅ Apple/iCloud Calendar integration (public calendar URLs - privacy-first)

**In Progress / Planned:**

- ⏳ `avail link` command (shareable links)
- ⏳ `avail propose` command (interactive TUI for time selection)

---

avail consists of an open-source client and availability computation engine, alongside a hosted service that provides persistence, sharing, rate limiting, and integrations.

The boundary between open and hosted components may evolve over time.

---
