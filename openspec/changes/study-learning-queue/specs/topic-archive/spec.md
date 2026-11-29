## ADDED Requirements

### Requirement: Archive a topic
The system SHALL accept a POST to `/api/topics/:id/archive`. It SHALL set `status = 'archived'` and `archived_at` to the current timestamp. It SHALL return HTTP 200. Archived topics remain readable via `GET /topics/:id`.

#### Scenario: Archive a ready topic
- **WHEN** a user clicks "Archive" on a ready topic's doc page
- **THEN** the topic moves to the ARCHIVED section on the main page and is no longer in READY

#### Scenario: Archived topic still readable
- **WHEN** a user navigates to `/topics/:id` for an archived topic
- **THEN** the full doc renders with an "Archived" badge and without the Archive button

### Requirement: Archive section on main page
The system SHALL show a collapsed "ARCHIVED" section at the bottom of the main page listing all archived topics. The section SHALL be expandable with a single click.

#### Scenario: Archive section collapsed by default
- **WHEN** the main page loads and archived topics exist
- **THEN** the ARCHIVED section is collapsed and shows only a count (e.g., "ARCHIVED (3)")

#### Scenario: Archive section expands
- **WHEN** the user clicks the ARCHIVED section header
- **THEN** the section expands to show all archived topic rows

### Requirement: Archive action unavailable for non-ready topics
The system SHALL return HTTP 409 when archiving a topic with `status != 'ready'`.

#### Scenario: Archive a queued topic via API
- **WHEN** a client POSTs to `/api/topics/:id/archive` for a topic with `status = 'queued'`
- **THEN** the system returns HTTP 409 with an error message
