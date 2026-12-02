# ⚡ Zetnix

**A lightweight, OpenShift-inspired Kubernetes web console built with Go (`k8s.io/client-go`) and React/TypeScript.**

Zetnix compiles the entire React frontend and Go control-plane backend into a **single binary** (`//go:embed`) or minimal container image (~25 MB compressed), consuming ~15–30 MB RAM at runtime. It is designed to run cleanly on single-node VPS clusters (`k3s`, `k3d`, `kubeadm`, `microk8s`) as well as multi-node production environments.

[![Release](https://img.shields.io/badge/version-v1.6.0-06b6d4?style=flat-square)](#)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white)](#)
[![React](https://img.shields.io/badge/React-18%20%2B%20TypeScript-61DAFB?style=flat-square&logo=react&logoColor=black)](#)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg?style=flat-square)](LICENSE)

---

## Features

- **Dual Perspectives (`Platform` & `Developer`)**: Switch between cluster administration (Command Center, Nodes & Compute, Events, Storage) and application workflows (Topology Mesh, Developer Catalog, Deployments, Routes). Switching to **Developer** automatically scopes out system namespaces just like OpenShift.
- **OpenShift-Style Project Scoping**: Cleanly separates **Your Projects** from **System Namespaces** (`kube-system`, `kube-public`, `kube-node-lease`), includes a one-click **`Hide kube-*`** filter toggle, inline project/namespace creation, and smart default namespace targeting across YAML templates.
- **Interactive Topology Mesh**: Pan, zoom, drag, and auto fit-to-screen across application topology graphs grouping Ingresses → Services → Workloads (Deployments, StatefulSets, DaemonSets, Jobs, CronJobs) & standalone Pods → PVCs with layer filters, live replica rings, and Pod status dots.
- **Command Center & Incident Diagnostics**: Radial health index gauge, live CPU & Memory telemetry sparklines, Pod phase distribution bar, actionable diagnostic alert banner jumping straight to failing Pod logs (`CrashLoopBackOff`, `ImagePullBackOff`, `Failed`), and quick-filter tables (**Issues Only**).
- **Rich Resource Inspector Drawer**: Dedicated detail panels for Pods (containers, node jump link, parent workload link), Workloads (scale `+/-`, rollout restart, linked HPA policy, managed Pods), HorizontalPodAutoscalers (`autoscaling/v2` metrics, min/max bounds, conditions), Nodes (host/runtime info, conditions, scheduled Pods), Services (port mappings, selectors, endpoints), Ingresses (TLS & routing rules), ConfigMaps (copyable values), Secrets (masked metadata), and PVCs.
- **HorizontalPodAutoscaler (`autoscaling/v2`) View & Builder**: Inspect live CPU/Memory utilization targets vs current readings, `min`–`max` replica ranges, scaling status, and controller conditions, or attach a new HPA to any `Deployment` or `StatefulSet` directly from the UI without hand-writing YAML.
- **Real-Time Sync & Single-Shot Snapshot**: Consolidated `/api/v1/snapshot` payload paired with Kubernetes Watch over Server-Sent Events (`/api/v1/watch`) so Pod and Deployment transitions update automatically without manual refresh.
- **Live Log Streaming (`SSE`)**: Stream container logs in real time with container selector, tail length (`100` / `250` / `1000`), grep search, line wrapping, pause/follow, and `.log` export.
- **Interactive Web Terminal (`xterm.js` + WebSocket PTY)**: Attach an interactive `/bin/sh` or `/bin/bash` session directly into any running container via `k8s.io/client-go` SPDY `remotecommand` with dynamic PTY resize and proxy keepalive pings.
- **Multi-Document YAML Studio, App Catalog & Quick Creators**: Client-side YAML syntax validation (`js-yaml`), auto-formatting, live resource YAML inspection/editing, multi-document apply (`---`), Developer Catalog stacks, and contextual **`+ New PVC`**, **`+ New ConfigMap`**, and **`+ New Secret`** buttons.
- **Command Palette (`⌘K` / `Ctrl+K`) & Dual Themes**: Instant Spotlight search across views, workloads, pods, and services, with Obsidian Dark and Daylight Light themes.
- **In-UI Multi-Cluster Setup**:
  - **VPS SSH Auto-Tunnel**: Pure-Go (`golang.org/x/crypto/ssh`) SSH tunnel that automatically discovers and reads the remote kubeconfig (`~/.kube/config`, `k3s.yaml`, `rke2.yaml`, `admin.conf`, `k0s`, `microk8s`) and forwards the Kubernetes API locally in memory.
  - **Kubeconfig File / YAML**: Switch contexts from `~/.kube/config`, upload a `.yaml`/`config` file, or paste kubeconfig YAML in memory.
  - **API URL + Token**: Connect directly using a Kubernetes API endpoint and ServiceAccount Bearer Token.
  - **Built-in Demo Sandbox (`--demo`)**: Self-contained interactive Kubernetes simulator with realistic metrics, live logs, simulated container shell, and a Chaos trigger for testing or demos without a cluster.
- **Built-in Login & OpenShift-Style Namespace RBAC**: Multi-user authentication (`admin`, `developer`, `viewer` roles) with bcrypt password hashes, `HttpOnly` HMAC-SHA256 session cookies, and server-side namespace scoping (including wildcards like `team-*`). Non-admin users only see and operate inside their assigned namespaces, with an integrated **Users & Access** management console and optional persistent JSON storage via `--users-file` / `ZETNIX_USERS_FILE`.
- **Host TCP Port Forwarder (VPS Global Exposure)**: Expose any Kubernetes `Service` or `Pod` (MySQL, Postgres, Redis, internal APIs) directly onto the VPS host IP (`0.0.0.0:<port>` or `127.0.0.1:<port>`) over Kubernetes SPDY without recreating `k3d` port mappings, complete with automatic Pod-restart reconnection, RBAC scoping, and persistent rules via `--forwards-file` / `ZETNIX_FORWARDS_FILE`.

---

## Architecture

```mermaid
flowchart LR
    Browser["React + TypeScript SPA<br/>(xterm.js, Topology, YAML Studio)"]
    Server["Zetnix Go Server<br/>(//go:embed UI, REST, SSE, WS PTY)"]
    Manager["Cluster Driver Manager<br/>(Context Switcher & Tunnels)"]
    K8s["Kubernetes Driver<br/>(client-go, dynamic, metrics)"]
    SSH["In-Process SSH Tunnel<br/>(golang.org/x/crypto/ssh)"]
    Demo["Demo Sandbox Driver<br/>(Simulated Cluster)"]
    Cluster["Kubernetes API Server<br/>(k3s / k3d / kubeadm / EKS / GKE)"]

    Browser <-->|"HTTPS / SSE / WebSocket"| Server
    Server --> Manager
    Manager --> K8s
    Manager --> Demo
    K8s -->|"Direct / In-Cluster"| Cluster
    K8s -->|"Tunneled TLS"| SSH -->|"SSH Port Forward"| Cluster
```

---

## Quick Start

### Prerequisites

- **Go** `1.26+` (for building from source)
- **Node.js** `20+` & **npm** (for building the React frontend)
- *(Optional)* **Make** (`apt install make`) and **Docker** for container builds

### 1. Build & Run Locally

```bash
git clone https://github.com/zihad15/zetnix.git
cd zetnix

npm --prefix web ci && npm --prefix web run build
go build -ldflags="-s -w" -o bin/zetnix ./cmd/zetnix
# (or simply: make build)

./bin/zetnix --addr :1504
```

Open `http://localhost:1504`.

#### Automatic Cluster Discovery Order
Unless `--demo` or `--kubeconfig` is specified explicitly, Zetnix automatically checks for a local cluster on startup in this order:
1. **In-Cluster (`ServiceAccount`)** — when running inside a Kubernetes Pod.
2. **Readable Kubeconfig** — checks `$KUBECONFIG`, `~/.kube/config`, `/etc/rancher/k3s/k3s.yaml`, `/etc/rancher/rke2/rke2.yaml`, and `/etc/kubernetes/admin.conf` in order.
3. **Demo Sandbox Mode** — automatic fallback when no cluster config is present or readable.

### 2. Run with Docker

```bash
docker build -t zetnix:1.6.0 .
docker run --rm -p 1504:1504 zetnix:1.6.0 --demo
```

To mount your local kubeconfig into the container:

```bash
docker run --rm -p 1504:1504 \
  -v ~/.kube/config:/home/zetnix/.kube/config:ro \
  -e KUBECONFIG=/home/zetnix/.kube/config \
  zetnix:1.6.0
```

---

## Deploying on a VPS / Production

Running Zetnix directly on the same VPS or inside the Kubernetes cluster eliminates SSH tunnel latency and gives sub-10ms API response times. Because Zetnix automatically discovers local kubeconfigs on startup, running it on a server with an existing Kubernetes cluster (`k3s`, `k3d`, `rke2`, or `kubeadm`) works out of the box.

### Option A: Systemd Service on Linux VPS + HTTPS Reverse Proxy (Recommended)

Running Zetnix directly as a host `systemd` service keeps the control plane completely independent of cluster workloads—even if pods, Ingress/Traefik, or deployments are restarted or deleted, the Zetnix UI stays online.

Pre-built service templates, env config (`chmod 0600`), reverse-proxy snippets, and an automated installer live in [`deploy/systemd/`](deploy/systemd/).

#### 1. Clone, Install Prerequisites, & Run Automated Installer

Clone the repository on your VPS:

```bash
git clone https://github.com/zihad15/zetnix.git
cd zetnix
```

If **Docker** is already installed on your VPS (such as a `k3d` host), you can skip installing Go/Node.js—`install.sh` will automatically compile the binary inside Docker. Otherwise, install **Go `1.26+`** and **Node.js `22 LTS`** on Ubuntu/Debian:

```bash
sudo apt-get update && sudo apt-get install -y curl tar ca-certificates
curl -fsSL https://deb.nodesource.com/setup_22.x | sudo -E bash -
sudo apt-get install -y nodejs

GO_VER=$(curl -fsSL https://go.dev/VERSION?m=text | head -n1)
ARCH=$(dpkg --print-architecture)
curl -fsSLO "https://go.dev/dl/${GO_VER}.linux-${ARCH}.tar.gz"
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf "${GO_VER}.linux-${ARCH}.tar.gz"
rm -f "${GO_VER}.linux-${ARCH}.tar.gz"
echo 'export PATH="/usr/local/go/bin:$PATH"' | sudo tee /etc/profile.d/go.sh
export PATH="/usr/local/go/bin:$PATH"
go version && node -v
```

*(On RHEL / Rocky / AlmaLinux / Fedora, replace the Node.js lines with `curl -fsSL https://rpm.nodesource.com/setup_22.x | sudo bash - && sudo dnf install -y nodejs`.)*

Then run the installer (this also handles future upgrades cleanly—just run `git pull && sudo bash deploy/systemd/install.sh` without overwriting `/etc/zetnix/zetnix.env`):

```bash
sudo bash deploy/systemd/install.sh
```

The installer builds the frontend & Go binary (or builds via Docker if Go/Node aren't installed), installs `/usr/local/bin/zetnix`, generates `/etc/zetnix/zetnix.env` (`chmod 0600`) with a random bootstrap admin password, configures `/var/lib/zetnix/users.json` for persistent RBAC accounts, and starts `zetnix.service`.

#### 2. Recommended Environment Settings (`/etc/zetnix/zetnix.env`)

```dotenv
# Listen on all interfaces (0.0.0.0:1504) with built-in login protection active.
# Tighten to 127.0.0.1:1504 once fronted by Caddy/Nginx HTTPS reverse proxy on the same host:
ZETNIX_ADDR=0.0.0.0:1504

# Leave commented for auto-discovery (/root/.kube/config, k3s.yaml, rke2.yaml, admin.conf),
# or set an explicit path:
# KUBECONFIG=/root/.kube/config

# Bootstrap admin credentials, persistent RBAC users, and persistent host port forwards (chmod 600)
ZETNIX_AUTH_USER=admin
ZETNIX_AUTH_PASS=replace-with-a-strong-password
ZETNIX_USERS_FILE=/var/lib/zetnix/users.json
ZETNIX_FORWARDS_FILE=/var/lib/zetnix/forwards.json

# Keep false on public servers so users cannot upload external kubeconfigs/SSH keys from the UI
ZETNIX_ALLOW_KUBECONFIG_UPLOAD=false
```

> If you put **Caddy** or **Nginx** in front on port 443, switch `ZETNIX_ADDR` to `127.0.0.1:1504` (or keep `0.0.0.0:1504` and block port `1504` in `ufw` so external traffic enters only through HTTPS).

#### 3. Recommended Systemd Unit ([`deploy/systemd/zetnix.service`](deploy/systemd/zetnix.service))

```ini
[Unit]
Description=Zetnix Kubernetes Control Plane
Documentation=https://github.com/zihad15/zetnix
After=network-online.target docker.service k3s.service
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/var/lib/zetnix
StateDirectory=zetnix
Environment=HOME=/root
EnvironmentFile=/etc/zetnix/zetnix.env
ExecStart=/usr/local/bin/zetnix
Restart=always
RestartSec=3
TimeoutStopSec=15
LimitNOFILE=65536
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
```

Useful service commands:

```bash
sudo systemctl status zetnix
sudo journalctl -u zetnix -f
sudo systemctl restart zetnix
```

#### 4. Recommended HTTPS Reverse Proxy

- **Option 1 — Caddy** (automatic Let's Encrypt TLS + zero extra SSE/WebSocket config, see [`deploy/systemd/Caddyfile.example`](deploy/systemd/Caddyfile.example)):
  ```caddyfile
  zetnix.example.com {
      reverse_proxy 127.0.0.1:1504
  }
  ```
- **Option 2 — Nginx** (includes WebSocket PTY headers + `proxy_buffering off` so live Logs/Watch SSE streams flush immediately, see [`deploy/systemd/nginx.conf.example`](deploy/systemd/nginx.conf.example)):
  ```nginx
  server {
      listen 80;
      server_name zetnix.example.com;

      location / {
          proxy_pass http://127.0.0.1:1504;
          proxy_http_version 1.1;
          proxy_set_header Upgrade $http_upgrade;
          proxy_set_header Connection "upgrade";
          proxy_set_header Host $host;
          proxy_set_header X-Forwarded-Proto $scheme;
          proxy_buffering off;
          proxy_cache off;
          proxy_read_timeout 3600s;
      }
  }
  ```

### Option B: Deploy In-Cluster (`k3s` / `k3d` / `kubeadm`)

1. Build the image (and import it if using `k3d`):
   ```bash
   docker build -t zetnix:1.6.0 .
   # For k3d:
   k3d image import zetnix:1.6.0 -c <your-cluster-name>
   ```
2. Update the `password` inside `zetnix-auth` in [`deploy/k8s/zetnix.yaml`](deploy/k8s/zetnix.yaml), and optionally uncomment the `Ingress` block at the bottom of the manifest.
3. Apply to your cluster:
   ```bash
   kubectl apply -f deploy/k8s/zetnix.yaml
   ```
4. Access via port-forward or your Ingress domain:
   ```bash
   kubectl -n zetnix-system port-forward svc/zetnix 1504:80
   ```

### Option C: Connect Remotely via Built-in SSH Auto-Tunnel

1. Run `./bin/zetnix --addr :1504` on your workstation.
2. Open the **Cluster Connections** modal in the top bar → **VPS SSH Auto-Tunnel**.
3. Enter your VPS IP/hostname, SSH port, username, and SSH key (or password).
4. Zetnix establishes an in-process encrypted SSH tunnel, locates your remote kubeconfig automatically, and switches the console to your cluster.

---

## Configuration Reference

All CLI flags have corresponding environment variables:

| CLI Flag | Environment Variable | Default | Description |
|---|---|---|---|
| `--addr` | `ZETNIX_ADDR` | `:1504` | HTTP listen address |
| `--kubeconfig` | `KUBECONFIG` | `auto` | Path to kubeconfig file (auto-discovers `~/.kube/config`, `k3s.yaml`, `rke2.yaml`, `admin.conf`, or falls back to in-cluster / Demo mode) |
| `--context` | `ZETNIX_CONTEXT` | `""` | Initial kubeconfig context override |
| `--demo` | `ZETNIX_DEMO` | `false` | Force built-in interactive Demo Sandbox Cluster |
| `--allow-kubeconfig-upload` | `ZETNIX_ALLOW_KUBECONFIG_UPLOAD` | `true` | Allow connecting clusters via UI (SSH/Kubeconfig/Token) |
| `--cluster-name` | `ZETNIX_CLUSTER_NAME` | `""` | Custom display label for the initial cluster |
| `--static-dir` | `ZETNIX_STATIC_DIR` | `""` | Serve UI assets from disk instead of embedded bundle |
| `--auth-user` | `ZETNIX_AUTH_USER` | `admin` | Bootstrap admin username when built-in login protection is enabled |
| `--auth-pass` | `ZETNIX_AUTH_PASS` | `""` | Bootstrap admin password/token protecting API & UI |
| `--users-file` | `ZETNIX_USERS_FILE` | `""` | Path to persistent bcrypt user & namespace RBAC store JSON file (`0600`) |
| `--forwards-file` | `ZETNIX_FORWARDS_FILE` | `""` | Path to persistent host TCP port-forward rules JSON file (`0600`) |

### Multi-User Roles & Namespace Scoping (RBAC)

When signed in as an `admin`, open **Users & Access** in the sidebar to create or update accounts with per-namespace rules (exact names or wildcards such as `team-*` or `*`):

| Role | Scope & Permissions |
|---|---|
| `admin` | Full cluster access across all namespaces, Nodes & Compute, Cluster Switcher, Namespace creation, and User RBAC management |
| `developer` | Inspect, deploy YAML, scale/restart/delete workloads, manage ConfigMaps/Secrets/PVCs, stream Logs, and open Web Terminals strictly within assigned namespaces |
| `viewer` | Read-only observability (`Topology`, `Workloads`, `Pods`, `Logs`, `Events`, read-only YAML) strictly within assigned namespaces; mutations and Shell execution return `403 Forbidden` |

---

## API Overview

| Method & Path | Purpose |
|---|---|
| `GET /api/v1/health` | Health check and Zetnix version |
| `GET /api/v1/auth/status` | Check session state, active role, and permitted namespaces |
| `POST /api/v1/auth/login` | Issue `HttpOnly` HMAC-signed session cookie |
| `POST /api/v1/auth/logout` | Clear session cookie |
| `GET / POST / DELETE /api/v1/users` | Admin-only user & namespace RBAC management |
| `GET /api/v1/snapshot?namespace=...` | Consolidated cluster snapshot (nodes, pods, workloads, topology, overview, events) |
| `GET /api/v1/cluster` | Active cluster status and available contexts |
| `POST /api/v1/cluster/switch` | Switch active cluster context |
| `POST /api/v1/cluster/connect` | Connect via uploaded kubeconfig YAML |
| `POST /api/v1/cluster/connect-ssh` | Connect via in-process SSH tunnel + remote kubeconfig discovery |
| `POST /api/v1/cluster/connect-token` | Connect via Kubernetes API URL + Bearer Token |
| `POST /api/v1/cluster/disconnect` | Close and remove a dynamic cluster/tunnel |
| `GET /api/v1/watch?namespace=...` | Real-time SSE stream for Pod, Deployment, and Event updates |
| `GET /api/v1/pods/{ns}/{pod}/logs` | Real-time SSE container log stream |
| `GET /api/v1/pods/{ns}/{pod}/exec` | WebSocket PTY container terminal |
| `GET /api/v1/yaml` & `POST /api/v1/yaml/apply` | Fetch resource YAML and apply multi-document manifests |
| `POST /api/v1/workloads/scale` & `restart` | Scale replicas or trigger rolling restarts |
| `GET / POST / DELETE /api/v1/portforwards` | Manage persistent host-to-Kubernetes TCP port forwards (`0.0.0.0` / `127.0.0.1`) |

---

## Development & Testing

Run the Go backend API and Vite HMR frontend side by side during development:

```bash
# Terminal 1 — Go API (Demo Sandbox mode)
make dev-api

# Terminal 2 — Vite HMR dev server (http://localhost:5173)
make dev-ui
```

Run tests and production builds:

```bash
# Frontend type-check + Vite build
npm --prefix web run build

# Backend unit & HTTP handler tests
go test -count=1 -v ./...

# Full single-binary build
make build
```

---

## Security Notes

- Uploaded kubeconfigs, SSH passwords/private keys, and Bearer tokens used in dynamic cluster connections are kept **in memory only** and are never written to disk.
- When exposing Zetnix beyond localhost, set `ZETNIX_AUTH_PASS` and `ZETNIX_USERS_FILE` (or place Zetnix behind an authenticating HTTPS reverse proxy), and consider setting `ZETNIX_ALLOW_KUBECONFIG_UPLOAD=false` if only the host cluster should be accessible.
- All namespace and role RBAC checks are enforced server-side in Go (not only hidden in the React UI), including multi-document YAML inspection, SSE watch streams, pod log streams, and WebSocket container shells.
- Review [`deploy/k8s/zetnix.yaml`](deploy/k8s/zetnix.yaml) RBAC scope (`ClusterRole`) before deploying to multi-tenant clusters and tighten permissions to least privilege where needed.

---

## Contributing

Contributions, bug reports, and feature ideas are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.

## License

Licensed under the [Apache License 2.0](LICENSE).
