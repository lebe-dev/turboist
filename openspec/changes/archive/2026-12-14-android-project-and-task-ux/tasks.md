# Tasks

## 1. Projects screen

- [x] 1.1 Update `ProjectFilter` membership and related comments to exclude Completed and Cancelled from All, Generic, and Software. Extend `ProjectsPresenterTest` to verify grouped results, the dedicated status filters, search, and counts using mixed project statuses and types.

## 2. Today bug shortcut

- [x] 2.1 Update `QuickAddPresenter` to preselect `Turboist - Android` for bug requests without an explicit destination. In `QuickAddBugProjectsTest`, verify selection when both Turboist projects exist, no selection when only `Turboist` exists, preservation of explicit destinations, and unchanged bug defaults.

## 3. Task description links

- [x] 3.1 Build distinct button labels from the links found by `Markdown.webLinks`. Verify with `MarkdownTest` that same-host URLs, URLs that differ only by query or fragment, and repeated Markdown captions are distinguishable while duplicate addresses, order, and original destinations are preserved.
- [x] 3.2 Update the link buttons in `TaskDetailScreen` so the distinguishing text remains visible and accessible with narrow layouts. Exercise both buttons in `TaskDetailScreenTest` with long shared prefixes and verify that each opens its original URL.

## 4. Integration verification

- [x] 4.1 Run `just test-android` and `just lint-android`, then run `just test` and `just lint` before committing the integrated change.
