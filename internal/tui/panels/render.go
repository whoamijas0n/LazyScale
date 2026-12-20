package panels

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/whoamijas0n/lazyscale/internal/domain"
	"github.com/whoamijas0n/lazyscale/internal/tui/theme"
)

// RenderHostPanel renders Panel [1] Local Host.
func RenderHostPanel(th theme.Theme, snap *domain.Snapshot, focused bool, width, height int) string {
	title := panelHeader(th, "[1] Local Host", focused)
	innerW := max(12, width-4)
	var lines []string
	lines = append(lines, title)

	if snap == nil || snap.Local == nil {
		lines = append(lines, th.Warning.Render(th.Sym.Warn+" Local tailscaled not detected"))
		lines = append(lines, th.TextMuted.Render("  Check daemon or use --pve-host"))
		return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
	}

	loc := snap.Local
	statusSym := th.Success.Render(th.Sym.Online + " " + loc.BackendState)
	if loc.BackendState != "Running" {
		statusSym = th.Warning.Render(th.Sym.Offline + " " + loc.BackendState)
	}
	lines = append(lines, fmt.Sprintf("%s  %s", statusSym, th.TextEmphasis.Render(truncate(loc.Self.HostName, innerW-16))))
	lines = append(lines, th.TextMuted.Render("IP: ")+th.Info.Render(loc.Self.PrimaryIP())+"  "+th.TextMuted.Render(truncate(loc.TailnetName, max(8, innerW-22))))

	routesStr := "none"
	if len(loc.AdvertisedRoutes) > 0 {
		routesStr = strings.Join(loc.AdvertisedRoutes, ",")
	}
	exitStr := "off"
	if loc.ExitNodeName != "" {
		exitStr = loc.ExitNodeName
	} else if loc.ExitNodeID != "" {
		exitStr = loc.ExitNodeID
	}
	lines = append(lines, th.TextMuted.Render("Routes: ")+truncate(routesStr, max(8, innerW-8)))
	lines = append(lines, fmt.Sprintf("%s%s  %s%d  %s%v",
		th.TextMuted.Render("Exit: "), truncate(exitStr, 12),
		th.TextMuted.Render("Sess: "), len(snap.Sessions),
		th.TextMuted.Render("AcceptR: "), loc.AcceptRoutes,
	))

	return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
}

// RenderPeersPanel renders Panel [2] Tailnet Peers.
func RenderPeersPanel(th theme.Theme, peers []domain.Peer, cursor int, filter string, focused bool, width, height int) string {
	online := 0
	for _, p := range peers {
		if p.Online {
			online++
		}
	}
	hdr := fmt.Sprintf("[2] Tailnet Peers (%d/%d)", online, len(peers))
	if filter != "" {
		hdr += " /" + filter
	}
	innerW := max(12, width-4)
	maxRows := max(1, height-3)

	var lines []string
	lines = append(lines, panelHeader(th, hdr, focused))

	if len(peers) == 0 {
		lines = append(lines, th.TextMuted.Render("  No matching peers"))
		return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
	}

	start := scrollOffset(cursor, len(peers), maxRows)
	for i := start; i < min(len(peers), start+maxRows); i++ {
		p := peers[i]
		status := th.Success.Render(th.Sym.Online)
		if !p.Online {
			status = th.TextMuted.Render(th.Sym.Offline)
		}
		routeBadge := formatPeerRoute(th, p)
		nameMax := max(8, innerW-18)
		name := truncate(p.HostName, nameMax)

		if i == cursor {
			plain := fmt.Sprintf("%s %-*s %s", th.Sym.Selected, nameMax, name, p.RouteLabel())
			lines = append(lines, th.SelectedRow.Width(innerW).Render(truncate(plain, innerW)))
		} else {
			lines = append(lines, fmt.Sprintf(" %s %-*s %s", status, nameMax, name, routeBadge))
		}
	}

	return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
}

// RenderProxmoxPanel renders Panel [3] Proxmox VMs & LXCs.
func RenderProxmoxPanel(th theme.Theme, snap *domain.Snapshot, guests []domain.CorrelatedGuest, cursor int, filter string, focused bool, width, height int) string {
	hdr := fmt.Sprintf("[3] Proxmox VMs & LXCs (%d)", len(guests))
	if filter != "" {
		hdr += " /" + filter
	}
	innerW := max(12, width-4)
	maxRows := max(1, height-3)

	var lines []string
	lines = append(lines, panelHeader(th, hdr, focused))

	if snap == nil || !snap.ProxmoxEnabled {
		lines = append(lines, th.TextMuted.Render("  Standalone Linux mode"))
		lines = append(lines, th.TextMuted.Render("  Use --pve-host to connect PVE"))
		return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
	}

	if len(guests) == 0 {
		lines = append(lines, th.TextMuted.Render("  No VMs/LXCs found"))
		return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
	}

	start := scrollOffset(cursor, len(guests), maxRows)
	for i := start; i < min(len(guests), start+maxRows); i++ {
		cg := guests[i]
		kind := "CT"
		if cg.Guest.Type == domain.GuestVM {
			kind = "VM"
		}
		covLabel := coverageBadge(th, cg.Coverage)
		nameMax := max(8, innerW-22)
		if i == cursor {
			plain := fmt.Sprintf("%s %s %d %-*s %s", th.Sym.Selected, kind, cg.Guest.VMID, nameMax, truncate(cg.Guest.Name, nameMax), coveragePlain(cg.Coverage))
			lines = append(lines, th.SelectedRow.Width(innerW).Render(truncate(plain, innerW)))
		} else {
			runSym := th.Success.Render(th.Sym.Online)
			if cg.Guest.Status != "running" {
				runSym = th.TextMuted.Render(th.Sym.Offline)
			}
			lines = append(lines, fmt.Sprintf(" %s %s %-3d %-*s %s", runSym, kind, cg.Guest.VMID, nameMax, truncate(cg.Guest.Name, nameMax), covLabel))
		}
	}

	return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
}

// RenderPermissionsPanel renders Panel [4] Permissions (ACLs / Grants).
func RenderPermissionsPanel(th theme.Theme, snap *domain.Snapshot, cursor int, focused bool, width, height int) string {
	ruleCount := 0
	if snap != nil && snap.Policy != nil {
		ruleCount = len(snap.Policy.Rules)
	}
	hdr := fmt.Sprintf("[4] Permissions (%d)", ruleCount)
	innerW := max(12, width-4)
	maxRows := max(1, height-3)

	var lines []string
	lines = append(lines, panelHeader(th, hdr, focused))

	if snap == nil || !snap.ControlPlaneConnected {
		cpName := "Control Plane"
		if snap != nil && snap.ControlPlaneName != "" {
			cpName = snap.ControlPlaneName
		}
		if snap != nil && snap.ControlPlaneConfigured {
			lines = append(lines, th.Error.Render("  "+th.Sym.Cross+" "+cpName+": auth/API error"))
			if snap.ControlPlaneError != "" {
				lines = append(lines, th.TextMuted.Render("  "+truncate(snap.ControlPlaneError, max(10, innerW-2))))
			}
			lines = append(lines, th.Info.Render("  Press [4] to inspect error"))
		} else {
			lines = append(lines, th.Warning.Render("  "+th.Sym.Warn+" "+cpName+": not configured"))
			lines = append(lines, th.TextMuted.Render("  Run: lazyscale setup"))
			lines = append(lines, th.TextMuted.Render("  Or press [4] for setup guide"))
		}
		return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
	}

	if snap.Policy == nil || len(snap.Policy.Rules) == 0 {
		if snap.Policy == nil && snap.ControlPlaneError != "" {
			lines = append(lines, th.Error.Render("  "+th.Sym.Cross+" Policy read failed"))
			lines = append(lines, th.TextMuted.Render("  Check policy_file:read scope"))
			lines = append(lines, th.Info.Render("  Press [4] for details"))
		} else {
			lines = append(lines, th.TextMuted.Render("  No policy rules parsed"))
		}
		return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
	}

	rules := snap.Policy.Rules
	if snap.Policy.HasOpenAllowAll {
		lines = append(lines, th.Warning.Render(th.Sym.Warn+" Open (*→*) active! [g] isolate"))
		maxRows = max(1, maxRows-1)
	}
	start := scrollOffset(cursor, len(rules), maxRows)
	for i := start; i < min(len(rules), start+maxRows); i++ {
		r := rules[i]
		src := strings.Join(r.Sources, ",")
		dst := strings.Join(r.Destinations, ",")
		ports := strings.Join(r.Ports, ",")
		summary := fmt.Sprintf("%s → %s (%s)", src, dst, ports)
		if i == cursor {
			lines = append(lines, th.SelectedRow.Width(innerW).Render(truncate(th.Sym.Selected+" "+summary, innerW)))
		} else {
			lines = append(lines, "  "+truncate(summary, innerW-2))
		}
	}

	return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, max(1, height-2)))
}

// RenderDetailPanel renders the right-hand contextual Detail Pane with internal tabs.
func RenderDetailPanel(
	th theme.Theme,
	snap *domain.Snapshot,
	activeLeftPanel int,
	selectedPeer *domain.Peer,
	selectedGuest *domain.CorrelatedGuest,
	selectedRule *domain.AccessRule,
	detailTab int,
	pingResults []domain.PingResult,
	netCheck *domain.NetCheckResult,
	scroll int,
	focused bool,
	width, height int,
) string {
	tabs := []string{"Summary", "Routes/DERP", "Sessions", "Diagnostics", "HuJSON"}
	var tabBar []string
	tabBar = append(tabBar, th.Accent.Render("◀"))
	for i, name := range tabs {
		if i == detailTab {
			tabBar = append(tabBar, th.TabActive.Render(name))
		} else {
			tabBar = append(tabBar, th.TabInactive.Render(name))
		}
	}
	tabBar = append(tabBar, th.Accent.Render("▶"), th.TextMuted.Render("←/→"))

	innerW := max(20, width-4)
	bodyH := max(3, height-4)

	var body []string
	switch detailTab {
	case 0:
		body = renderSummaryTab(th, snap, activeLeftPanel, selectedPeer, selectedGuest, selectedRule, innerW)
	case 1:
		body = renderRoutesTab(th, snap, selectedPeer, innerW)
	case 2:
		body = renderSessionsTab(th, snap, innerW)
	case 3:
		body = renderDiagnosticsTab(th, snap, selectedPeer, pingResults, netCheck, innerW)
	case 4:
		body = renderHuJSONTab(th, snap, innerW)
	}

	if scroll > 0 && scroll < len(body) {
		body = body[scroll:]
	}

	lines := []string{
		strings.Join(tabBar, " "),
		th.TextMuted.Render(strings.Repeat("─", innerW)),
	}
	lines = append(lines, body...)
	return th.PanelStyle(focused, width-2, height-2).Render(fitLines(lines, innerW, bodyH+2))
}

func renderSummaryTab(
	th theme.Theme,
	snap *domain.Snapshot,
	activeLeftPanel int,
	peer *domain.Peer,
	guest *domain.CorrelatedGuest,
	rule *domain.AccessRule,
	innerW int,
) []string {
	var out []string
	if snap == nil {
		return []string{th.TextMuted.Render("Loading LazyScale state...")}
	}

	switch activeLeftPanel {
	case 2: // Proxmox guest selected
		if guest != nil {
			kind := "LXC Container"
			if guest.Guest.Type == domain.GuestVM {
				kind = "QEMU VM"
			}
			out = append(out, th.TextEmphasis.Render(fmt.Sprintf("%s %d — %s", kind, guest.Guest.VMID, guest.Guest.Name)))
			out = append(out, th.TextMuted.Render(fmt.Sprintf("Node: %s  |  Mode: %s", guest.Guest.Node, snap.ProxmoxMode)))
			out = append(out, "")
			out = append(out, kv(th, "Status", statusBadge(th, guest.Guest.Status == "running", guest.Guest.Status)))
			out = append(out, kv(th, "LAN IPs", joinOrDash(guest.Guest.LANIPs)))
			out = append(out, kv(th, "Bridges", joinOrDash(guest.Guest.Bridges)))
			if guest.Guest.Type == domain.GuestLXC {
				tunStr := th.Success.Render(th.Sym.Check + " /dev/net/tun configured")
				if !guest.Guest.HasTUN {
					tunStr = th.Warning.Render(th.Sym.Warn + " /dev/net/tun MISSING (press [i] to configure)")
				}
				out = append(out, kv(th, "LXC TUN", tunStr))
				out = append(out, kv(th, "Unprivileged", fmt.Sprintf("%v", guest.Guest.Unprivileged)))
			}
			out = append(out, kv(th, "Tailscale", coverageBadge(th, guest.Coverage)))
			if guest.TailscalePeer != nil {
				out = append(out, kv(th, "TS IP / DNS", fmt.Sprintf("%s (%s)", guest.TailscalePeer.PrimaryIP(), guest.TailscalePeer.DNSName)))
				out = append(out, kv(th, "TS Route", formatPeerRoute(th, *guest.TailscalePeer)))
				out = append(out, kv(th, "TS Tags", joinOrDash(guest.TailscalePeer.Tags)))
			}
			if guest.SubnetRouter != nil {
				out = append(out, kv(th, "Subnet Router", fmt.Sprintf("%s (%s)", guest.SubnetRouter.HostName, guest.SubnetRouter.PrimaryIP())))
			}
			out = append(out, "")
			out = append(out, th.Accent.Render("Effective User Access (from Policy):"))
			if !snap.ControlPlaneConnected {
				out = append(out, th.TextMuted.Render("  Control Plane not connected — press [4] Permissions for setup guide"))
			} else if snap.Policy == nil {
				out = append(out, th.Warning.Render("  "+th.Sym.Warn+" Policy could not be read — press [4] to check API scopes"))
			} else if len(guest.EffectiveUsers) == 0 {
				out = append(out, th.TextMuted.Render("  No matching rules parsed (press [g] to grant access)"))
			} else {
				for _, u := range guest.EffectiveUsers {
					out = append(out, fmt.Sprintf("  %s %-22s ports:%-14s via %s",
						th.Success.Render(th.Sym.Check), u.Principal, strings.Join(u.Ports, ","), th.TextMuted.Render(u.Via)))
				}
			}
			return out
		}

	case 3: // Permissions rule selected
		out = append(out, th.TextEmphasis.Render("Control Plane & Permissions"))
		cpName := snap.ControlPlaneName
		if cpName == "" {
			cpName = "Tailscale Cloud / Headscale"
		}
		out = append(out, kv(th, "Provider", cpName))

		if !snap.ControlPlaneConnected || snap.Policy == nil {
			if snap.ControlPlaneConfigured && snap.ControlPlaneError != "" {
				out = append(out, kv(th, "Status", th.Error.Render(th.Sym.Cross+" Connection / scope error")))
				out = append(out, "")
				out = append(out, th.Error.Render("Error details:"))
				out = append(out, "  "+th.Error.Render(truncate(snap.ControlPlaneError, max(20, innerW-4))))
				out = append(out, "")
				out = append(out, th.Accent.Render("Troubleshooting:"))
				out = append(out, "  • Verify OAuth scopes: policy_file:read, policy_file:write, devices:core:read, devices:routes, users:read")
				out = append(out, "  • If using an API Key, ensure it has not expired (max 90 days)")
				out = append(out, "  • Re-run `lazyscale setup` or update ~/.config/lazyscale/config.yaml")
			} else {
				out = append(out, kv(th, "Status", th.Warning.Render(th.Sym.Warn+" Not configured")))
				out = append(out, "")
				out = append(out, th.TextMuted.Render("Why? Local tailscaled only controls this machine. Tailnet ACLs/Grants"))
				out = append(out, th.TextMuted.Render("and route approvals live in Tailscale Cloud API v2 or Headscale API."))
				out = append(out, "")
				out = append(out, th.Accent.Render("1) Recommended — Run interactive wizard (saves 0600 config.yaml):"))
				out = append(out, "  "+th.Info.Render("lazyscale setup"))
				out = append(out, "")
				out = append(out, th.Accent.Render("2) Tailscale Cloud OAuth2 (never expires — Admin Console):"))
				out = append(out, "  Settings → Trust credentials → OAuth → Create OAuth client")
				out = append(out, "  Minimal scopes: policy_file (R/W), devices:core (R), devices:routes (R/W), users (R)")
				out = append(out, th.TextMuted.Render("  (Skip auth_keys unless you need [K] and already define tagOwners in ACLs)"))
				out = append(out, "  "+th.Info.Render(`export LAZYSCALE_TS_CLIENT_ID="..."`))
				out = append(out, "  "+th.Info.Render(`export LAZYSCALE_TS_CLIENT_SECRET="tskey-client-..."`))
				out = append(out, "")
				out = append(out, th.Accent.Render("3) Quick Test (Tailscale API Key) or Headscale:"))
				out = append(out, "  Tailscale Admin → Settings → Keys → API access tokens:")
				out = append(out, "  "+th.Info.Render(`export LAZYSCALE_TS_API_KEY="tskey-api-..."`))
				out = append(out, "  Headscale:")
				out = append(out, "  "+th.Info.Render(`export LAZYSCALE_HEADSCALE_URL="https://..." LAZYSCALE_HEADSCALE_KEY="..."`))
			}
			out = append(out, "")
			out = append(out, th.Accent.Render("Once connected — How to assign permissions:"))
			out = append(out, "  [g] Grant access: pick User/Group → 1/Many/All CTs/VMs → Ports + [z] Isolate")
			out = append(out, "  [d] Revoke selected rule   [a] Approve subnet routes   [b] Rollback backup")
			out = append(out, "  [→] Switch to the HuJSON tab to inspect raw comments-preserved policy")
			return out
		}

		if snap.Policy != nil {
			out = append(out, kv(th, "Policy Format", string(snap.Policy.Format)))
			if snap.Policy.HasOpenAllowAll {
				out = append(out, kv(th, "Isolation", th.Warning.Render(th.Sym.Warn+" OPEN (* → *) — all users can reach entire network! Press [g] to isolate")))
			} else {
				out = append(out, kv(th, "Isolation", th.Success.Render(th.Sym.Check+" Zero-Trust (no open * → * rule)")))
			}
			out = append(out, kv(th, "ETag", truncate(snap.Policy.ETag, 32)))
			out = append(out, kv(th, "Groups / Tags", fmt.Sprintf("%d groups, %d tagOwners", len(snap.Policy.Groups), len(snap.Policy.TagOwners))))
		}
		if rule != nil {
			out = append(out, "")
			out = append(out, th.Accent.Render("Selected Rule ("+rule.ID+"):"))
			out = append(out, kv(th, "Sources", strings.Join(rule.Sources, ", ")))
			out = append(out, kv(th, "Destinations", strings.Join(rule.Destinations, ", ")))
			out = append(out, kv(th, "Ports", strings.Join(rule.Ports, ", ")))
		}
		out = append(out, "")
		out = append(out, th.Accent.Render("Pending Subnet Route Approvals:"))
		pendingFound := false
		for _, dev := range snap.CPDevices {
			pending := diffStrings(dev.AdvertisedRoutes, dev.EnabledRoutes)
			if len(pending) > 0 {
				pendingFound = true
				out = append(out, fmt.Sprintf("  %s %-20s pending: %s  (press [a] to approve)",
					th.Warning.Render(th.Sym.Warn), dev.Hostname, strings.Join(pending, ", ")))
			}
		}
		if !pendingFound {
			out = append(out, th.TextMuted.Render("  None — all advertised routes are approved"))
		}
		return out

	case 0: // Local Host
		out = append(out, th.TextEmphasis.Render("Local Node & Topology Overview"))
		out = append(out, kv(th, "Topology", string(snap.Topology)))
		if snap.Local != nil {
			out = append(out, kv(th, "Hostname", snap.Local.Self.HostName))
			out = append(out, kv(th, "MagicDNS", snap.Local.Self.DNSName))
			out = append(out, kv(th, "Tailscale IPs", joinOrDash(snap.Local.Self.TailscaleIPs)))
			out = append(out, kv(th, "Version", snap.Local.Version))
			out = append(out, kv(th, "Tailscale SSH", fmt.Sprintf("%v", snap.Local.RunSSH)))
			out = append(out, kv(th, "Accept Routes", fmt.Sprintf("%v", snap.Local.AcceptRoutes)))
			out = append(out, kv(th, "Advertised", joinOrDash(snap.Local.AdvertisedRoutes)))
			if len(snap.Local.Serve.Entries) > 0 {
				out = append(out, "")
				out = append(out, th.Accent.Render("Active Tailscale Serve / Funnel:"))
				for _, se := range snap.Local.Serve.Entries {
					funnelTag := ""
					if se.Funnel {
						funnelTag = " [FUNNEL PUBLIC]"
					}
					out = append(out, fmt.Sprintf("  %s %s %s → %s%s", th.Info.Render(th.Sym.Info), se.Protocol, se.Listen, se.Target, funnelTag))
				}
			}
		}
		if snap.HostAudit != nil {
			a := snap.HostAudit
			out = append(out, "")
			out = append(out, th.Accent.Render("Proxmox Host Network Audit ("+a.HostLabel+"):"))
			out = append(out, kv(th, "IPv4 Forward", boolBadge(th, a.IPv4Forwarding)))
			out = append(out, kv(th, "UDP GRO", boolBadge(th, a.UDPGROEnabled)+" ("+a.PrimaryNIC+")"))
			for _, br := range a.Bridges {
				out = append(out, kv(th, "Bridge "+br.Name, fmt.Sprintf("%s (%s)", br.Address, br.CIDR)))
			}
			for _, note := range a.Notes {
				out = append(out, th.TextMuted.Render("  "+th.Sym.Info+" "+note))
			}
		}
		if len(snap.Warnings) > 0 {
			out = append(out, "")
			out = append(out, th.Warning.Render("Warnings:"))
			for _, w := range snap.Warnings {
				out = append(out, "  "+th.Warning.Render(th.Sym.Warn+" "+truncate(w, innerW-4)))
			}
		}
		return out
	}

	// Default / Panel 1 (Peers): show selected Peer
	if peer != nil {
		out = append(out, th.TextEmphasis.Render(peer.HostName))
		out = append(out, th.TextMuted.Render(peer.DNSName))
		out = append(out, "")
		out = append(out, kv(th, "Status", statusBadge(th, peer.Online, boolText(peer.Online, "Online", "Offline"))))
		out = append(out, kv(th, "Tailscale IPs", joinOrDash(peer.TailscaleIPs)))
		out = append(out, kv(th, "OS", peer.OS))
		out = append(out, kv(th, "User", joinNonEmpty(peer.UserDisplayName, peer.UserLogin)))
		out = append(out, kv(th, "Tags", joinOrDash(peer.Tags)))
		out = append(out, kv(th, "Route", formatPeerRoute(th, *peer)))
		if peer.DirectAddr != "" {
			out = append(out, kv(th, "Endpoint", peer.DirectAddr))
		}
		if peer.Relay != "" {
			out = append(out, kv(th, "Home DERP", fmt.Sprintf("%s (%.1fms)", peer.Relay, peer.RelayLatencyMs)))
		}
		out = append(out, kv(th, "Traffic", fmt.Sprintf("Rx %s  |  Tx %s", humanBytes(peer.RxBytes), humanBytes(peer.TxBytes))))
		if !peer.LastHandshake.IsZero() {
			out = append(out, kv(th, "Handshake", time.Since(peer.LastHandshake).Round(time.Second).String()+" ago"))
		}
		if len(peer.PrimaryRoutes) > 0 {
			out = append(out, kv(th, "Subnet Routes", strings.Join(peer.PrimaryRoutes, ", ")))
		}
		if peer.ExitNodeOption {
			ex := "Available (press [e] to use)"
			if peer.ExitNodeActive {
				ex = th.Success.Render("ACTIVE Exit Node (press [e] to disable)")
			}
			out = append(out, kv(th, "Exit Node", ex))
		}
		out = append(out, "")
		out = append(out, th.TextMuted.Render("Actions: [c] SSH into peer  [p] Ping  [y] Copy IP"))
		return out
	}

	return []string{th.TextMuted.Render("Select an item on the left to inspect details.")}
}

func renderRoutesTab(th theme.Theme, snap *domain.Snapshot, selected *domain.Peer, innerW int) []string {
	var out []string
	out = append(out, th.TextEmphasis.Render("Peer Routes — Direct vs DERP Relay"))
	out = append(out, "")
	if snap == nil || snap.Local == nil {
		return append(out, th.TextMuted.Render("No local Tailscale data available."))
	}
	header := fmt.Sprintf("  %-18s %-15s %-14s %-18s %s", "NODE", "TAILSCALE IP", "PATH", "ENDPOINT/DERP", "RX / TX")
	out = append(out, th.TextMuted.Render(truncate(header, innerW)))
	out = append(out, th.TextMuted.Render("  "+strings.Repeat("─", max(10, innerW-4))))

	for _, p := range snap.Local.Peers {
		ep := p.DirectAddr
		if ep == "" && p.Relay != "" {
			ep = "DERP:" + p.Relay
		}
		if ep == "" {
			ep = "-"
		}
		marker := "  "
		if selected != nil && selected.ID == p.ID {
			marker = th.Accent.Render(th.Sym.Selected + " ")
		}
		line := fmt.Sprintf("%s%-18s %-15s %-14s %-18s %s / %s",
			marker,
			truncate(p.HostName, 18),
			truncate(p.PrimaryIP(), 15),
			p.RouteLabel(),
			truncate(ep, 18),
			humanBytes(p.RxBytes),
			humanBytes(p.TxBytes),
		)
		out = append(out, line)
	}
	return out
}

func renderSessionsTab(th theme.Theme, snap *domain.Snapshot, innerW int) []string {
	var out []string
	out = append(out, th.TextEmphasis.Render("Active Inbound Tailscale Sessions (100.64.0.0/10 → Local Node)"))
	out = append(out, "")
	if snap == nil || len(snap.Sessions) == 0 {
		out = append(out, th.TextMuted.Render("No active inbound TCP sessions detected from Tailscale peers."))
		out = append(out, th.TextMuted.Render("(Checked /proc/net/tcp + /localapi/v0/whois)"))
		return out
	}
	hdr := fmt.Sprintf("  %-20s %-18s %-15s %-9s %s", "USER", "SOURCE NODE", "SOURCE IP", "LOCAL PORT", "STATE")
	out = append(out, th.TextMuted.Render(truncate(hdr, innerW)))
	out = append(out, th.TextMuted.Render("  "+strings.Repeat("─", max(10, innerW-4))))
	for _, s := range snap.Sessions {
		user := s.UserLogin
		if user == "" {
			user = "unknown"
		}
		node := s.PeerHostName
		if node == "" {
			node = "-"
		}
		out = append(out, fmt.Sprintf("  %s %-18s %-18s %-15s :%-8d %s",
			th.Success.Render(th.Sym.Online),
			truncate(user, 18),
			truncate(node, 18),
			s.RemoteIP,
			s.LocalPort,
			s.State,
		))
	}
	return out
}

func renderDiagnosticsTab(
	th theme.Theme,
	snap *domain.Snapshot,
	peer *domain.Peer,
	pings []domain.PingResult,
	nc *domain.NetCheckResult,
	innerW int,
) []string {
	var out []string
	out = append(out, th.TextEmphasis.Render("Live Diagnostics — Ping & NetCheck"))
	out = append(out, th.TextMuted.Render("Press [p] to ping selected peer, [n] to run netcheck"))
	out = append(out, "")

	out = append(out, th.Accent.Render("Recent Ping Samples:"))
	if len(pings) == 0 {
		target := "(select a peer)"
		if peer != nil {
			target = peer.HostName
		}
		out = append(out, th.TextMuted.Render("  No ping samples yet for "+target))
	} else {
		var lats []float64
		maxLat := 1.0
		for _, pr := range pings {
			if pr.LatencyMs > maxLat {
				maxLat = pr.LatencyMs
			}
		}
		for _, pr := range pings {
			if pr.Err != "" {
				out = append(out, "  "+th.Error.Render(th.Sym.Cross+" "+pr.Err))
				continue
			}
			lats = append(lats, pr.LatencyMs/maxLat)
			path := th.Success.Render(th.Sym.Direct + " Direct " + pr.Endpoint)
			if pr.ViaDERP {
				path = th.Warning.Render(th.Sym.Relay + " DERP(" + pr.DERPRegion + ")")
			}
			out = append(out, fmt.Sprintf("  %s → %s  %6.1f ms  %s", pr.Target, pr.IP, pr.LatencyMs, path))
		}
		if len(lats) > 0 {
			out = append(out, "  Latency profile: "+th.Info.Render(th.RenderSparkline(lats)))
		}
	}

	out = append(out, "")
	out = append(out, th.Accent.Render("NetCheck (DERP & NAT):"))
	if nc == nil {
		out = append(out, th.TextMuted.Render("  Press [n] to probe DERP latencies and NAT capabilities"))
	} else {
		out = append(out, kv(th, "UDP / IPv4 / IPv6", fmt.Sprintf("UDP:%v  IPv4:%v  IPv6:%v", nc.UDP, nc.IPv4, nc.IPv6)))
		out = append(out, kv(th, "Preferred DERP", nc.PreferredDERP))
		if nc.GlobalV4 != "" {
			out = append(out, kv(th, "Global Endpoint", nc.GlobalV4))
		}
		if len(nc.RegionLatency) > 0 {
			type kvLat struct {
				reg string
				ms  float64
			}
			var sorted []kvLat
			for k, v := range nc.RegionLatency {
				sorted = append(sorted, kvLat{k, v})
			}
			sort.Slice(sorted, func(i, j int) bool { return sorted[i].ms < sorted[j].ms })
			limit := min(6, len(sorted))
			for _, item := range sorted[:limit] {
				barLen := max(1, min(20, int(item.ms/10)))
				out = append(out, fmt.Sprintf("  %-6s %6.1f ms  %s", item.reg, item.ms, th.Info.Render(strings.Repeat("█", barLen))))
			}
		}
	}
	_ = innerW
	return out
}

func renderHuJSONTab(th theme.Theme, snap *domain.Snapshot, innerW int) []string {
	var out []string
	out = append(out, th.TextEmphasis.Render("Tailnet Policy File (HuJSON — Comments Preserved)"))
	out = append(out, "")
	if snap == nil || snap.Policy == nil || strings.TrimSpace(snap.Policy.RawHuJSON) == "" {
		if snap != nil && snap.ControlPlaneConfigured && snap.ControlPlaneError != "" {
			out = append(out, th.Error.Render(th.Sym.Cross+" Failed to load policy: "+truncate(snap.ControlPlaneError, max(20, innerW-26))))
			out = append(out, th.TextMuted.Render("Verify policy_file:read scope and credentials (press [4] → Summary for details)."))
		} else {
			out = append(out, th.TextMuted.Render("No policy loaded yet. Run `lazyscale setup` or press [4] → Summary for setup steps."))
		}
		return out
	}
	for i, line := range strings.Split(snap.Policy.RawHuJSON, "\n") {
		num := th.TextMuted.Render(fmt.Sprintf("%3d │ ", i+1))
		styled := th.TextDefault.Render(truncate(line, max(10, innerW-7)))
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			styled = th.TextMuted.Render(truncate(line, max(10, innerW-7)))
		}
		out = append(out, num+styled)
	}
	return out
}

func panelHeader(th theme.Theme, text string, focused bool) string {
	if focused {
		return th.Accent.Render(text)
	}
	return th.TextEmphasis.Render(text)
}

func formatPeerRoute(th theme.Theme, p domain.Peer) string {
	if p.IsSelf {
		return th.Info.Render("local")
	}
	if !p.Online {
		return th.TextMuted.Render("offline")
	}
	if p.DirectAddr != "" {
		if p.RelayLatencyMs > 0 {
			return th.Success.Render(fmt.Sprintf("%s %.0fms", th.Sym.Direct, p.RelayLatencyMs))
		}
		return th.Success.Render(th.Sym.Direct + " direct")
	}
	if p.Relay != "" {
		return th.Warning.Render(th.Sym.Relay + " " + p.Relay)
	}
	return th.TextMuted.Render("idle")
}

func coverageBadge(th theme.Theme, cov domain.CoverageMode) string {
	switch cov {
	case domain.CoverageOwnNode:
		return th.Success.Render(th.Sym.Online + " TS")
	case domain.CoverageSubnetRouter:
		return th.Info.Render(th.Sym.Relay + " Subnet")
	default:
		return th.TextMuted.Render(th.Sym.Offline + " None")
	}
}

func coveragePlain(cov domain.CoverageMode) string {
	switch cov {
	case domain.CoverageOwnNode:
		return "TS"
	case domain.CoverageSubnetRouter:
		return "Subnet"
	default:
		return "None"
	}
}

func statusBadge(th theme.Theme, ok bool, label string) string {
	if ok {
		return th.Success.Render(th.Sym.Online + " " + label)
	}
	return th.TextMuted.Render(th.Sym.Offline + " " + label)
}

func boolBadge(th theme.Theme, ok bool) string {
	if ok {
		return th.Success.Render(th.Sym.Check + " enabled")
	}
	return th.Warning.Render(th.Sym.Cross + " disabled")
}

func kv(th theme.Theme, k, v string) string {
	return fmt.Sprintf("  %s %s", th.TextMuted.Width(15).Render(k+":"), v)
}

func boolText(b bool, t, f string) string {
	if b {
		return t
	}
	return f
}

func joinOrDash(s []string) string {
	if len(s) == 0 {
		return "-"
	}
	return strings.Join(s, ", ")
}

func joinNonEmpty(a, b string) string {
	if a != "" && b != "" && a != b {
		return a + " (" + b + ")"
	}
	if b != "" {
		return b
	}
	if a != "" {
		return a
	}
	return "-"
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func diffStrings(all, enabled []string) []string {
	set := map[string]struct{}{}
	for _, e := range enabled {
		set[e] = struct{}{}
	}
	var out []string
	for _, a := range all {
		if _, ok := set[a]; !ok {
			out = append(out, a)
		}
	}
	return out
}

func scrollOffset(cursor, total, maxRows int) int {
	if total <= maxRows || cursor < maxRows {
		return 0
	}
	start := cursor - maxRows + 1
	if start+maxRows > total {
		start = total - maxRows
	}
	return max(0, start)
}

func truncate(s string, maxLen int) string {
	if maxLen <= 1 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}

func fitLines(lines []string, maxW, maxH int) string {
	if len(lines) > maxH {
		lines = lines[:maxH]
	}
	_ = maxW
	return strings.Join(lines, "\n")
}
