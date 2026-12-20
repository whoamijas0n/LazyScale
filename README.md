<div align="center">

<img src="img/logo.png" alt="logo" width="600" height="auto" />



# LazyScale

</div>

A Linux-universal **Tailscale** Terminal User Interface (TUI) written in **Go**, featuring a warm Tailscale-inspired **orange/amber/gold** theme, first-class modular integration for **Proxmox VE** (directly on a PVE host or from a dedicated Admin/Gateway LXC), and decoupled control-plane support for **Tailscale Cloud** and **Headscale**.

## Features

- **Universal Linux Core (zero extra config):**
  - Direct `tailscaled` Unix socket (`LocalAPI`) client + controlled CLI fallback
  - Live route visibility (`⚡ Direct` vs `◐ DERP`), Rx/Tx counters, Exit Nodes, Subnet Routes, and `serve`/`funnel`
  - Interactive SSH / `pct enter` handoff (`c` / `Enter`) with clean terminal restoration
  - Real-time inbound Tailscale session detection (`/proc/net/tcp(6)` + `/localapi/v0/whois`)
  - Async `ping` (with latency sparklines) and `netcheck` diagnostics
- **Proxmox VE Dual-Mode Integration (Local Host & Dedicated Admin LXC):**
  - Auto-detects local Proxmox VE nodes (`pct`/`qm`/`/etc/pve`) OR connects remotely via `PVEAPIToken` REST API + SSH from an Admin/Gateway LXC or workstation
  - Correlates Proxmox LXCs & QEMU VMs ↔ Tailscale peers ↔ Subnet Router coverage ↔ Effective user permissions
  - Safe, dry-run-first automation with unified diffs and automatic `0600` backups (stored outside `/etc/pve/lxc/`):
    - Unprivileged LXC `/dev/net/tun` patching + Tailscale install (`i`)
    - QEMU VM integration via QEMU Guest Agent (`i`) or agentless Subnet Router rules
    - Host / Gateway IP forwarding, physical NIC detection under `vmbr*`, persistent `systemd` UDP GRO optimization, Subnet Router & Proxmox `:8006` Serve (`w` / `s`)
- **Visual Permissions Engine (HuJSON Comment-Preserving):**
  - Grant or revoke access for users/groups to **1 VM/LXC, multiple, or all** (`g` / `d`)
  - Edits Policy Files via `github.com/tailscale/hujson` preserving every comment and formatting rule
  - Mandatory unified Diff preview + remote `/acl/validate` + `ETag` optimistic locking + automatic local backup & rollback (`b`)
  - Supports **Tailscale Cloud API v2** (OAuth2 / API Key) and **Headscale REST API v1**
- **TUI Accessibility (`/tui-design`):**
  - Persistent Multi-Panel layout (`lazygit`-inspired), responsive down to `80×24`
  - Warm orange/amber dark & light auto-detection, 16-ANSI graceful downsampling, `NO_COLOR`, and `--ascii` mode

## Dependencies & Installation

LazyScale compiles to a **single static Linux binary** (`CGO_ENABLED=0`) with zero shared-library dependencies. The system packages below are only external tools invoked for specific features:

| Dependency | Scope | Required? | Purpose |
| :--- | :--- | :--- | :--- |
| `tailscale` / `tailscaled` | Local node | **Required** (unless `--demo` or PVE-only) | LocalAPI Unix socket (`/run/tailscale/tailscaled.sock`), `ping`, `netcheck`, `up`/`down`, `serve`/`funnel` |
| `openssh-client` (`ssh`) | Client / Admin LXC | **Recommended** | Interactive SSH handoff (`c`/`Enter`) and remote Proxmox host management (`--pve-host`) |
| `ethtool` | Proxmox host / Gateway | **Optional** | Inspecting and enabling UDP GRO forwarding (`pve audit`, `w`) |
| `iproute2` (`ip`), `procps` (`sysctl`) | Proxmox host / Gateway | **Optional** *(usually preinstalled)* | Bridge CIDR auto-detection (`vmbr*`) and IPv4/IPv6 forwarding |
| `curl` | Target LXCs / VMs | **Optional** | Only needed inside guest LXCs/VMs when running the 1-click Tailscale installer (`i`) |
| `wl-clipboard` or `xclip`/`xsel` | Desktop Linux | **Optional** | Clipboard copy (`y`); gracefully falls back to status-bar display on headless/SSH servers |
| `qemu-guest-agent` | Inside QEMU VMs | **Optional** | Auto-discovering VM LAN IPs and installing Tailscale via `qm guest exec` |
| `go` (`1.24+`), `git`, `make` | Build host only | **Build only** | Only required when compiling LazyScale from source |

*(Proxmox CLI tools `pct`, `qm`, and `pvesh` are already included on Proxmox VE nodes and are **not** needed on remote clients or dedicated Admin LXCs.)*

### Installing Dependencies by Distribution

#### Debian / Ubuntu / Proxmox VE (`apt`)

```bash
# Runtime dependencies (Proxmox host or Admin LXC)
sudo apt update
sudo apt install -y openssh-client ethtool iproute2 procps curl

# Install Tailscale (official repository script)
curl -fsSL https://tailscale.com/install.sh | sh
sudo systemctl enable --now tailscaled

# Optional: desktop clipboard support (X11 or Wayland)
sudo apt install -y xclip          # X11
# sudo apt install -y wl-clipboard # Wayland

# Optional: only if compiling from source
sudo apt install -y golang-go git make
```

#### Arch Linux / EndeavourOS / Manjaro (`pacman`)

```bash
# Runtime dependencies
sudo pacman -Syu --needed tailscale openssh ethtool iproute2 procps-ng curl
sudo systemctl enable --now tailscaled

# Optional: desktop clipboard support
sudo pacman -S --needed wl-clipboard # Wayland
# sudo pacman -S --needed xclip      # X11

# Optional: only if compiling from source
sudo pacman -S --needed go git make
```

#### Fedora / RHEL / Rocky / AlmaLinux (`dnf`)

```bash
# Runtime dependencies
sudo dnf install -y openssh-clients ethtool iproute procps-ng curl

# Install Tailscale (official repository script)
curl -fsSL https://tailscale.com/install.sh | sh
sudo systemctl enable --now tailscaled

# Optional: desktop clipboard support
sudo dnf install -y wl-clipboard # Wayland
# sudo dnf install -y xclip      # X11

# Optional: only if compiling from source
sudo dnf install -y golang git make
```

#### openSUSE Tumbleweed / Leap (`zypper`)

```bash
# Runtime dependencies
sudo zypper install -y tailscale openssh ethtool iproute2 procps curl
sudo systemctl enable --now tailscaled

# Optional: desktop clipboard support & build tools
sudo zypper install -y wl-clipboard # or xclip
sudo zypper install -y go git make
```

#### Alpine Linux (`apk`) — ideal for lightweight Proxmox Admin LXCs

```bash
# Runtime dependencies
apk add --no-cache tailscale openssh-client ethtool iproute2 procps curl
rc-update add tailscale default
rc-service tailscale start

# Optional: only if compiling from source
apk add --no-cache go git make
```

#### NixOS / Nix

```nix
# configuration.nix
services.tailscale.enable = true;
environment.systemPackages = with pkgs; [
  openssh
  ethtool
  iproute2
  curl
  # wl-clipboard # or xclip on desktop
];
```

```bash
# Quick temporary shell with build & runtime tools
nix-shell -p go git gnumake openssh ethtool
```

## Quick Start

```bash
# Build static Linux binary
make build

# Try with built-in demo data (no Tailscale or Proxmox required)
go run ./cmd/lazyscale --demo

# Run on any Linux host or Tailscale Gateway LXC
./bin/lazyscale

# Run from a dedicated Admin LXC targeting a Proxmox VE host
./bin/lazyscale --pve-host root@192.168.1.76

# Switch between multi-cluster / Headscale / Cloud profiles
./bin/lazyscale --profile headscale-lab

# Interactive setup wizard (saves ~/.config/lazyscale/config.yaml with 0600 permissions)
./bin/lazyscale setup

# Non-interactive CLI commands (zero ANSI escapes)
./bin/lazyscale status --pve-host root@192.168.1.76
./bin/lazyscale pve audit --pve-host root@192.168.1.76
./bin/lazyscale pve plan-lxc 104 --pve-host root@192.168.1.76
./bin/lazyscale pve plan-host --pve-host root@192.168.1.76
```

## Multi-Profile Configuration Example (`~/.config/lazyscale/config.yaml`)

```yaml
theme: auto # auto | dark | light
refresh_seconds: 5
active_profile: homelab

profiles:
  homelab:
    control_plane:
      provider: tailscale
      tailnet: "-"
      # Prefer env vars LAZYSCALE_TS_CLIENT_ID / LAZYSCALE_TS_CLIENT_SECRET
    proxmox:
      mode: remote
      ssh_host: root@192.168.1.76
      api_url: https://192.168.1.76:8006
      insecure_tls: true

  headscale-lab:
    control_plane:
      provider: headscale
      headscale_url: https://headscale.internal
      # Prefer env var LAZYSCALE_HEADSCALE_KEY
    proxmox:
      mode: local
```

## Minimal Credentials & Permissions

- **Tailscale Cloud OAuth2 Scopes (recommended over short-lived API keys):**
  - `devices:core:read`, `devices:routes`, `policy_file:read`, `policy_file:write`, `auth_keys`, `users:read`
  - Env vars: `LAZYSCALE_TS_CLIENT_ID`, `LAZYSCALE_TS_CLIENT_SECRET`, `LAZYSCALE_TS_TAILNET`
- **Headscale REST API:**
  - Env vars: `LAZYSCALE_HEADSCALE_URL`, `LAZYSCALE_HEADSCALE_KEY`
- **Proxmox VE API Token (optional alongside SSH):**
  - Minimal role for read-only inventory: `PVEAuditor` on `/`
  - Env vars: `LAZYSCALE_PVE_URL`, `LAZYSCALE_PVE_TOKEN="user@pam!lazyscale=<secret>"`, `LAZYSCALE_PVE_HOST`

## Essential Keybindings

| Key | Action |
| :--- | :--- |
| `Tab` / `Shift+Tab` / `1`-`5` | Switch focus between panels |
| `j` / `k` / `↑` / `↓` | Move selection |
| `←` / `→` or `h` / `l` or `[` / `]` | Switch detail tabs (`Summary`, `Routes/DERP`, `Sessions`, `Diagnostics`, `HuJSON`) |
| `/` | Live fuzzy filter |
| `c` / `Enter` | Connect via SSH (Peer) or `pct enter`/SSH (Proxmox Guest) |
| `p` / `n` | Live Tailscale `ping` / `netcheck` |
| `m` | Manage advertised Subnet Routes (full bridge CIDR or isolated `/32` per container) |
| `u` / `e` / `r` / `s` | Toggle up/down / Exit Node / accept-routes / `tailscale serve :8006` |
| `g` / `d` / `a` / `K` / `b` | Grant isolated Zero-Trust access (`[z]` replaces `* → *`) / Revoke / Approve routes / Auth Key / Rollback |
| `i` / `w` | LXC TUN+TS or QEMU VM setup / Proxmox host optimization (Diff + Backup) |
| `?` / `:` / `q` | Full help overlay / Command mode / Quit |
