# Turboist

Turboist is a task management app for the rest of us.

![Turboist Screenshot](screenshot.png)

## Features

- Contexts, projects, sections, labels (with auto-label rules)
- Label usage stats - frequency per rolling week / month / quarter, trend against the previous window, and unused-label cleanup hints
- Mask-based project suggestions on task creation (up to 3, A-Z)
- Inbox with overflow handling
- Quick switcher (`⌘/Ctrl+P` or a top-bar button) - jump to a recent or matching task/project, or add a task to the Inbox or for today (in the current part of the day) into one of the two last opened projects; works offline on Android - [docs/quick-switcher.md](docs/quick-switcher.md)
- Page shortcuts - `⌘/Ctrl+1` Today, `⌘/Ctrl+2` Tomorrow, `⌘/Ctrl+3` Week on the web, iOS shell and desktop
- Optional Inbox processing - an OpenAI-compatible model (OpenRouter by default) files Inbox tasks into projects and labels them, with an editable prompt, a decision journal and one-click revert
- Link titles - paste an `https://` link as a task title and the server names the task after the page (`Статья "…"`, per-domain templates such as `Посмотреть "…"` for YouTube), also from the Android / PWA share sheet - [docs/link-titles.md](docs/link-titles.md)
- Day phases (morning / day / evening / anytime)
- Weekly / backlog planning with per-bucket caps
- Pinned tasks and pinned projects (separate caps, configurable in Settings → Menu)
- Recurring tasks (RRULE, advanced on completion)
- Task relations - `related` cross-references plus `blocks` dependencies that prevent completing a blocked task - [docs/task-relations.md](docs/task-relations.md)
- Today focus lock - lock the day to the projects already planned for it until midnight; work for other days stays open - [docs/today-lock.md](docs/today-lock.md)
- Single-user JWT auth with refresh-token rotation
- Optional TOTP 2FA (RFC 6238) with single-use recovery codes
- Passkey (WebAuthn) sign-in - Face ID / Touch ID / Windows Hello / security keys, alongside the password - [docs/passkey.md](docs/passkey.md)
- [Troiki System](docs/troiki-system.md)
- Localized UI (English / Russian) - [docs/architecture/locales.md](docs/architecture/locales.md)
- Public View - [docs/public-mode.md](docs/public-mode.md)
- Google Calendar integration (read-only) - [docs/google-calendar.md](docs/google-calendar.md)
- [iOS app](docs/web/ios.md) and [Android client](docs/android/README.md)
- Offline support - read cached screens plus queued task complete/uncomplete/inbox-add - [docs/architecture/offline.md](docs/architecture/offline.md)
- [Public API](API.md)
- MCP server - expose the API as tools to MCP clients over Streamable HTTP, opt-in - [docs/mcp.md](docs/mcp.md)

## Quick start

```sh
cp .env.example .env           # fill JWT_SECRET, API_TOKEN_SALT, BASE_URL
cp config.example.yml config.yml
docker compose up -d
```

See [docs/configuration.md](docs/configuration.md) for all environment variables and config options.

## Docs

See the [documentation index](docs/README.md) for all guides.

- [Installation](docs/install.md) - nginx config
- [Upgrading](docs/upgrade.md) - how to update to a new version
- [Configuration](docs/configuration.md) - env vars, log levels, config.yml
- [Architecture](docs/architecture/README.md) - backend, frontend, Android, offline
- [Backend architecture](docs/architecture/backend.md) - endpoints, auth, storage, dev commands
- [API reference](API.md)
- [MCP](docs/mcp.md) - connect MCP clients, tokens and tool scopes
- [Passkeys](docs/passkey.md) - WebAuthn sign-in, and the native app setup it needs
- [Task relations](docs/task-relations.md) - `related` / `blocks`, and how blocking works
- [Today focus lock](docs/today-lock.md) - what the lock refuses, and how it is turned on
- [Quick switcher](docs/quick-switcher.md) - ⌘/Ctrl+P: jump to a task or project, or add a task
- [Labels](docs/labels.md) - label descriptions and how labels appear in a task's JSON copy
- [Link titles](docs/link-titles.md) - naming tasks created from a bare link, templates, renderer fallback, security
- [Troiki System](docs/troiki-system.md)
- [Localization](docs/architecture/locales.md)
- [Public mode](docs/public-mode.md)
- [Google Calendar](docs/google-calendar.md)
- [iOS app](docs/web/ios.md) and [Android app](docs/android/README.md)
- [Offline support](docs/architecture/offline.md)

## RoadMap

- Feature: Constraints

## License

[MIT](LICENSE.md)
