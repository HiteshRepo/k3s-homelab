# k3s-homelab

GitOps homelab on K3s. Runs on a single Ubuntu laptop on your home network.

## What's Included

| App | URL | Purpose |
|-----|-----|---------|
| ArgoCD | https://argocd.lab.hiteshp.in | GitOps engine |
| Homarr | https://homarr.lab.hiteshp.in | Dashboard |
| Grafana | https://grafana.lab.hiteshp.in | Metrics dashboards |
| Uptime Kuma | https://status.lab.hiteshp.in | Uptime monitoring |
| Traefik | https://traefik.lab.hiteshp.in | Ingress controller |
| Open WebUI | https://chat.lab.hiteshp.in | LLM chat UI (backed by Ollama + LiteLLM) |
| LiteLLM | https://litellm.lab.hiteshp.in | OpenAI-compatible proxy (Ollama + cloud APIs) |
| Immich | https://immich.lab.hiteshp.in | Photo library with ML search |
| brain-capture | https://brain.lab.hiteshp.in | Second brain — capture API + watcher CronJob |
| Panjika | https://panjika.lab.hiteshp.in | Odia almanac 2026–2027 |
| status-api | https://status-api.lab.hiteshp.in | Cluster health feed for iOS widget |
| Syncthing | https://syncthing.lab.hiteshp.in | File sync (vault/ ↔ MacBook) |
| Kopia | — | Backup (pendrive + B2 targets, no UI) |
| AdGuard | — | DNS filtering (JIO network, no ingress) |
| Whisper | — | Speech-to-text ASR (internal only) |
| Cloudflared | — | Cloudflare Tunnel for external access |

## Network

- MetalLB IP pool: `192.168.1.200 – 192.168.1.220`
- Traefik LoadBalancer IP: `192.168.1.200`
- Domain: `*.lab.hiteshp.in` (fake local domain, resolved via /etc/hosts)

> If your router uses `192.168.1.200+` for DHCP, adjust the IP pool in
> `gitops/manifests/metallb-config/ippool.yaml` and Traefik's IP in
> `gitops/apps/traefik.yaml` to a free range.

---

## Setup

### Step 1 — Install Ubuntu 26.04 on the laptop

Fresh install. Disable Secure Boot if prompted.

### Step 2 — Clone this repo

```bash
git clone https://github.com/YOUR_USERNAME/k3s-homelab.git
cd k3s-homelab
```

### Step 3 — (GPU nodes only) Set up GPU support

If the laptop has an NVIDIA GPU, run this first — it installs the driver and requires a reboot before continuing:

```bash
./gpu-node-setup.sh
```

Re-run after reboot to complete the remaining layers (CUDA, container toolkit, device plugin).

### Step 4 — Run first-time setup

```bash
./first-time-setup.sh
```

This handles everything: prompts for your GitHub username, replaces placeholders, installs K3s and ArgoCD, bootstraps the app-of-apps, and prints the `/etc/hosts` entries to add on client machines.

### Step 5 — Set up /etc/hosts

Add these lines to `/etc/hosts` on any machine you want access from
(replace `192.168.1.200` with the IP printed by the setup script):

```
192.168.1.200   argocd.lab.hiteshp.in
192.168.1.200   homarr.lab.hiteshp.in
192.168.1.200   grafana.lab.hiteshp.in
192.168.1.200   status.lab.hiteshp.in
192.168.1.200   traefik.lab.hiteshp.in
192.168.1.200   chat.lab.hiteshp.in
192.168.1.200   litellm.lab.hiteshp.in
192.168.1.200   immich.lab.hiteshp.in
192.168.1.200   brain.lab.hiteshp.in
192.168.1.200   panjika.lab.hiteshp.in
192.168.1.200   status-api.lab.hiteshp.in
192.168.1.200   syncthing.lab.hiteshp.in
```

### Step 6 — (Optional) Create app secrets

Several apps require secrets that cannot be stored in Git. Create them before ArgoCD deploys the respective app:

```bash
make homarr-secret                            # Homarr DB encryption key (auto-generated)
make brain-capture-secret                     # brain-capture API key (auto-generated)
make brain-capture-litellm-key                # Copy LiteLLM master key into brain-capture namespace
```

### Step 8 — (Optional) LiteLLM cloud API keys

To enable OpenAI and/or Anthropic models in Open WebUI, create the secret **before** ArgoCD deploys LiteLLM:

```bash
make litellm-secret OPENAI_API_KEY=sk-... ANTHROPIC_API_KEY=sk-ant-...
```

Then retrieve the auto-generated master key and add the connection manually in Open WebUI — env vars alone are not enough as Open WebUI's database takes precedence:

```bash
kubectl get secret litellm-keys -n litellm -o jsonpath='{.data.master-key}' | base64 -d
```

Open WebUI → Admin Panel → Settings → Connections → add OpenAI entry:
- **URL**: `http://litellm.litellm.svc.cluster.local:4000/v1`
- **Key**: master key from above

### Step 9 — (Optional) Cloudflare Tunnel for external access

To expose Open WebUI outside your LAN via Cloudflare Tunnel:

1. Create a tunnel in [Cloudflare Zero Trust](https://one.dash.cloudflare.com) → Networks → Tunnels → Create tunnel → Cloudflared
2. Copy the tunnel token, then:
   ```bash
   make cloudflared-secret TUNNEL_TOKEN=<token>
   ```
3. In the Cloudflare dashboard, add a public hostname:
   - Hostname: `chat.yourdomain.com`
   - Service: `http://open-webui.ollama.svc.cluster.local:8080`

---

## TODO

- [ ] **Tailscale** — no domain needed, free for personal use, install on the GPU laptop and any client device; reach all services over the Tailscale network without exposing anything publicly
- [ ] **Homarr setup** — add tiles for all services so it becomes a useful homepage; configure via `https://homarr.lab.hiteshp.in`
- [ ] **Kimi (Moonshot AI) integration** — OpenAI-compatible API, strong long-context and reasoning, free tier available; add to LiteLLM config; check current rate limits at platform.moonshot.cn
- [ ] **Self-signed SSL → cert-manager CA** — switch IngressRoutes from `tls: {}` to cert-manager issued certs with a CA ClusterIssuer so tools like Python/aider trust the cert without port-forwarding

## Adding a New App

1. Create `gitops/apps/myapp.yaml` (ArgoCD Application pointing to a Helm chart or Git path)
2. Add a Traefik `IngressRoute` to `gitops/manifests/ingress-routes/` if the app needs external access
3. Push to GitHub — ArgoCD auto-discovers and deploys it

See `CLAUDE.md` for the full pattern including sync waves and IngressRoute conventions.

## Credentials

| Service | Username | Password |
|---------|----------|----------|
| ArgoCD | admin | run `make argocd-password` |
| Grafana | admin | admin |
| Open WebUI | — | first user registered becomes admin |
| LiteLLM | — | master key printed by `make litellm-secret` |
| Immich | — | first user registered becomes admin |
| brain-capture | — | API key from `make brain-capture-secret` |
