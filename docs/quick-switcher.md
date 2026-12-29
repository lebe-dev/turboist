# Quick switcher

One panel to jump to any task or project, or to write a new task down, without leaving the
current screen. Available in the web app (desktop and the iOS shell) and in the
Android client.

## Opening it

| Client | How |
|---|---|
| Web, desktop | `⌘P` on macOS, `Ctrl+P` elsewhere (it replaces the browser's print shortcut inside the app), or the ⌘ button in the top bar |
| Web on a phone / iOS shell | the ⌘ button in the top bar |
| Android | the search-list button in the top bar of every list screen |

`/` still opens the full search page, and the Android search screen stays as it was:
the switcher is for reaching one thing quickly, the search page is for browsing results.

## Page shortcuts

On the web, the iOS shell and the desktop app, the app shell switches pages directly
from anywhere, inputs included:

| Key | Page |
|---|---|
| `⌘/Ctrl+1` | Today |
| `⌘/Ctrl+2` | Tomorrow |
| `⌘/Ctrl+3` | Week |

The shortcuts ignore Alt and Shift, and override the browser's tab-switch binding while
the app is focused. The Android client does not use these shortcuts.

## What it shows

- **Nothing typed:** the tasks and projects you opened most recently on this device,
  newest first.
- **Something typed:** tasks and projects whose title, label or description contains what
  you typed, case-insensitively in every script (`отп` finds `Отпуск`). Results are ordered
  by where the words hit: title, then a label, then the description. Within one rank,
  recently opened matches come first (newest first), followed by projects before tasks, and
  open work before finished work.
- **"Add" rows** at the bottom, whenever something is typed:
  - **Add to Inbox** - the Inbox holds raw capture, so the task gets no date and no
    part of the day.
  - **Add for today to "P"** - one row for each of the two projects you opened most
    recently (open ones only). The task is due today and gets the current part of the
    day - the phase running now, the day's first before it starts, its last once it is
    over - so it lands in the right block of Today rather than in "anytime". The row
    shows that phase. With no recently opened project there is no "for today" row: the
    Inbox is never a "today" target.

  Auto-label rules apply exactly as they do for any other new task.

### Keyboard (web)

| Key | Action |
|---|---|
| `↑` / `↓` | move the highlight |
| `Enter` | open the highlighted row (or run the highlighted "add" row) |
| `Shift+Enter` | add to Inbox |
| `⌘/Ctrl+Shift+Enter` | add for today to the most recent project |
| `Esc` (or `⌘/Ctrl+P` again) | close |

On Android the keyboard's action key opens the first row, or adds to the Inbox when
nothing matched.

## "Recently opened"

A task or project counts as opened when its page is shown - from the switcher, a list, a
link or anywhere else. A task written down from the panel counts too: it is what you have
just made, so it leads the recents the next time the panel opens. The list is kept on the
device only (web: `localStorage`, `turboist:recentItems`; Android: its own DataStore
file) and is never synced: it is a navigation habit, not workspace data. Android forgets
it on sign-out together with the replica.

## Offline

- **Android** answers entirely from the on-device replica (full-text index plus the
  label tables), and creating a task goes through the outbox, so the switcher works the
  same with no connection.
- **Web / iOS:** projects are matched locally from memory. Tasks come from
  `GET /api/v1/search`; when the network is down, that request is answered from every
  task already in the offline cache, ranked by the same rules (see
  [offline.md](architecture/offline.md)). Recently opened rows are shown and filtered from their stored
  snapshot. "Add to Inbox" is queued in the offline outbox; "Add for today" creates a
  task in a project, which is not an offline-capable write on the web, so offline it
  answers "unavailable offline" like any other such action.

## Server side

`GET /api/v1/search` matches case-insensitively in every script (a `casefold` SQL function
registered with SQLite, because SQLite's own `LIKE` folds ASCII only), also matches label
names, and ranks title → label → description, open before finished. See
[architecture/backend.md](architecture/backend.md#search).
