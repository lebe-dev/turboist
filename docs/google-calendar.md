# Google Calendar

Turboist displays events from Google Calendar in read-only mode. Events are fetched from Google and cached in server memory; they are not stored in the database. The default cache lifetime is 10 minutes and can be changed with `CALENDAR_CACHE_TTL`.

In Settings, enter your Google OAuth client ID and secret, connect your Google account, and select the calendars to display. The redirect URI is `<BASE_URL>/api/v1/calendars/google/callback`. OAuth credentials and tokens are encrypted in the database using a key derived from `JWT_SECRET`; keep that secret stable.

Use sync in calendar settings to refresh the calendar list. If access is revoked or the refresh token expires, reconnect the account. Calendar events are fetched on demand after a sync.

See [backend architecture](architecture/backend.md#calendar) for the server implementation.
