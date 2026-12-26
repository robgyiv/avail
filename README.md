# avail

[![CI](https://github.com/robgyiv/avail/actions/workflows/ci.yml/badge.svg)](https://github.com/robgyiv/avail/actions/workflows/ci.yml)

Turn your calendar into free/busy text you can paste into an email or chat. It runs locally and reads your calendar; it never writes to it.

```console
$ avail copy
I'm free:
• Tue 12 Mar 09:00–10:45, 14:00–16:00
• Wed 13 Mar 10:00–11:30
• Fri 15 Mar 13:00–17:00
(times in Europe/London)
```

> Early software: config options and commands may change before 1.0.

## Install

Prebuilt binaries cover macOS and Linux (amd64, arm64). There are no Windows binaries; build from source instead.

```bash
# Latest commit on main (includes `avail init`). Needs the Go version in go.mod.
go install github.com/robgyiv/avail/cmd/avail@main
```

Or download a [release](https://github.com/robgyiv/avail/releases):

```bash
VERSION=v0.2.0-alpha   # update to the newest release tag
OS=darwin              # or linux
ARCH=arm64             # or amd64

curl -fsSLO "https://github.com/robgyiv/avail/releases/download/${VERSION}/avail_${VERSION}_${OS}_${ARCH}.tar.gz"
tar -xzf "avail_${VERSION}_${OS}_${ARCH}.tar.gz"
sudo mv avail /usr/local/bin/avail
avail --version
```

Releases through `v0.2.0-alpha` predate `avail init` and `@latest` resolves to them, so use `@main` or build from source until a newer release ships. Each release includes `checksums.txt` (`shasum -a 256 -c checksums.txt --ignore-missing`). On macOS the archives aren't notarized; if Gatekeeper blocks the binary, run `xattr -d com.apple.quarantine /usr/local/bin/avail`.

To build from source: `git clone https://github.com/robgyiv/avail && cd avail && go build -o bin/avail ./cmd/avail`.

## Quickstart

1. Get a calendar link (an `.ics` URL). In Google Calendar, open Settings, pick your calendar, then Integrate calendar and copy the **Secret address in iCal format**. No OAuth needed. Anyone with that address can read your calendar, and avail stores it in your config file, so keep both private.
2. Set up avail:

   ```bash
   avail init --url "https://calendar.google.com/calendar/ical/.../basic.ics"
   ```

   Run `avail init` with no flags for interactive setup.
3. Check what it found, then copy it:

   ```bash
   avail show
   avail copy
   ```

## Privacy

- Event titles, attendees, locations and descriptions are never sent anywhere by avail.
- Calendars are read locally, read-only.
- Nothing leaves your machine unless you run `avail push`, which sends only:
  - the start and end time of each free block
  - your configured timezone
  - the date range the blocks cover
  - a timestamp of when the data was generated

  Your avail.website API token goes with the request to authenticate it. Preview the payload with `avail show --json`.

avail.website may separately offer a Google Calendar link for people who don't want to run a CLI. That is optional; the local workflow needs no calendar access on any server.

## What avail is and is not

It is a local-first availability generator that produces text you can share. It is not a scheduler, a booking system or a calendar writer. It helps with a conversation; it doesn't automate it. The CLI and engine are open source, and the hosted service (avail.website) handles persistence and sharing. That boundary may change.

## Commands

| Command | What it does |
| --- | --- |
| `avail init` | Create the config, after checking the calendar can be read. Interactive, or use flags: `--url`, `--file`, `--google [--calendar-id ID]`, `--timezone`, `--work-start`, `--work-end`, `--force`. Refuses to overwrite an existing config without `--force`. |
| `avail show` | Print availability for the next working days. `--days N` / `-d N` changes the window; `--json` prints machine-readable output. |
| `avail copy` | Copy shareable text to the clipboard. Supports `--days` and `--json`. |
| `avail auth` | Sign in to Google Calendar. See [docs/google.md](docs/google.md). |
| `avail push` | Publish availability to avail.website. Needs an API token (below). |
| `avail invitations` | List, `approve`, `decline`, `cancel` or `reschedule ID --start TIME [--duration 30m]` booking requests from your avail.website page. `ID` can be any unique prefix. |

Without a config, the calendar commands tell you to run `avail init`; no config is created automatically. If any calendar can't be read, commands stop with an error rather than showing you as free.

To use `push` and `invitations`, create a token at [avail.website](https://avail.website/) and save it:

```bash
echo "avail_your_token_here" > ~/.config/avail/credentials
chmod 600 ~/.config/avail/credentials
```

## Configuration

The config lives at `~/.config/avail/config.toml`. Common settings:

| Key | Default | Meaning |
| --- | --- | --- |
| `timezone` | your system zone | IANA zone for output |
| `work_hours_start` / `work_hours_end` | `09:00` / `17:00` | Daily window |
| `meeting_duration` | `30m` | Shortest free block offered |
| `buffer_duration` | `15m` | Gap kept around events; `0m` disables |
| `week_start` / `week_end` | `1` / `5` | ISO weekdays (Mon=1 .. Sun=7) |
| `num_days_ahead` | `5` | Working days to look ahead |

See [docs/reference.md](docs/reference.md) for every option, JSON output, and examples.

## Calendar sources

- **Calendar link (`provider = "network"`, `url`)**: any `.ics` URL, including Google's secret iCal address and iCloud public calendars. `webcal://` is converted to `https://`. No sign-in.
- **Local file (`provider = "local"`, `path`)**: an exported `.ics` file; `~` is expanded. No sign-in.
- **Google Calendar API (`provider = "google"`)**: needs your own OAuth client, because avail ships no shared credentials. Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, then run `avail auth`. Full steps in [docs/google.md](docs/google.md).

You can combine several calendars.

## How events are treated

- Times already past today aren't offered.
- Events marked free, cancelled events and (Google) declined events don't block time.
- All-day events don't block time. To block a day, add a timed event covering your work hours.

## Limitations

- No Windows binaries.
- Some repeating events in `.ics` calendars aren't fully supported, and unrecognised time zones fall back to yours. avail warns in both cases; details in [docs/reference.md](docs/reference.md#limitations).
- Google Calendar needs your own OAuth client.

## Contributing

`go test ./...` and `gofmt -w .` before sending a PR. See [AGENTS.md](AGENTS.md) for layout and conventions. Licensed under the terms in [LICENSE](LICENSE).
