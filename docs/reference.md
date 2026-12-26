# Reference

## Configuration

File: `~/.config/avail/config.toml`. Create it with `avail init`; no config is created automatically.

| Key | Default | Description |
| --- | --- | --- |
| `timezone` | detected system zone | IANA timezone |
| `meeting_duration` | `30m` | Default meeting length |
| `buffer_duration` | `15m` | Gap kept around events; `"0m"` disables it |
| `work_hours_start` | `09:00` | Start of work day |
| `work_hours_end` | `17:00` | End of work day |
| `week_start` | `1` | First working day, ISO weekday 1-7 (Mon=1) |
| `week_end` | `5` | Last working day, ISO weekday 1-7 |
| `num_days_ahead` | `5` | Working days to look ahead |
| `include_weekends` | `false` | Deprecated; use `week_start`/`week_end` |
| `[[calendars]]` | | One entry per calendar; several allowed |

`show`, `copy` and `push` look ahead by working days, not calendar days. On a Thursday with the defaults, `avail show` covers Thu, Fri, Mon, Tue, Wed. Set `week_end = 7` to include weekends, or raise `num_days_ahead` (or pass `--days`) to look further.

### Calendar entries

| Key | Used by | Description |
| --- | --- | --- |
| `provider` | all | `"google"`, `"network"` or `"local"` |
| `calendar_id` | google | `"primary"` (default) or an email address |
| `url` | network | `.ics` URL. `https://` recommended, `http://` allowed, `webcal://` converted to `https://` |
| `path` | local | Path to an `.ics` file; `~` is expanded |

Calendar links are readable by anyone who has the URL. If any calendar can't be read, commands stop with an error.

```toml
timezone = "America/New_York"
meeting_duration = "30m"
buffer_duration = "15m"
work_hours_start = "09:00"
work_hours_end = "17:00"
week_start = 1
week_end = 5
num_days_ahead = 5

[[calendars]]
provider = "google"
calendar_id = "primary"

[[calendars]]
provider = "network"
url = "https://calendar.example.com/public.ics"

[[calendars]]
provider = "local"
path = "~/Desktop/calendar.ics"
```

Getting an `.ics` link or file: Apple/iCloud: Calendar app > Calendars > info icon > Public Calendar > Share Link. Google: Settings > Integrate calendar (secret iCal address, or public URL). Export a file from Calendar.app via File > Export, or Google Calendar Settings > Export calendar.

## Output

`avail show` prints "Your availability (next 5 working days):" followed by free blocks per day. `avail copy` produces:

```
I'm free:
• Tue 12 Mar 09:00–10:45, 14:00–16:00
(times in Europe/London)
```

### JSON output

`avail show --json` (and `avail copy --json`, which puts it on the clipboard) prints:

```json
{
  "slots": [
    { "start": "2026-09-23T23:00:00Z", "end": "2026-09-24T07:00:00Z" },
    { "start": "2026-09-24T23:00:00Z", "end": "2026-09-25T07:00:00Z" }
  ],
  "timezone": "Australia/Melbourne",
  "window": { "start": "2026-09-24", "end": "2026-09-26" },
  "generated_at": "2026-09-24T01:57:21Z"
}
```

| Field | Description |
| --- | --- |
| `slots` | Free blocks with RFC 3339 `start` and `end` in UTC |
| `timezone` | IANA zone from your config, for display |
| `window` | `start`/`end` dates (`YYYY-MM-DD`) calculated, in your timezone |
| `generated_at` | RFC 3339 UTC timestamp |

The slots above are 09:00-17:00 on the 24th and 25th in `Australia/Melbourne`. This is the payload `avail push` sends, so `--json` previews a push without publishing. Only derived availability appears: no titles, attendees or other details.

```bash
avail show --json | jq '.slots | length'
```

## Which events block time

- Past times today aren't offered.
- Events marked "free", cancelled events and (Google) declined events don't block time.
- All-day events don't block time, because they're often birthdays or reminders. To block a day, add a timed event covering your work hours.

## Limitations

### Repeating events

Repeating events block time on every date they fall on, including moved or cancelled occurrences. For `.ics` calendars (`network` and `local`) these aren't supported:

- Events that repeat hourly or more often, or several times a day
- Yearly rules based on week numbers or days of the year
- Changes to "this and all later" occurrences, where the calendar app doesn't save them as a new series

If avail can't fully read a repeating event, it prints a warning, because some repeats may show as free.

### Unrecognised time zones

If an `.ics` event uses a time zone avail doesn't recognise, it's read in your configured timezone and a warning names the zone.

### Other

- Invitations you declined still block time in `.ics` calendars; only the Google Calendar API provider skips them.
- No prebuilt Windows binaries; build from source.
- Google Calendar API access needs your own OAuth client ([google.md](google.md)).
