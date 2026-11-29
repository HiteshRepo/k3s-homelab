## 1. Go Service Scaffold

- [x] 1.1 Create `services/study/` directory with `go.mod` and `main.go`
- [x] 1.2 Add dependencies: `modernc.org/sqlite` (pure-Go, no CGo), `yuin/goldmark`, HTTP router (`net/http` stdlib)
- [x] 1.3 Implement SQLite schema migration on startup (`topics` and `docs` tables, WAL mode)
- [x] 1.4 Implement topic CRUD: create, get by ID, list by status, update status
- [x] 1.5 Implement `POST /api/topics` handler with input validation (title non-empty, tier in `free|paid`)
- [x] 1.6 Implement `GET /api/topics/:id` handler

## 2. Background Generation Worker

- [x] 2.1 Implement poll loop goroutine: query `status = 'queued'` every 10 seconds
- [x] 2.2 Implement LiteLLM client: POST to `http://litellm.litellm.svc.cluster.local:4000/v1/chat/completions`
- [x] 2.3 Implement free-tier system prompt (ASD-STE100 + 3Blue1Brown + Mermaid requirement)
- [x] 2.4 Implement paid-tier system prompt (free-tier + self-contained HTML demo instruction)
- [x] 2.5 Route model by tier: `qwen2.5:7b` for free, `claude-sonnet-4-5` for paid
- [x] 2.6 Write generated content to `docs` table; update topic `status` to `ready`
- [x] 2.7 Handle LiteLLM errors: log error, reset `status` to `queued`
- [x] 2.8 Implement `POST /api/topics/:id/regenerate` handler (always uses paid model)

## 3. Web UI

- [x] 3.1 Implement `GET /` handler: query topics grouped by status, render with `html/template`
- [x] 3.2 Build main page template: topic list with READY / GENERATING / QUEUED sections and collapsed ARCHIVED section
- [x] 3.3 Add topic submission form to main page (title input + tier radio + submit button)
- [x] 3.4 Implement `GET /topics/:id` handler: fetch topic + latest doc, render doc page template
- [x] 3.5 Build doc page template: Markdown-rendered content, Mermaid CDN script, HTML demo iframe blocks
- [x] 3.6 Render Mermaid fenced blocks as `<pre class="mermaid">` tags; initialise `mermaid.min.js` on page load
- [x] 3.7 Render HTML fenced blocks as `<iframe srcdoc="...">` with `sandbox="allow-scripts"` attribute
- [x] 3.8 Add "Regenerate with Claude" button (POST to `/api/topics/:id/regenerate`)
- [ ] 3.9 Verify responsive layout at 375px viewport width — **manual: test in browser after deploy**

## 4. Archive Capability

- [x] 4.1 Implement `POST /api/topics/:id/archive` handler: validate `status = 'ready'`, set `archived_at`
- [x] 4.2 Return HTTP 409 if topic is not in `ready` state
- [x] 4.3 Add "Archive" button to doc page template (POST form, redirects to main page)
- [x] 4.4 Implement collapsed ARCHIVED section on main page (HTML `<details><summary>` element)

## 5. GitOps Manifests

- [x] 5.1 Write `gitops/manifests/study/namespace.yaml`
- [x] 5.2 Write `gitops/manifests/study/deployment.yaml` (1 replica, PVC mount for SQLite at `/data/study.db`, `imagePullPolicy: IfNotPresent`)
- [x] 5.3 Write `gitops/manifests/study/service.yaml` (ClusterIP, port 8080) — included as second doc in `deployment.yaml`
- [x] 5.4 Write `gitops/manifests/study/pvc.yaml` (1Gi, `local-path` storage class)
- [x] 5.5 Write `gitops/apps/study.yaml` (ArgoCD Application, sync wave 4, prune + selfHeal)
- [x] 5.6 Write `gitops/manifests/ingress-routes/study-route.yaml` (Traefik IngressRoute in `traefik-system` namespace, `study.lab.hiteshp.in`, `tls: {}`)

## 6. External Access

- [x] 6.1 Add `study.hiteshpattanayak.com` route — documented in `CLAUDE.md`; add in Cloudflare Zero Trust dashboard (tunnel routing is dashboard-only, not in YAML)
- [x] 6.2 Add `make study-litellm-key` Makefile target (copies LiteLLM master key into `study` namespace)
- [x] 6.3 Add `study.lab.hiteshp.in` and `study.hiteshpattanayak.com` to service URLs table in `CLAUDE.md`

## 7. iOS Shortcut

- [ ] 7.1 Create iOS Shortcut: "Study Topic" — text input prompt → tier picker menu (Free / Paid) → POST to `https://study.hiteshpattanayak.com/api/topics` → show confirmation alert — **manual: create on iPhone**
- [ ] 7.2 Test Shortcut end-to-end: topic appears in QUEUED section on web UI — **manual: test after deploy**

## 8. Build and Deploy

- [x] 8.1 Write `services/study/Dockerfile` (multi-stage: Go builder with `go mod tidy` + Alpine runtime, `CGO_ENABLED=0`)
- [x] 8.2 Build image on homelab node and verify it runs locally — built via GitHub Actions (`.github/workflows/study.yml`), pushed to `ghcr.io/hiteshrepo/study:latest`
- [x] 8.3 Push GitOps manifests to `main` branch; verify ArgoCD syncs and service is healthy — ArgoCD: Synced/Healthy; pod 1/1 Running; `/health` returns `ok`
- [x] 8.4 Verify `study.lab.hiteshp.in` resolves and the web UI loads — verified via Traefik IP + Host header; web UI HTML confirmed
- [ ] 8.5 Verify `study.hiteshpattanayak.com` resolves and the web UI loads — **manual: add public hostname in Cloudflare dashboard first**
- [ ] 8.6 Submit a free-tier topic via iOS Shortcut; verify doc generates and renders correctly — **manual**
- [ ] 8.7 Submit a paid-tier topic; verify interactive HTML demo renders in the doc page — **manual**
