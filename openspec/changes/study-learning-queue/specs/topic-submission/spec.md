## ADDED Requirements

### Requirement: Submit topic via REST API
The system SHALL accept a POST request to `/api/topics` with a JSON body containing `title` (non-empty string) and `tier` (`"free"` or `"paid"`). It SHALL create a new topic record with status `queued`, assign a UUID, and return HTTP 201 with the topic ID.

#### Scenario: Valid free-tier submission
- **WHEN** a client POSTs `{"title": "Kubernetes Operators", "tier": "free"}` to `/api/topics`
- **THEN** the system returns HTTP 201 with `{"id": "<uuid>", "status": "queued"}`

#### Scenario: Valid paid-tier submission
- **WHEN** a client POSTs `{"title": "Consistent Hashing", "tier": "paid"}` to `/api/topics`
- **THEN** the system returns HTTP 201 with `{"id": "<uuid>", "status": "queued"}`

#### Scenario: Missing title
- **WHEN** a client POSTs `{"tier": "free"}` with no `title` field
- **THEN** the system returns HTTP 400 with an error message

#### Scenario: Invalid tier value
- **WHEN** a client POSTs `{"title": "ARP", "tier": "ultra"}`
- **THEN** the system returns HTTP 400 with an error message

### Requirement: Submit topic via web form
The system SHALL provide an HTML form on the main page that accepts a topic title and tier selection. On submission it SHALL POST to `/api/topics` and redirect to the main page.

#### Scenario: Web form submission
- **WHEN** a user types a topic title, selects "Free", and clicks "Add"
- **THEN** the topic appears in the QUEUED section of the main page

### Requirement: Duplicate title handling
The system SHALL allow duplicate titles. Each submission creates a separate topic with its own UUID and status lifecycle.

#### Scenario: Same title submitted twice
- **WHEN** a user submits "TCP Handshake" twice
- **THEN** two separate topic entries appear, each with their own ID and independent status
