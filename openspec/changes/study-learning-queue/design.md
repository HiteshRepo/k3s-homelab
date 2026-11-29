## Context

The homelab already runs LiteLLM (routing to local `qwen2.5:7b` and cloud `claude-sonnet`), Cloudflare Tunnel for external access, and brain-capture as a pattern for a Go API + iOS Shortcut integration. This change adds a new standalone service that follows the same deployment pattern.

There is no existing reading-list or study-queue service. The closest thing is brain-capture, which captures short notes but has no concept of topic status, doc generation, or a web reader UI.

## Goals / Non-Goals

**Goals:**
- Single-user learning queue with status lifecycle (queued → generating → ready → archived)
- Two-tier LLM doc generation: free (local model) and paid (cloud model) selectable per topic
- Generated docs follow ASD-STE100, include Mermaid diagrams, and (paid) interactive HTML demos
- Web UI accessible from any device via browser — no app installs required
- iOS Shortcut can submit topics from anywhere via Cloudflare Tunnel

**Non-Goals:**
- Multi-user support
- Full-text search across docs
- Offline reading (no PWA/service worker)
- Push notifications on doc ready (can be added later via Shortcut polling)
- Manim or video generation

## Decisions

### Standalone service over extending brain-capture
brain-capture is a capture API — it ingests notes and runs a watcher CronJob. Study workflow needs topic status tracking, a web reader with Markdown rendering, and Regenerate/Archive actions. Adding this to brain-capture would mix unrelated concerns and complicate the existing watcher. A clean new service is easier to iterate on and deploy independently.

**Alternatives considered:** Extend brain-capture with a `study` category. Rejected: status machine (queued/generating/ready/archived) doesn't fit brain-capture's append-only model.

### In-process goroutine over external queue
Single-user load means at most one doc generation at a time. A goroutine that polls SQLite for `status = 'queued'` rows every few seconds is sufficient. No Redis, RabbitMQ, or separate worker pod needed.

**Alternatives considered:** Kubernetes CronJob (like brain-watcher). Rejected: CronJob has minimum 1-minute interval; in-process goroutine responds within seconds.

### SQLite over PostgreSQL
Single-pod, single-user, no concurrent writes from multiple services. SQLite is a single file — no database server, no secret, no PVC for a database. The Go service mounts one PVC for the SQLite file.

**Alternatives considered:** PostgreSQL. Rejected: overkill, adds operational overhead.

### Server-side HTML templates over React/Vue SPA
The UI is read-heavy and has a small surface area (list page + doc page). Go `html/template` is fast to build, produces zero JavaScript bundle, and has no build step. Mermaid and HTML demos are loaded client-side via CDN script tags where needed.

**Alternatives considered:** React SPA. Rejected: adds build tooling, a container image layer, and more complexity than the UI warrants.

### LiteLLM as the LLM gateway
LiteLLM is already deployed and routes to both `qwen2.5:7b` (Ollama) and `claude-sonnet` (Anthropic). The study service calls `http://litellm.litellm.svc.cluster.local:4000/v1` with the appropriate model name. No direct Ollama or Anthropic API calls; no new secrets.

**Alternatives considered:** Direct Ollama API for free tier, direct Anthropic API for paid. Rejected: LiteLLM abstracts both; model names are configurable without code changes.

### No API key on the study service REST API
This is a single-user homelab service. The web UI is unauthenticated (same as Homarr, Uptime Kuma). The iOS Shortcut submits over Cloudflare Tunnel (HTTPS). Adding an API key complicates the Shortcut with no meaningful security gain in this threat model.

**Alternatives considered:** Bearer token header. Deferred: can be added if the external URL is ever shared.

## Risks / Trade-offs

| Risk | Mitigation |
|------|------------|
| `qwen2.5:7b` produces low-quality interactive demos | Interactive HTML demos are paid-tier only; free tier never attempts them |
| LiteLLM pod OOMs during doc generation (known issue with large prompts) | Use `main-stable` tag (already in place); cap prompt + response tokens in the study service request |
| SQLite file corruption on pod crash mid-write | Use WAL mode (`PRAGMA journal_mode=WAL`); in-process worker wraps writes in a transaction |
| Cloudflare Tunnel config is managed as a Kubernetes Secret — adding a route requires re-creating the secret | Document the `make cloudflared-secret` pattern; add a `make study-cloudflared-route` target |
| Generated doc quality varies by topic complexity | Regenerate button lets the user upgrade any doc to paid tier at any time |

## Migration Plan

1. Build and push `services/study/` Docker image to a registry (or use `imagePullPolicy: IfNotPresent` with a local build on the node)
2. Apply `gitops/manifests/study/` via ArgoCD (wave 4 — no dependencies on other apps)
3. Apply `gitops/manifests/ingress-routes/study.yaml` (wave 5)
4. Extend Cloudflare Tunnel config and run `make cloudflared-secret` to update the secret
5. Add iOS Shortcut

Rollback: delete the ArgoCD Application; the PVC (SQLite file) persists and can be remounted if re-deployed.

## Open Questions

- Docker image registry: use Docker Hub (public) or build on the node and use `imagePullPolicy: IfNotPresent` like brain-capture? Default to node-local build to avoid Docker Hub pull throttling.
- Topic title sanitisation: strip HTML? Truncate at N chars? Keep it simple — store as-is, escape on render.
