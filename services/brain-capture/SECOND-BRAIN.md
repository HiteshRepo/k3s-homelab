# Second Brain

A personal knowledge management system running on the K3s homelab. Voice and text notes captured from any device land in an Obsidian vault, auto-titled by an LLM, and backed up nightly.

## Architecture

```
iPhone/iPad  ──── Text ────▶  POST /capture        ──▶  vault/drafts/
             ──── Voice ───▶  POST /capture/voice   ──▶  vault/Attachments/
                                                              │
MacBook      ──── Obsidian ◀── Syncthing ◀─────────────────┘
                               (syncs vault/ to all devices)
                                                              │
Homelab      ─── brain-watcher CronJob (every 5 min) ────────┘
                   │
                   ├── Whisper ASR  →  transcript
                   └── LiteLLM     →  title  →  vault/drafts/TIMESTAMP-title.md
```

**Title derivation for text notes** is async: note is written instantly with a placeholder title (first sentence of the first line, cut at a word boundary to 60 characters), then the LLM renames it in the background. If LiteLLM is down, it retries after 10 s, 1 min and 5 min, logging each failure, and gives up without touching the note if it was edited, synced or moved in the meantime.

## Components

| Component | Namespace | Purpose |
|-----------|-----------|---------|
| `brain-capture` | `brain-capture` | Go HTTP API — accepts text and voice captures |
| `syncthing` | `syncthing` | Syncs vault between homelab and MacBook |
| `whisper` | `whisper` | Speech-to-text (CPU, `base` model) |
| `brain-watcher` CronJob | `brain-capture` | Polls Attachments/, transcribes, titles, moves to drafts/ |

## Physical Vault Layout (on homelab)

```
/mnt/external/second-brain/vault/
├── drafts/              # All captures land here — the inbox
├── Attachments/         # Raw audio files (pending transcription)
│   └── processed/       # Audio moved here after transcription
├── journal/             # Dated personal reflections
└── ...                  # Other folders emerge from usage (see Vault Structure above)
```

## Secrets (create once after fresh cluster)

```bash
make brain-capture-secret          # API key for POST /capture endpoints
make brain-capture-litellm-key     # Copies LiteLLM master key into brain-capture namespace
```

## URLs

| Service | URL | Notes |
|---------|-----|-------|
| Capture API (LAN) | `https://brain.lab.hiteshp.in` | Internal only |
| Capture API (internet) | `https://brain.hiteshpattanayak.com` | Via Cloudflare Tunnel — used by iOS Shortcuts |
| Syncthing UI | `https://syncthing.lab.hiteshp.in` | Internal only |

## iOS Shortcuts

Both shortcuts POST to `https://brain.hiteshpattanayak.com` with header:
```
Authorization: Bearer <key from make brain-capture-secret>
```

**Brain Capture** (text):
1. Ask for Input (text) → variable `Note`
2. Get Contents of URL — POST — JSON body `{"text": Note}`
3. Show Notification — "Captured"

**Voice Note**:
1. Record Audio (or File → Recorded Audio) → variable `Recording`
2. Get Contents of URL — POST — Form body `audio = Recording`
3. Show Notification — "Voice note saved"

## Obsidian Setup

- **Vault location**: MacBook — synced via Syncthing from homelab
- **Vault path on homelab**: `/mnt/external/second-brain/vault/`
- **Syncthing sync port**: `192.168.29.203:22000` (LoadBalancer)
- Turn off **Settings → Appearance → Show inline title** to avoid duplicate headings

## Dedicated folders (north-star goal log)

Captures can skip the `drafts/` inbox and land in a whitelisted folder. The whitelist is the `CAPTURE_FOLDERS` env var (comma-separated, default `north-star`) on both the deployment and the `brain-watcher` CronJob.

| Capture | How to target a folder | Lands in |
|---|---|---|
| Text | JSON body `{"text": "...", "folder": "north-star"}` | `vault/north-star/` with `tags: [capture, north-star]` |
| Voice | Form field `folder = north-star` next to `audio` | Saved as `<ts>-voice@north-star.m4a`; the watcher writes the transcript to `vault/north-star/` with `tags: [capture, voice, north-star]` |

An unknown folder returns `400` from the API; an unknown `@folder` in an audio filename falls back to `drafts/`.

Allowed folders (`CAPTURE_FOLDERS`, 30 Nov 2026): `north-star,family,journal`.

| Folder | For | Who reads it |
|---|---|---|
| `north-star/` | Progress on the North Star plans | The North Star page and `/north-star-sync` |
| `family/` | Family memories: eat-outs, outings, hobby sessions, with an Immich photo link | `/north-star-sync` counts them as Family habit reps |
| `journal/` | Private thoughts (the relationship, an incident) | **Homelab LLMs only.** Never the North Star page, the sync or Claude. Titles come from the local Ollama model through LiteLLM, so nothing leaves the network |

For family memories, tag the kind: `"tags": ["eat-out"]`, `["outing"]`, `["hobby-together"]` or `["hobby-mine"]`.

Text captures may also send `"tags": ["health"]` (up to 5; lowercase letters, digits and dashes). They are added after the folder tag: `tags: [capture, north-star, health]`. The North Star page's Quick log uses this for the pillar.

**iOS Shortcuts for family and journal**: duplicate **Goal Log** / **Goal Voice** as **Family Memory** (folder `family`; ask for the kind and add it as `tags`) and **Journal** / **Journal Voice** (folder `journal`).

**iOS Shortcuts for the goal log** — duplicate the two shortcuts above as **Goal Log** and **Goal Voice**, and add the `folder` key (`north-star`) to the JSON / form body. The north-star repo's `/north-star-sync` skill reads `vault/north-star/`, works out the day's progress with AI, and updates the North Star tracker.

## Note Format

Every captured note includes YAML frontmatter:

```markdown
---
date: 2026-11-29 12:04
tags: [capture]          # voice notes also have: [capture, voice]
---

# LLM-Derived Title

Original text verbatim.
```

## Kopia Backup

The vault (`/mnt/external/second-brain`) is included in the nightly Kopia backup (2 AM IST) to both Backblaze B2 and the pendrive. No extra configuration needed.

## Vault Structure (Recommended)

Folders double as LLM context windows — keep each one focused enough to fit in a single prompt. Let the structure emerge from real usage rather than designing it upfront.

```
vault/
├── drafts/              # inbox — all captures land here first
├── journal/             # dated personal reflections
├── startup-ideas/       # brainstorming, market research
├── people/              # one note per person — relationship context
├── learnings/           # lessons, things figured out
└── projects/            # ongoing things you're building
```

You can then upload a folder's contents to Open WebUI (`chat.lab.hiteshp.in`) and chat against it — no extra infrastructure needed.

### Auto-categorization (future improvement)

`brain-watcher` already calls LiteLLM for title derivation. A second LLM call could suggest which folder a note belongs in — either:

- **Auto-move**: watcher moves the file to the right folder automatically (fast, but miscategorizations are invisible)
- **Suggest only** (recommended): watcher adds a `folder: startup-ideas` field to the YAML frontmatter, file stays in drafts, you drag-drop during weekly review

Worth building after a few weeks of real usage, once you know what categories actually emerge.

## Gotchas

**brain-capture uses `imagePullPolicy: Always`** — ArgoCD won't restart the pod when a new image is pushed. After any code change, manually restart:
```bash
kubectl rollout restart deployment/brain-capture -n brain-capture
```

**Whisper downloads model on first start** — the `base` model (~140MB) is downloaded on pod startup. Transcription is unavailable for ~1-2 minutes after a pod restart. The CronJob will retry on its next 5-minute tick.

**LiteLLM master key must be in brain-capture namespace** — K8s secrets are namespace-scoped. Run `make brain-capture-litellm-key` after `make litellm-secret` on a fresh cluster.

**Async title rename may cause brief flicker in Obsidian** — when a text note is captured without an explicit title, the file appears briefly with the first-sentence title then gets renamed once the LLM responds. Normal behavior.
