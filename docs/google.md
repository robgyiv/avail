# Google Calendar setup

The easiest Google route needs no OAuth: copy your calendar's **Secret address in iCal format** (Settings > your calendar > Integrate calendar) and use it as a URL: `avail init --url "..."`. Anyone holding that address can read the calendar, and avail stores it in `~/.config/avail/config.toml`.

Use the Google Calendar API instead if you want avail to read calendars through your own sign-in. avail ships no shared OAuth credentials, so your calendar data never passes through third-party servers. You create your own OAuth client:

1. Run `avail init --google` (add `--calendar-id work@example.com` for a calendar other than `primary`). You can also edit the config by hand:

   ```toml
   [[calendars]]
   provider = "google"
   calendar_id = "primary"   # or an email address of a calendar you own
   ```

2. In the [Google Cloud Console](https://console.cloud.google.com/apis/credentials), create or select a project and enable the Google Calendar API.
3. Create an OAuth 2.0 Client ID of type **Desktop app**. Note the client ID and secret.
4. Export them:

   ```bash
   export GOOGLE_CLIENT_ID="your-client-id"
   export GOOGLE_CLIENT_SECRET="your-client-secret"
   ```

5. Run `avail auth`. A browser opens once; the token covers all your Google calendars. The token and client credentials are saved in the system keyring.

If your OAuth consent screen is left in "Testing", sign-in expires after 7 days and you need to run `avail auth` again. Publish the app to avoid this.

Your OAuth credentials are used only by the local CLI. Declined Google events don't block time.
