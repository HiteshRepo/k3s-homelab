# Task: Study / Learning Queue Service

## Summary

A personal learning queue where you submit a topic, an LLM generates a primer doc, and you read and archive via a web UI accessible from any device.

## User Flow

1. **Submit** — iOS Shortcut (voice/type) or web UI form → choose tier (Free / Paid) → topic queued
2. **Generate** — background worker calls LiteLLM → writes Markdown doc with Mermaid diagrams (+ HTML demos on paid tier)
3. **Read** — browser at `study.hiteshpattanayak.com` → rendered Markdown, diagrams, interactive demos
4. **Archive** — "Archive" button on doc page when done learning; archived topics stay readable

## Doc Quality Standards

All generated docs must follow:

- **ASD-STE100** — controlled vocabulary, active voice, short sentences, one instruction per sentence
- **Mermaid diagrams** — required for any concept with structure, flow, or relationships
- **3Blue1Brown style** — intuition-first narrative: start with *why*, build to mechanics, use concrete analogies before abstractions
- **Interactive HTML demos** — paid tier only; self-contained `<script>` blocks embedded in the doc

## Two-Tier Pipeline

| Tier | Model | Cost | Output |
|------|-------|------|--------|
| Free | `qwen2.5:7b` (local CPU, ~4 tok/s) | $0 | Text + Mermaid diagrams |
| Paid | `claude-sonnet` via LiteLLM Anthropic key | ~$0.01–0.05/doc | Text + Mermaid + interactive HTML demos |

Regenerate button in the web UI upgrades any free doc to paid without re-submitting the topic.

## Service Endpoints

```
GET  /                        — topic list (queued / generating / ready / archived sections)
POST /api/topics              — submit topic { title, tier }
GET  /api/topics/:id          — topic metadata + generated doc content
POST /api/topics/:id/regenerate  — re-generate doc using paid model
POST /api/topics/:id/archive  — mark topic as done
```

## Data Model (SQLite)

```sql
CREATE TABLE topics (
    id          TEXT PRIMARY KEY,
    title       TEXT NOT NULL,
    tier        TEXT NOT NULL CHECK (tier IN ('free', 'paid')),
    status      TEXT NOT NULL CHECK (status IN ('queued', 'generating', 'ready', 'archived')),
    created_at  DATETIME NOT NULL,
    archived_at DATETIME
);

CREATE TABLE docs (
    id           TEXT PRIMARY KEY,
    topic_id     TEXT NOT NULL REFERENCES topics(id),
    content      TEXT NOT NULL,
    model_used   TEXT NOT NULL,
    generated_at DATETIME NOT NULL
);
```

## Prompt Templates

### Shared system prompt (both tiers)

```
You are a technical educator. Write a primer on the given topic.

Follow ASD-STE100 Simplified Technical English:
- Use active voice.
- Write short sentences (maximum 20 words).
- Use approved, controlled vocabulary.
- Write one instruction or idea per sentence.

Structure the explanation in 3Blue1Brown style:
- Start with intuition and "why this exists" before mechanics.
- Use concrete analogies before abstractions.
- Build understanding layer by layer.

Include at least one Mermaid diagram where the concept has structure, flow, or relationships.
Wrap diagrams in fenced code blocks: ```mermaid
```

### Paid tier addition

```
Also include one interactive HTML demo that illustrates the core concept.
The demo must be self-contained: a single <div> with inline <style> and <script>, no external dependencies.
Wrap it in a ```html fenced block.
```

## Tech Stack

- **Language:** Go
- **Storage:** SQLite (single file, no database server)
- **UI:** server-side HTML templates (Go `html/template`)
- **Markdown rendering:** Goldmark (Go library) with Mermaid fenced block detection
- **Mermaid:** load `mermaid.min.js` from CDN, initialise on page load
- **LiteLLM:** internal endpoint `http://litellm.litellm.svc.cluster.local:4000/v1`

## New Infrastructure

| Resource | Location |
|----------|----------|
| Go service | `services/study/` |
| Kubernetes manifests | `gitops/manifests/study/` |
| ArgoCD Application | `gitops/apps/study.yaml` (sync wave 4) |
| Traefik IngressRoute | `gitops/manifests/ingress-routes/study.yaml` (sync wave 5) |
| Cloudflare Tunnel route | extend `gitops/manifests/cloudflared/` config |

**Service URL (home network):** `https://study.lab.hiteshp.in`
**Service URL (external):** `https://study.hiteshpattanayak.com`

## Reused Infrastructure

- LiteLLM proxy — model routing already configured for both local and Anthropic
- Cloudflare Tunnel — add one route to existing tunnel config
- Traefik IngressRoute pattern — same as all other services (`traefik-system` namespace, `tls: {}`)
- iOS Shortcut pattern — same POST-to-API flow as brain-capture

## Implementation Phases

- [ ] Phase 1 — Go service scaffold: SQLite schema, topic CRUD, background generation worker
- [ ] Phase 2 — LiteLLM integration: free and paid prompt templates, async generation with status updates
- [ ] Phase 3 — Web UI: topic list page, doc view page (Markdown + Mermaid + HTML demos)
- [ ] Phase 4 — Regenerate and Archive actions
- [ ] Phase 5 — GitOps manifests and ArgoCD app
- [ ] Phase 6 — Cloudflare Tunnel route (`study.hiteshpattanayak.com`)
- [ ] Phase 7 — iOS Shortcut (submit topic with tier picker)

## Open Decisions

| Decision | Choice | Reason |
|----------|--------|--------|
| Standalone vs extend brain-capture | Standalone | Study workflow needs status tracking, a web reader, and regenerate logic — mixing with brain-capture adds complexity |
| Background worker | In-process goroutine | Avoids a separate queue service; SQLite status column is sufficient for single-user load |
| Notification on ready | Not in scope for now | Can add push notification via iOS Shortcut polling `/api/topics/:id` in a later phase |
