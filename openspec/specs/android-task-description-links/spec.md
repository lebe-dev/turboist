# android-task-description-links Specification

## Purpose

Lets users identify the destination of each task description link on Android before opening it.

## Requirements

### Requirement: Link buttons identify distinct destinations

On Android task details, buttons for distinct web addresses in the description SHALL show enough destination information to tell them apart before tapping. The app SHALL retain useful Markdown link text and add destination information when needed to distinguish links.

#### Scenario: Bare links share a host
- **WHEN** a description includes `https://example.com/issues/12` and `https://example.com/issues/34`
- **THEN** each button shows the part of the address that distinguishes its destination
- **AND** each button opens its own original address

#### Scenario: Display labels collide
- **WHEN** two buttons would otherwise display the same label, including identical Markdown link text
- **THEN** each button shows its distinguishing destination information on the task screen, including at narrow phone widths

#### Scenario: The same address is repeated
- **WHEN** the same web address is present more than once in the description
- **THEN** only one button is shown for that address, in the order of its first occurrence
