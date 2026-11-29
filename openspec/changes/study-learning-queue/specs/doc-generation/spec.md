## ADDED Requirements

### Requirement: Background generation worker
The system SHALL run an in-process goroutine that polls for topics with `status = 'queued'` every 10 seconds. For each queued topic it SHALL set `status = 'generating'`, call LiteLLM, write the response to the `docs` table, and set `status = 'ready'`. On LiteLLM error it SHALL set `status = 'queued'` and log the error.

#### Scenario: Successful free-tier generation
- **WHEN** a topic with `tier = 'free'` has `status = 'queued'`
- **THEN** the worker calls LiteLLM with model `qwen2.5:7b`, writes the Markdown response, and sets `status = 'ready'`

#### Scenario: Successful paid-tier generation
- **WHEN** a topic with `tier = 'paid'` has `status = 'queued'`
- **THEN** the worker calls LiteLLM with model `claude-sonnet-4-5`, writes the Markdown response with interactive HTML demo, and sets `status = 'ready'`

#### Scenario: LiteLLM error
- **WHEN** LiteLLM returns a non-200 response or times out
- **THEN** the worker logs the error, sets `status = 'queued'`, and retries on the next poll cycle

### Requirement: Free-tier prompt
The system SHALL use a system prompt for free-tier generation that enforces ASD-STE100 writing rules, 3Blue1Brown narrative style (intuition before mechanics), and requires at least one Mermaid diagram where the concept has structure or relationships.

#### Scenario: Free-tier doc contains Mermaid diagram for structural concept
- **WHEN** a free-tier doc is generated for a topic with clear structure (e.g., "TCP Handshake")
- **THEN** the generated Markdown contains at least one ```` ```mermaid ```` fenced block

#### Scenario: Free-tier doc uses active voice and short sentences
- **WHEN** any free-tier doc is generated
- **THEN** sentences in the doc are imperative or active voice, each under 25 words

### Requirement: Paid-tier prompt
The system SHALL extend the free-tier prompt with an instruction to include one self-contained interactive HTML demo. The demo SHALL be a single `<div>` with inline `<style>` and `<script>`, wrapped in a ```` ```html ```` fenced block, with no external dependencies.

#### Scenario: Paid-tier doc contains interactive HTML demo
- **WHEN** a paid-tier doc is generated
- **THEN** the generated Markdown contains a ```` ```html ```` fenced block with a self-contained interactive demo

### Requirement: Regenerate with paid tier
The system SHALL accept a POST to `/api/topics/:id/regenerate`. It SHALL create a new doc record for the topic using the paid model, replace the displayed doc with the new one, and keep the topic `status = 'ready'`.

#### Scenario: Regenerate upgrades a free doc to paid
- **WHEN** a topic with `tier = 'free'` and `status = 'ready'` receives a POST to `/api/topics/:id/regenerate`
- **THEN** a new doc is generated using `claude-sonnet-4-5` and displayed; the topic status stays `ready`
