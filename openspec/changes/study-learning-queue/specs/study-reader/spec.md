## ADDED Requirements

### Requirement: Topic list page
The system SHALL serve a topic list at `GET /`. Topics SHALL be grouped into four sections: READY, GENERATING, QUEUED, and ARCHIVED (collapsed by default). Each row SHALL show the topic title, tier badge, and relative creation time.

#### Scenario: Topics grouped by status
- **WHEN** the user opens the main page
- **THEN** topics appear in sections: READY, GENERATING, QUEUED, and ARCHIVED (collapsed)

#### Scenario: Empty state
- **WHEN** no topics exist
- **THEN** the page shows an "Add your first topic" prompt and the submission form

### Requirement: Topic doc page
The system SHALL serve a doc view at `GET /topics/:id`. It SHALL render the generated Markdown as HTML using Goldmark. Mermaid fenced blocks SHALL be rendered as diagrams via `mermaid.min.js` loaded from CDN. HTML fenced blocks SHALL be rendered as inline iframes with `srcdoc`.

#### Scenario: Mermaid diagram renders
- **WHEN** a user opens a doc that contains a Mermaid fenced block
- **THEN** the diagram renders as an SVG in the page

#### Scenario: Interactive HTML demo renders
- **WHEN** a user opens a paid-tier doc that contains an HTML fenced block
- **THEN** the demo renders as a sandboxed inline iframe

#### Scenario: Topic not ready
- **WHEN** a user opens `/topics/:id` for a topic with `status = 'queued'` or `'generating'`
- **THEN** the page shows the topic title, current status, and a "Generating your doc…" message with an auto-refresh hint

### Requirement: Regenerate action
The system SHALL show a "Regenerate with Claude" button on every doc page. Clicking it SHALL POST to `/api/topics/:id/regenerate` and redirect back to the doc page.

#### Scenario: Regenerate button visible on ready doc
- **WHEN** a user views any doc with `status = 'ready'`
- **THEN** the page shows a "Regenerate with Claude" button

### Requirement: Responsive layout
The system SHALL render correctly on mobile-width viewports (≥ 375px) and desktop viewports. All text, diagrams, and interactive demos SHALL be readable without horizontal scrolling.

#### Scenario: Mobile viewport
- **WHEN** the page is viewed at 375px width
- **THEN** no horizontal scroll occurs and all content is readable
