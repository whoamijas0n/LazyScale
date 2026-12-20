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

## Permissions & Control Plane Setup Guide

### Why Panel `[4] Permissions` Says `Tailscale Cloud: not configured`

The local `tailscaled` daemon (`LocalAPI`) can only inspect and control **the machine it runs on** (peers, ping, local subnet routes, exit node, `serve`). By design, Tailscale does **not** allow a node to read or edit your tailnet's **Access Control Policy (ACLs / Grants)**, list tailnet users, or approve routes through LocalAPI.

To view or edit **Panel `[4] Permissions`** (`g`, `d`, `a`, `K`, `b`), LazyScale connects to your **Control Plane API** (**Tailscale Cloud API v2** or **Headscale REST API v1**).

> **Tip (Proxmox Host vs. Tailscale Gateway LXC):**
> - Running `lazyscale` directly on a **Proxmox VE host** (even without `tailscaled` installed on the hypervisor) lets you list local LXCs/VMs, correlate them with Tailscale devices/routers, and manage **Permissions** once Control Plane credentials are configured.
> - Running `lazyscale --pve-host root@<pve-ip>` from your **Tailscale Gateway / Admin LXC** additionally unlocks local `tailscaled` features: live `ping` (`p`), `netcheck` (`n`), `tailscale serve :8006` (`s`), active inbound sessions, and advertising `/32` or `/24` subnet routes (`m`).

---

### Step 1: Create Control Plane Credentials

Choose **one** of the options below:

#### Option A — Tailscale Cloud OAuth2 Client *(Recommended — never expires)*

1. Open the **[Tailscale Admin Console](https://login.tailscale.com/admin)** → **Settings** → **Trust credentials** → **Credential** → **OAuth**.
2. Select these minimal scopes:
   - **Policy File:** `Read` + `Write` (`policy_file:read`, `policy_file:write`) — required to view and edit permissions (`g`, `d`, `b`)
   - **Devices → Core:** `Read` (`devices:core:read`) — lists tailnet devices and correlates them with Proxmox guests
   - **Devices → Routes:** `Read` + `Write` (`devices:routes`) — approves advertised subnet routes (`a`, `m`)
   - **Users:** `Read` (`users:read`) — populates user logins in the Grant Builder (`g`)
   - *(Optional)* **Auth Keys:** `Write` (`auth_keys`) — only needed if you want to mint pre-auth keys with `K`. **Note:** Tailscale requires binding at least one tag defined in `tagOwners` inside your policy file before enabling `auth_keys`; skip it if you only need permissions.
3. Click **Generate client** and copy the **Client ID** and **Client Secret** (`tskey-client-...`).

#### Option B — Tailscale Personal API Key *(Fastest to test — expires up to 90 days)*

1. Open the **[Tailscale Admin Console](https://login.tailscale.com/admin)** → **Settings** → **Keys** → **API access tokens** → **Generate access token**.
2. Copy the token (`tskey-api-...`). No scope or tag configuration is required.

#### Option C — Headscale (Self-hosted)

1. On your Headscale server, generate an API key:
   ```bash
   headscale apikeys create --expiration 90d
   ```
2. Note your Headscale base URL (e.g. `https://headscale.example.com`) and the generated key.

---

### Step 2: Configure LazyScale

Pick whichever method you prefer (environment variables override `config.yaml`):

#### Method 1 — Interactive Setup Wizard *(saves `~/.config/lazyscale/config.yaml` with `0600` permissions)*

```bash
./bin/lazyscale setup
```

#### Method 2 — Environment Variables *(no credentials saved to disk)*

```bash
# Tailscale Cloud (OAuth2 — recommended)
export LAZYSCALE_TS_CLIENT_ID="k123456CNTRL"
export LAZYSCALE_TS_CLIENT_SECRET="tskey-client-..."
export LAZYSCALE_TS_TAILNET="-"   # "-" uses your default tailnet

# OR Tailscale Cloud (Personal API Key — quick test)
export LAZYSCALE_TS_API_KEY="tskey-api-..."

# OR Headscale
export LAZYSCALE_HEADSCALE_URL="https://headscale.internal"
export LAZYSCALE_HEADSCALE_KEY="..."

# Verify connectivity before opening the TUI
./bin/lazyscale status
./bin/lazyscale
```

#### Method 3 — Multi-Profile Config File (`~/.config/lazyscale/config.yaml`, `chmod 600`)

```yaml
theme: auto # auto | dark | light
refresh_seconds: 5
active_profile: homelab

profiles:
  homelab:
    control_plane:
      provider: tailscale
      tailnet: "-"
      # Either put client_id/client_secret (or api_key) here with 0600 perms,
      # or leave them blank and export LAZYSCALE_TS_CLIENT_ID / LAZYSCALE_TS_CLIENT_SECRET.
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

- **Proxmox VE API Token (optional alongside SSH):**
  - Minimal role for read-only inventory: `PVEAuditor` on `/`
  - Env vars: `LAZYSCALE_PVE_URL`, `LAZYSCALE_PVE_TOKEN="user@pam!lazyscale=<secret>"`, `LAZYSCALE_PVE_HOST`

---

### Step 3: How to Assign & Isolate Permissions in the TUI

Once connected, the header bar shows `cp:Tailscale Cloud` (or `cp:Headscale`) and Panel **`[4] Permissions`** lists your current policy rules.

1. **(Optional, for Subnet Router guests):** If a Proxmox CT/VM does **not** run Tailscale itself and is reached through your Gateway LXC, press **`m`** on your Gateway LXC to advertise either the container's single IP (`/32`, e.g. `192.168.1.104/32`) or your full bridge CIDR (e.g. `192.168.1.0/24`), and approve it with **`a`** (or check Auto-approve in `m`).
2. **Open the Grant Builder:** Select a guest in **`[3] Proxmox`** (to pre-select it) or focus **`[4] Permissions`**, then press **`g`**.
   - **Step 1 — User / Group:** Pick a known user/group with `↑`/`↓` (e.g. `alice@example.com`, `group:devs`) or type any valid principal (`user@domain`, `group:name`, `autogroup:member`) and press **`Enter`**.
   - **Step 2 — Targets (1, Many, or All):** Toggle one or more VMs/LXCs with **`Space`** (uses their Tailscale tag, Tailscale IP, or LAN `/32`), or press **`a`** for all guests/subnet, then press **`Enter`**.
   - **Step 3 — Ports & Zero-Trust Isolation:** Pick a port preset (`*`, `tcp:22`, `tcp:80,tcp:443`, `tcp:8006`, etc.) or type custom comma-separated ports.
     - **Important (`[z]` Isolate):** New tailnets ship with an open allow-all rule (`* → *`). If LazyScale detects `* → *`, **`[z]` Isolate** is enabled by default so that pushing your grant automatically narrows `* → *` to `autogroup:admin → *` — ensuring the granted user truly sees **only** the selected VM(s)/LXC(s) while admins keep full access.
3. **Review Diff, Validate & Push:** Press **`Enter`** to run remote `/acl/validate` and open the unified HuJSON diff preview (all original comments are preserved via `hujson`). Press **`y`** to save a `0600` local backup in `~/.local/state/lazyscale/backups/` and push with `ETag` optimistic locking.
4. **Revoke or Rollback anytime:**
   - Focus **`[4] Permissions`**, highlight a rule, and press **`d`** to preview a removal diff and revoke it.
   - Press **`b`** to preview and restore your most recent local policy backup.
   - Press **`→`** until the **`HuJSON`** tab to inspect the raw policy file with comments intact.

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
