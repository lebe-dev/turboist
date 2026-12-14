# Design

## Context

The three Android entry points already work from local data. `ProjectsPresenter` uses `ProjectFilter.matches` for both grouped results and chip counts. `QuickAddHost` sends the Today bug action through `QuickAddPresenter.open`, which looks up a project in the offered workspace. `DescriptionBlock` renders buttons from `Markdown.webLinks`; bare URLs normally use the host as their label, and the current buttons ellipsize a single line.

## Goals / Non-Goals

**Goals:** Keep visibility, routing, and link presentation in the existing Android entry points and retain their offline behavior.

**Non-Goals:** Change persisted project statuses, bug preferences, Markdown syntax, or the backend.

## Decisions

1. **Filter the Projects screen at presentation time.** Exclude completed and cancelled projects in the All, Generic, and Software predicates so search and chip counts share the same rule. Leave the separate archived filter, current pinned-row rules, ordering, and activity radar intact. Filtering the replica query would also remove rows needed by the dedicated status filters.
2. **Resolve the Android project using the existing Quick Add workspace lookup.** Change the matching title to `Turboist - Android` and retain the case-insensitive, trimmed title match and explicit-destination precedence. Keep the draft unassigned when there is no match; falling back to `Turboist` would route Android reports to the general project. Keep bug label and priority handling independent of the destination lookup.
3. **Resolve label collisions after link extraction.** Keep source order, deduplication by destination, and the original address used when opening a link. Keep the usual labels where they are unique. For collisions, show destination context such as the host and path; include query, fragment, or the full address when needed to distinguish otherwise identical destinations. Make the distinguishing text visible at phone widths by allowing it to wrap rather than hiding it behind a single-line ellipsis. Always showing the full address would make ordinary buttons harder to scan; numbering identical buttons would still leave the destination unclear.

## Risks / Trade-offs

- Renamed or unavailable bug projects require manual selection. The draft stays editable and keeps its bug defaults.
- Long or very similar addresses can make collided buttons taller. Limit expanded labels to collisions and verify that the distinguishing text and accessible button names remain available at narrow widths.

## Migration Plan

Ship with a normal Android app update. No data or API migration is needed.
