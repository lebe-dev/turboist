# quick-add-link-preview Specification

## Purpose

Provides consistent pre-save link metadata preview, non-blocking loading feedback, touched-field preservation, and rule matching across quick-add surfaces on web and desktop.

## Requirements

### Requirement: Pre-save link preview in Quick Add surfaces
When link titles are enabled, both the quick-add dialog and the desktop quick-add panel SHALL fetch page metadata after a short input pause whenever the title contains a single bare public `https://` URL, and SHALL populate untouched title and description fields while preserving the source URL in the description.

#### Scenario: Pasting a bare link into the quick-add dialog
- **WHEN** link titles are enabled and the user pastes a single public `https://` URL into the title field of the quick-add dialog
- **THEN** after the debounce pause the client requests link preview metadata and replaces the title with the fetched page title while placing the fetched description and original URL into the description field

#### Scenario: Opening quick-add with a shared bare link
- **WHEN** link titles are enabled and the quick-add dialog opens prefilled with a single public `https://` URL as its default title (for example via PWA share)
- **THEN** the client schedules a link preview request immediately without requiring additional typing

#### Scenario: Multi-line or prose input is ignored
- **WHEN** the title contains surrounding prose, multiple lines, or a non-public or non-HTTPS URL
- **THEN** the client does not request a link preview

### Requirement: Link preview respects the link titles setting
Client quick-add surfaces SHALL NOT issue link preview requests when the workspace link-titles setting is disabled.

#### Scenario: Link titles disabled in settings
- **WHEN** link titles are disabled in workspace settings and the user pastes a public `https://` URL into the quick-add dialog or desktop quick-add panel
- **THEN** no preview request is sent and the input stays as typed

### Requirement: User edits and submissions are never blocked or overwritten
Link preview SHALL never overwrite fields the user has edited, SHALL preserve the source URL in the description when the user edited the description before submission, and SHALL never block submitting the draft while a preview is pending or failing.

#### Scenario: User edits description before preview arrives
- **WHEN** a preview request is in flight and the user types into the description field
- **THEN** the arriving preview fills only the untouched title and leaves the user's description text intact, and submitting the form preserves the source URL in the description if it is not already present

#### Scenario: Submitting before preview completes
- **WHEN** the user submits a bare link before the preview request finishes
- **THEN** the in-flight preview is cancelled, the task is created immediately with the typed link, and any late preview response is ignored

#### Scenario: Preview request fails or times out
- **WHEN** the preview endpoint returns an error, times out, or the client is offline
- **THEN** the client clears the loading state silently without showing an error banner and allows saving the link as typed

#### Scenario: Swapping fields or closing the dialog cancels preview
- **WHEN** the user swaps title and description fields, resets, or closes the quick-add dialog while a preview is pending or in flight
- **THEN** the pending or in-flight preview is cancelled and its response is discarded

### Requirement: Lightweight loading indicator during in-flight preview
Both the quick-add dialog and the desktop quick-add panel SHALL display a subtle, non-blocking loading indicator while a link preview network request is in flight, and SHALL hide it as soon as the request settles or is cancelled.

#### Scenario: Slow network preview request
- **WHEN** the debounce period elapses and a link preview HTTP request is in flight
- **THEN** a lightweight loading indicator is shown in the quick-add surface without blocking typing or submission

#### Scenario: Indicator does not flash during debounce
- **WHEN** the user pastes a link and the debounce timer has not elapsed yet
- **THEN** the loading indicator is not shown yet

#### Scenario: Indicator clears on settlement or cancellation
- **WHEN** the in-flight preview request completes, fails, or is cancelled
- **THEN** the loading indicator is hidden immediately

### Requirement: Suggestion matching uses enriched draft text
Auto-label and project suggestion matching in the quick-add dialog SHALL inspect the combined draft text including title, description, and source URL so domain-based rules continue to match after preview replaces the title.

#### Scenario: Domain rule matches after title replacement
- **WHEN** an auto-label or project suggestion rule matches a link's domain and link preview replaces the bare URL in the title with the page title
- **THEN** the matching auto-label or project suggestion remains offered because the source URL is still part of the suggestion input
