# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What This Repo Is

A GitOps homelab running K3s (lightweight Kubernetes) on a single Ubuntu laptop. ArgoCD manages all deployments by watching this repository. There are no build steps — everything is declarative YAML.

## First-Time Setup

Run `./first-time-setup.sh` — it handles everything end-to-end: prompts for your GitHub username, replaces `YOUR_USERNAME` placeholders, installs K3s and ArgoCD, bootstraps the app-of-apps, and prints the `/etc/hosts` entries to add on client machines.

On a GPU node, run `./gpu-node-setup.sh` **before** `./first-time-setup.sh` — the NVIDIA driver requires a reboot, so it's cleaner to get that out of the way first. Both scripts are idempotent on k3s and kubeconfig, so either order works, but GPU-first avoids an extra reboot mid-setup. `gpu-node-setup.sh` can also be run standalone if you only want a GPU-enabled k3s without the ArgoCD GitOps stack.

## Key Commands

Run `make help` to list all available targets. Common ones:

```bash
make gpu-node-setup         # Set up GPU support (NVIDIA driver → CUDA → container toolkit → k3s → device plugin)
make lid-suspend-off        # Disable laptop suspend on lid close (run once after Ubuntu install)
make no-sleep               # Never suspend, even on battery; clean power-off at critical battery (run once)
make battery-conservation   # Cap battery charge at ~60% via a boot service (Lenovo ideapad_acpi; run once)
make install-k3s            # Install K3s
make kubeconfig             # Copy K3s kubeconfig to ~/.kube/config
make set-github-username GITHUB_USERNAME=myuser  # Replace YOUR_USERNAME in all YAMLs
make install-argocd         # Deploy ArgoCD
make argocd-password        # Print initial ArgoCD admin password
make bootstrap              # Apply app-of-apps to start all deployments
make status                 # Print sync status of all ArgoCD applications (one-shot)
make watch                  # Watch ArgoCD sync progress (streaming)
make traefik-ip             # Print the LoadBalancer IP assigned to Traefik
make homarr-secret              # Create the Homarr DB encryption key secret (auto-generated)
make cloudflared-secret TUNNEL_TOKEN=<token>  # Create the Cloudflare Tunnel token secret
make litellm-secret OPENAI_API_KEY=sk-... ANTHROPIC_API_KEY=sk-ant-...  # Create LiteLLM API key secrets
make brain-capture-secret          # Create the brain-capture API key secret (auto-generated)
make brain-capture-litellm-key     # Copy LiteLLM master key into brain-capture namespace
make north-star-secret             # Create the north-star API key secret (auto-generated)
make north-star-capture-key        # Copy brain-capture API key into north-star namespace (Quick log)
```

For ad-hoc operations not covered by the Makefile:
```bash
# Tail logs for a component
kubectl logs -n <namespace> -l app.kubernetes.io/name=<app> --tail=100 -f

# Force sync a specific ArgoCD app
kubectl patch application <app-name> -n argocd --type merge -p '{"operation":{"initiatedBy":{"username":"admin"},"sync":{}}}'
```

## Architecture

**GitOps flow:** Push to `main` → ArgoCD detects changes → applies to cluster automatically (prune + selfHeal enabled on all apps).

**Deployment order** is controlled by ArgoCD sync waves in `gitops/apps/*.yaml`:
1. Wave 1: MetalLB, cert-manager, metrics-server, argocd-config
2. Wave 2: local-path-provisioner, cert-issuer
3. Wave 3: Traefik (depends on MetalLB for LoadBalancer IP)
4. Wave 4: Applications (Homarr, Prometheus stack, Uptime Kuma, Ollama + Open WebUI, LiteLLM, Cloudflared, Syncthing, brain-capture, Whisper)
5. Wave 5: ingress-routes (Traefik IngressRoutes for all services)

**Traffic path:** DNS (`*.lab.hiteshp.in → 192.168.1.200`) → MetalLB → Traefik → services. TLS terminates at Traefik using self-signed certs from cert-manager.

## Repository Structure

```
gitops/
├── app-of-apps.yaml          # Single kubectl apply bootstraps everything
├── apps/                     # One ArgoCD Application per component
└── manifests/                # Raw Kubernetes resources (no Helm templating)
    ├── argocd-config/        # ArgoCD server ConfigMap (TLS disabled, Traefik terminates)
    ├── cert-issuer/          # ClusterIssuer for self-signed certs
    ├── ingress-routes/       # Traefik IngressRoute objects for each service
    ├── metallb-config/       # IP pool (192.168.1.200–220) + L2Advertisement
    ├── metallb-namespace/    # Namespace with privileged PSS labels required by MetalLB
    ├── monitoring-namespace/ # Namespace for Prometheus/Grafana/Uptime-Kuma
    ├── adguard/              # AdGuard Home — DNS filtering and ad blocking
    ├── immich/               # Immich photo library (postgres + ML worker + server)
    ├── immich-search/        # Immich semantic search prerequisites (vchord extension)
    ├── kopia/                # Kopia backup CronJobs (pendrive + B2 targets)
    ├── ollama/               # Ollama (GPU) + Open WebUI Deployments, Services, PVCs
    ├── litellm/              # LiteLLM proxy (OpenAI-compatible API aggregating Ollama + cloud providers)
    ├── cloudflared/          # Cloudflare Tunnel Deployment (token secret created via make)
    ├── panjika/              # Panjika static site — Odia almanac 2026–2027
    ├── status-api/           # Cluster health API (nvidia-smi, metrics-server, ArgoCD, Kopia)
    ├── syncthing/            # Syncthing file sync (vault/ ↔ MacBook)
    ├── brain-capture/        # Go capture API + brain-watcher CronJob (second brain)
    └── whisper/              # Whisper ASR — speech-to-text for voice notes
```

## Ollama / LLM Stack

**Hardware ceiling:** GTX 1650 4GB VRAM. 3B models on GPU (~30 tok/s). 7B models on CPU (~4 tok/s, 4.5GB RAM). Only one GPU model active at a time — Ollama evicts automatically.

| Model | Runs on | Speed | Purpose |
|-------|---------|-------|---------|
| `phi4-mini` (3.8B) | GPU ~2.5GB VRAM | ~30 tok/s | Real-time chat, personal docs, Immich Q&A |
| `deepseek-r1:1.5b` (1.5B) | GPU ~1.2GB VRAM | ~40 tok/s | Offline reasoning — no internet, no cloud |
| `qwen2.5:7b` (7B) | CPU ~4.5GB RAM | ~4 tok/s | Async agent tasks — slow tokens acceptable |

**LiteLLM routing** (for aider / agent-forge):
- Simple tasks → `phi4-mini` local (fast, free)
- Agent orchestration → `qwen2.5:7b` local (offline-capable)
- Heavy reasoning → `deepseek-r1:1.5b` local or Anthropic cloud via LiteLLM

Internal LiteLLM endpoint: `http://litellm.litellm.svc.cluster.local:4000/v1`

## Adding a New Application

1. Create `gitops/apps/myapp.yaml` — an ArgoCD `Application` resource pointing to a Helm chart or Git path
2. Add a `syncWave` annotation (wave 4 for apps, wave 5 for ingress routes)
3. If the app needs an ingress, add a `Traefik IngressRoute` to `gitops/manifests/ingress-routes/`
   - Place the `IngressRoute` in the **`traefik-system` namespace** (not the app's namespace) — cross-namespace routing is enabled via `allowCrossNamespace: true` in the Traefik Helm values
   - Use `tls: {}` to get Traefik's default self-signed certificate (same pattern as existing routes)
4. Push to GitHub — ArgoCD deploys automatically

## Network Configuration

- MetalLB IP pool: `192.168.1.200–192.168.1.220` — defined in `gitops/manifests/metallb-config/ippool.yaml`
- Traefik LoadBalancer IP: `192.168.1.200` — hardcoded in `gitops/apps/traefik.yaml`
- Domain: `*.lab.hiteshp.in` resolved via `/etc/hosts` on client machines
- If your LAN uses this range, update both files above before bootstrapping

Service URLs (add all to `/etc/hosts` pointing at `192.168.1.200`):

| Service | URL | Default Credentials |
|---------|-----|---------------------|
| ArgoCD | `https://argocd.lab.hiteshp.in` | admin / `make argocd-password` |
| Grafana | `https://grafana.lab.hiteshp.in` | admin / admin |
| Homarr | `https://homarr.lab.hiteshp.in` | — |
| Uptime Kuma | `https://status.lab.hiteshp.in` | — |
| Traefik dashboard | `https://traefik.lab.hiteshp.in` | — |
| Open WebUI | `https://chat.lab.hiteshp.in` | first user registered becomes admin |
| LiteLLM | `https://litellm.lab.hiteshp.in` | master key from `make litellm-secret` |
| Immich | `https://immich.lab.hiteshp.in` | first user registered becomes admin |
| Panjika | `https://panjika.lab.hiteshp.in` · `https://panjika.hiteshpattanayak.com` | Odia almanac 2026–2027, no auth |
| brain-capture | `https://brain.lab.hiteshp.in` · `https://brain.hiteshpattanayak.com` | API key from `make brain-capture-secret` |
| Syncthing | `https://syncthing.lab.hiteshp.in` | — |
| Study Queue | `https://study.lab.hiteshp.in` · `https://study.hiteshpattanayak.com` | no auth |
| North Star | `https://north-star.lab.hiteshp.in` · `https://north-star.hiteshpattanayak.com` | API key (`Authorization: Bearer`, secret `north-star-keys`) on `/api/*`; the page asks for it once per browser. Reads `<vault>/north-star-plan/` and recent notes in `<vault>/north-star/`; Quick log posts notes through brain-capture |

**Secrets that must be created manually** before ArgoCD deploys the respective app (cannot be stored in Git):

```bash
make homarr-secret                            # Homarr DB encryption key (auto-generated)
make cloudflared-secret TUNNEL_TOKEN=<token>  # Cloudflare Tunnel token
make litellm-secret OPENAI_API_KEY=sk-... ANTHROPIC_API_KEY=sk-ant-...  # LiteLLM API keys (master key auto-generated)
make brain-capture-secret                     # brain-capture API key (auto-generated)
make brain-capture-litellm-key                # Copy LiteLLM master key into brain-capture namespace
make study-secret                             # study API key (auto-generated, protects write endpoints)
make study-litellm-key                        # Copy LiteLLM master key into study namespace
make north-star-secret                        # north-star API key (auto-generated, protects /api/*)
make north-star-capture-key                   # Copy brain-capture API key into north-star namespace (Quick log)
```

Get the cloudflared token from Cloudflare Zero Trust → Networks → Tunnels → Create tunnel → Cloudflared. Set the public hostname service to `http://open-webui.ollama.svc.cluster.local:8080`.

The brain-capture tunnel route (`brain.hiteshpattanayak.com`) points to `http://brain-capture.brain-capture.svc.cluster.local:8080` — used by iOS Shortcuts since `brain.lab.hiteshp.in` uses a self-signed cert.

The study queue tunnel route (`study.hiteshpattanayak.com`) points to `http://study.study.svc.cluster.local:8080` — add this in Cloudflare Zero Trust → Networks → Tunnels → your tunnel → Public Hostnames.

Study docs written elsewhere (e.g. a course written in Claude Code) skip the LLM via `POST /api/topics/import` (study API key), body `{"title", "content", "parent_id"?, "tier"?, "source"?}`. A course is one parent topic with one child per lesson; children are listed on the parent's page (in import order), not on the index. Re-importing the same title under the same parent adds a new version. Imported docs can't be regenerated, and a topic the worker still owns (queued, decomposed, generating) returns 409. Vault copies of lessons are named `<course>-<lesson>.md`.

The North Star tunnel route (`north-star.hiteshpattanayak.com`) points to `http://north-star.north-star.svc.cluster.local:8080`. The plan data is behind the north-star API key (`make north-star-secret`); without the secret the pod does not start (missing secretKeyRef), and with an empty key it rejects every API request.

See [SECOND-BRAIN.md](services/brain-capture/SECOND-BRAIN.md) for full documentation of the second brain system.

## Gotchas

Non-obvious issues discovered in production — check here before debugging from scratch.

**ArgoCD pinned to v2.13.3**
v3.x introduced a Redis multi-arch issue on x86_64 with k3s: `exec format error` on the Redis container. Pinned to v2.13.3 until fixed upstream. Do not upgrade without testing.

**LiteLLM OOMKills on startup**
`main-latest` is a nightly dev build and spikes past 1Gi during startup due to Prisma schema migration. Fixes applied:
- Use `main-stable` image tag
- `DISABLE_SCHEMA_UPDATE=true` — skips Prisma migration
- `STORE_MODEL_IN_DB=false` — no database needed
- `DISABLE_ADMIN_UI=true` — drops the UI bundle overhead
- Memory limit set to 2Gi

**Open WebUI does not auto-connect to LiteLLM via env vars**
`OPENAI_API_BASE_URL` and `OPENAI_API_KEY` are set on the Open WebUI Deployment but Open WebUI's database takes precedence. The connection must be added manually: Admin Panel → Settings → Connections → add OpenAI entry with URL `http://litellm.litellm.svc.cluster.local:4000/v1` and the master key from `kubectl get secret litellm-keys -n litellm -o jsonpath='{.data.master-key}' | base64 -d`.

**Ollama ImagePullBackOff on restart**
`latest` image tag defaults to `imagePullPolicy: Always` in Kubernetes, causing a Docker Hub pull on every pod restart. For a ~4GB image this fails whenever Docker Hub has connectivity issues. Fixed with `imagePullPolicy: IfNotPresent` — uses the cached image and skips the pull.

**GPU held by Unknown-state pods**
When an Ollama pod gets stuck in `Unknown` state it retains the `nvidia.com/gpu: 1` resource, blocking new pods from scheduling (`Insufficient nvidia.com/gpu`). Fix: `kubectl delete pod <pod-name> -n ollama --force --grace-period=0`.

**DSLR photos (d750, eng, z6 1) not backed up to B2**
20GB of DSLR photos at `/mnt/external/photos/Pics/` are backed up to pendrive only (B2 free tier is 10GB). To add B2 backup: upgrade B2 to paid (~$1/month) then add `/mnt/external/photos/Pics/` to the B2 section of `gitops/manifests/kopia/cronjob.yaml` (currently only in the pendrive section). Also set Kopia policy: `kopia policy set /mnt/external/photos/Pics --compression=zstd`.

**Immich postgres AppArmor signal blocking**
The `cri-containerd.apparmor.d` profile blocks SIGINT between postgres processes, causing the WAL startup process to exit with code 1 after a 60-second timeout. This also causes `gosu` to hang (can't drop privileges) and `pg_ctl stop` to fail with `Permission denied`. Fix: add `container.apparmor.security.beta.kubernetes.io/<container-name>: unconfined` annotation to the pod template. Also applies to any container using `gosu` or inter-process signaling. The local-path provisioner creates PVC directories as root, so an initContainer running as root with `chown -R 999:999` is needed before postgres can initialize. After AppArmor is fixed, vchord.so loads correctly but `CREATE EXTENSION vchord CASCADE` must be run manually on first deployment before Immich connects (run `kubectl exec -n immich <postgres-pod> -- psql -U immich -d immich -c 'CREATE EXTENSION IF NOT EXISTS vchord CASCADE'`).

**Traefik IngressRoute namespace**
IngressRoutes must be created in the `traefik-system` namespace, not the app's namespace. Cross-namespace routing works via `allowCrossNamespace: true` in the Traefik Helm values. Putting an IngressRoute in the wrong namespace means Traefik silently ignores it.

**Self-signed cert not trusted by Python/aider (SSL connection error)**
Traefik uses `tls: {}` in IngressRoutes which means it generates its own self-signed cert (not from cert-manager). This cert is not trusted by system tools or Python by default. Things tried and why they failed:
- `update-ca-certificates` — fixes `curl`/`wget` but Python ignores the system trust store; it uses `certifi`'s bundled CA store instead
- `REQUESTS_CA_BUNDLE=""` — empty string doesn't disable verification, it causes Python to fail loading the bundle
- `REQUESTS_CA_BUNDLE=/etc/ssl/certs/ca-certificates.crt` + `SSL_CERT_FILE=...` — correct approach in theory but Traefik regenerates its self-signed cert on each restart, so the trusted cert quickly goes stale
- **Fix that works**: `kubectl port-forward -n litellm svc/litellm 4000:4000` exposes LiteLLM over plain HTTP on localhost, bypassing SSL entirely. Managed as a systemd service (`make pf-litellm-service`) so it survives reboots. Aider and `llm` point to `http://localhost:4000/v1`.
- **Proper long-term fix**: switch IngressRoutes from `tls: {}` to cert-manager issued certs with a CA ClusterIssuer; then the CA cert can be trusted once system-wide and never changes

**Kubernetes secrets are namespace-scoped**
A secret in the `litellm` namespace cannot be referenced by a pod in the `ollama` namespace. The LiteLLM master key is duplicated into both namespaces by `make litellm-secret` for this reason. Same applies to `brain-capture` — run `make brain-capture-litellm-key` to copy it there.

**brain-capture image must be manually restarted after pushes**
ArgoCD doesn't restart pods when only the `latest` image tag changes. After pushing a new brain-capture image, SSH to the homelab and run: `kubectl rollout restart deployment/brain-capture -n brain-capture`

**Laptop suspended during power cuts**
GNOME's `sleep-inactive-battery-timeout` (900s, action `suspend`) suspended the node 15 minutes into every power cut, since nobody is ever at the keyboard. `HandleLidSwitch=ignore` doesn't help here, because that's GNOME idle suspend, not the lid. Fixed with `make no-sleep`, which masks `sleep/suspend/hibernate/hybrid-sleep.target` so nothing can suspend the machine, and sets UPower `CriticalPowerAction=PowerOff` (it was `HybridSleep`, which no longer works with those targets masked). A long outage now ends in a clean shutdown instead of a dead battery. Never test this with `systemctl suspend` on the live node.

**MetalLB speaker FRR permission denied errors (cosmetic)**
The MetalLB speaker pod (v0.15.x) logs continuous `permission denied` errors from the FRR sidecar container. This is a known bug — FRR is only used for BGP mode and these errors are harmless in L2 mode. Ignore them.

**MetalLB LoadBalancer IP stops responding to TCP after speaker restart**
Symptom: ping to `192.168.29.200` works (ICMP) but TCP port 443 is refused from WiFi clients. Root cause: after the speaker pod restarts, it doesn't always re-send gratuitous ARP correctly, leaving stale ARP cache entries on clients that work for ICMP but not TCP.

Permanent fix: a CronJob in `gitops/manifests/metallb-config/gratuitous-arp.yaml` runs `arping -U` every 5 minutes to keep ARP caches fresh across the network.

If it happens before the CronJob fires, manually re-trigger by deleting the speaker pod — it self-heals in ~20 seconds and re-announces the IP:
```bash
kubectl delete pod -n metallb-system -l app.kubernetes.io/component=speaker
```

## Network Layout

Two separate home networks:

| Router | Subnet | Gateway | DNS |
|--------|--------|---------|-----|
| JIO | `192.168.29.x` | `192.168.29.1` | `192.168.29.202` (AdGuard) + `1.1.1.1` fallback |
| Airtel | `192.168.1.x` | `192.168.1.1` | `192.168.1.1` (router default) |

**TODO: Airtel DNS**
Airtel is on a different subnet and can't reach AdGuard at `192.168.29.202`. To fix DNS caching on Airtel devices, log into `http://192.168.1.1` and set the primary DNS to `1.1.1.1`. Password not known at time of writing — check the sticker on the back of the Airtel router.

## Helm Chart Sources

| Component | Source | Version |
|-----------|--------|---------|
| ArgoCD | github.com/argoproj/argo-cd | v2.13.3 (pinned — v3.x has a Redis/ECR multi-arch issue on x86_64 with k3s) |
| MetalLB | metallb/metallb | 0.15.3 |
| cert-manager | jetstack/cert-manager | 1.19.1 |
| Traefik | traefik/traefik | 37.4.0 |
| local-path-provisioner | rancher/local-path-provisioner | 0.0.34 |
| metrics-server | kubernetes-sigs/metrics-server | 3.13.0 |
| kube-prometheus-stack | prometheus-community | 80.0.0 |
| Homarr | homarr-labs/homarr | 8.4.3 |
| Uptime Kuma | helm.irsigler.cloud/uptime-kuma | 2.24.0 |
| Immich | immich-app/immich-charts | 0.12.0 |

## Future Hardware

### Phase 1 — Mac Mini M6 32GB (₹2,07,900)

**Trigger:** Legion feels limiting after a few weeks of daily use.
**Timing:** After MacBook situation resolves (company sale confirmed or MacBook Air purchased).

Joins cluster as K3s primary node. Unlocks: `qwen2.5:32b` orchestrator, `deepseek-r1:32b` distill, multimodal model (llava or minicpm-v) for Immich.

Migration steps:
1. Join Mac Mini as K3s worker node
2. Drain and migrate workloads from Legion
3. Pull models on Mac Mini
4. Update LiteLLM to point at Mac Mini's Ollama
5. Legion becomes secondary (see Phase 2)

### Phase 2 — Legion repurposing (after Phase 1 stable)

Options: (A) secondary K3s worker, (B) dedicated storage node, (C) always-warm phi4-mini host, (D) decommission.
