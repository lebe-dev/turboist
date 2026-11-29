# Localization

The supported interface languages are English and Russian. The user's locale is stored in settings; the web client falls back to the browser language and then English. The backend validates locale values in `internal/httpapi/handlers/settings.go`.

`frontend/locales/en.json` and `frontend/locales/ru.json` contain the source strings. The web client registers them through `frontend/src/lib/i18n.ts` and uses `svelte-intl-precompile`. Android build logic generates string resources from the same locale files.

When adding a string, add its translations to both JSON files and use the existing localization helpers in each client. Adding a language also requires updating the backend whitelist, web supported locales, and Android locale generation configuration.
