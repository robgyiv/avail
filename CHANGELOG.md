# Changelog

## Unreleased

- Added `avail init` for setup, interactive or via `--url`, `--file`, `--google [--calendar-id]`, `--timezone`, `--work-start`, `--work-end` and `--force`. It checks that the calendar can be read, and won't overwrite an existing config without `--force`. Other commands no longer create a config; they tell you to run `init`.
- Defaults now use your detected system time zone; `buffer_duration` (default 15m) is documented.
- Commands stop with an error if any calendar can't be read, instead of showing you as free.
- Past times today aren't offered. Events marked free, cancelled, or (Google) declined don't block time.
- Copy output reads `I'm free:` with one line per day (`• Tue 12 Mar 09:00–10:45, 14:00–16:00`) and a `(times in ...)` footer.
- Google credentials and token are stored in the system keyring.
- Docs restructured: shorter README, plus `docs/google.md` and `docs/reference.md`.
- CI runs `go vet` and cross-compiles for darwin, linux and windows; tags containing `-` are released as prereleases.
