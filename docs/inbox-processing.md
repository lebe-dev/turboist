# Inbox processing (language model)

A background job files open Inbox tasks into projects with the help of a language model. For every
task it picks a project, adds labels and, when the wording makes it explicit, sets a priority and a
due date. The model can also decline - the task then stays in the Inbox. Every decision is written to
a journal, and a filed task can be returned to the Inbox with one click.

The feature is **off by default**. It talks to any OpenAI-compatible chat completions API; OpenRouter
is the default provider.

## What leaves the server

For each task the provider receives:

- the task's title, description, creation time and current labels;
- the names, descriptions, types, contexts and labels of all **open** projects;
- the names of all labels and contexts;
- the server's current time, timezone and your interface language.

Private projects, labels and tasks (`isPrivate`) are included: that flag controls the Public View
screen mode, not what is shared with a provider you configured yourself. The API key never leaves the
server - it is not logged, not returned by any endpoint and not shown in the UI.

## Enabling

Set the variables in the server environment (or `.env`) and restart:

| Variable | Required | Default | Description |
|---|---|---|---|
| `INBOX_PROCESSING_ENABLED` | - | `false` | Turns the background job and the manual run on |
| `INBOX_PROCESSING_INTERVAL` | - | `3m` | How often the Inbox is checked, Go duration, minimum `30s` |
| `INBOX_PROCESSING_API_URL` | - | `https://openrouter.ai/api/v1` | Base of the OpenAI-compatible API; `/chat/completions` is appended |
| `INBOX_PROCESSING_API_KEY` | with `ENABLED=true` | - | Sent as `Authorization: Bearer …` |
| `INBOX_PROCESSING_MODEL` | with `ENABLED=true` | - | Model id at the provider, e.g. `openai/gpt-4.1-mini` |
| `INBOX_PROCESSING_BATCH_LIMIT` | - | `10` | Maximum tasks sent to the model per run (1..100) |
| `INBOX_PROCESSING_TIMEOUT` | - | `60s` | Timeout of a single model request |

`INBOX_PROCESSING_ENABLED=true` without a key or a model is a startup error rather than a silent
no-op.

OpenRouter example:

```sh
INBOX_PROCESSING_ENABLED=true
INBOX_PROCESSING_API_KEY=sk-or-v1-...
INBOX_PROCESSING_MODEL=openai/gpt-4.1-mini
```

Any other OpenAI-compatible endpoint works the same way - set `INBOX_PROCESSING_API_URL` to its base
(for example `https://api.openai.com/v1`, or a local server such as `http://localhost:11434/v1`).

With the feature disabled, **Settings → Inbox** still shows the status card, the prompt editor and
the journal.

## Pausing

**Settings → Inbox → Pause automatic processing** stops the scheduled runs without touching the
environment or restarting the server. The pause is stored with the app settings, so it survives a
restart. While paused the background job does not read the Inbox or call the provider; **Process
now** still works, which lets you review decisions one batch at a time. Turning the switch off
resumes the schedule from the next tick.

The Inbox page also offers a manual run when processing is enabled and the Inbox is not empty.

## Processing

A run processes eligible open Inbox tasks, oldest first, up to the configured batch limit. It may file a task, leave it in the Inbox, or record a failure. Runs do not overlap. Tasks awaiting link title resolution are processed after the title is ready.

## The prompt

**Settings → Inbox → Prompt** edits the instruction part of the system message. It is a Go
[text/template](https://pkg.go.dev/text/template); a typo in a field name is refused on save with the
exact error. **Preview** renders the text in the editor against your live projects and labels and the
oldest Inbox task (or a sample task when the Inbox is empty). **Reset to default** stores an empty
prompt, which means "use the built-in default" - improvements to the default reach you with new
releases for as long as you have not customised it.

Available data:

| Variable | Content |
|---|---|
| `.Now` | Current date and time in the server timezone (RFC 3339) |
| `.Timezone` | Server timezone name |
| `.Locale` | Your interface language (`en`, `ru`) |
| `.Contexts` | Contexts: `.ID`, `.Name` |
| `.Projects` | Open projects: `.ID`, `.Title`, `.Description`, `.Type` (`generic` / `software`), `.Context`, `.Labels` (names), `.TroikiCategory` (`important` / `medium` / `rest` or empty) |
| `.Labels` | Labels: `.ID`, `.Name` |
| `.Priorities` | `high`, `medium`, `low`, `no-priority` |
| `.Task` | The task: `.ID`, `.Title`, `.Description`, `.CreatedAt`, `.Labels` (names) |

Functions: `join` joins a list of strings - `{{join .Labels ", "}}`.

Example - list projects with their labels:

```text
{{range .Projects}}
- id={{.ID}} "{{.Title}}" ({{.Context}}){{if .Labels}}: {{join .Labels ", "}}{{end}}
{{end}}
```

Only ids that appear in the catalogue can be applied, so a prompt that omits the project list leaves
the model nothing it could file into.

## Journal and revert

**Settings → Inbox → Journal** lists the latest decisions: outcome (filed / kept / failed), the
project and the labels that were added, the model's reason, confidence and any error. Rows are kept
for 90 days; a deleted task keeps its rows with the title it had.

**Return to Inbox** on a filed task:

- moves it back to the Inbox and removes the marker;
- removes only the labels the model added, and restores priority and due date only if they still
  hold the values the model set - anything you changed afterwards stays;
- remembers the task, so it is not filed again until you edit it.

A task that has since become a subtask cannot be returned (`forbidden_placement`), and a decision can
be reverted only once.
