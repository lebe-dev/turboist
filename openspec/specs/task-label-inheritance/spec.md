# task-label-inheritance Specification

## Purpose

Lets agents create tasks through the REST API and MCP with the tags implied by their destination, instead of producing untagged tasks that the web and desktop clients would have tagged for the user.

## Requirements

### Requirement: Omitted labels inherit from the destination
When a create-task request omits the labels field, the created task SHALL inherit labels: a subtask inherits its parent task's labels, and any other task in a project inherits that project's labels. A task with neither parent nor project SHALL receive only labels produced by auto-label rules.

#### Scenario: Task created in a tagged project
- **WHEN** a client sends `POST /api/v1/projects/:id/tasks` with only a title to a project labelled "garden"
- **THEN** the created task carries the "garden" label

#### Scenario: Task created through MCP in a tagged project
- **WHEN** an MCP client invokes the project task creation tool without a labels argument
- **THEN** the created task carries the project's labels

#### Scenario: Subtask created without labels
- **WHEN** a client sends `POST /api/v1/tasks/:id/subtasks` with only a title and the parent carries labels
- **THEN** the subtask carries the parent's labels

#### Scenario: Parent without labels
- **WHEN** a subtask is created without labels and its parent carries no labels
- **THEN** the subtask carries only labels produced by auto-label rules

### Requirement: Explicit labels disable inheritance
When the request includes a labels array, including an empty array, the task SHALL use exactly that array as its base label set and no destination labels SHALL be added.

#### Scenario: Explicit empty labels
- **WHEN** a client creates a task in a tagged project with `"labels": []`
- **THEN** the task carries no labels except those produced by auto-label rules

#### Scenario: Explicit labels
- **WHEN** a client creates a task in a project labelled "garden" with `"labels": ["urgent"]`
- **THEN** the task carries exactly "urgent" before auto-label rules run

### Requirement: Inherited labels follow normal label rules
Inherited labels SHALL be treated as the task's base label set: auto-label rules are applied on top, `removedAutoLabels` still excludes refused automatic labels, and the creation response includes the resulting labels.

#### Scenario: Auto-label applies to an inherited task
- **WHEN** a task with inherited project labels is created with a title matching an auto-label rule
- **THEN** the response carries both the inherited labels and the matched automatic labels
