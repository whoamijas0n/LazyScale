package keymap

import (
	"fmt"
	"strings"

	"github.com/whoamijas0n/lazyscale/internal/tui/theme"
)

// PanelID identifies one of the 5 persistent panels in LazyScale.
type PanelID int

const (
	PanelHost PanelID = iota
	PanelPeers
	PanelProxmox
	PanelPermissions
	PanelDetail
)

// Shortcut represents a single discoverable keybinding hint.
type Shortcut struct {
	Key   string
	Label string
	Layer string // L0, L1, L2, L3
}

// FooterShortcuts returns the 5-7 essential contextual shortcuts for the active panel.
func FooterShortcuts(panel PanelID, filtering bool) []Shortcut {
	if filtering {
		return []Shortcut{
			{Key: "Enter", Label: "apply", Layer: "L0"},
			{Key: "Esc", Label: "clear", Layer: "L0"},
		}
	}
	base := []Shortcut{
		{Key: "q", Label: "quit", Layer: "L0"},
		{Key: "Tab", Label: "panel", Layer: "L0"},
		{Key: "←/→", Label: "tabs", Layer: "L0"},
	}
	switch panel {
	case PanelHost:
		return append(base,
			Shortcut{Key: "m", Label: "routes", Layer: "L2"},
			Shortcut{Key: "u", Label: "up/down", Layer: "L2"},
			Shortcut{Key: "s", Label: "serve:8006", Layer: "L2"},
			Shortcut{Key: "n", Label: "netcheck", Layer: "L2"},
			Shortcut{Key: "w", Label: "setup", Layer: "L2"},
			Shortcut{Key: "?", Label: "help", Layer: "L1"},
		)
	case PanelPeers:
		return append(base,
			Shortcut{Key: "/", Label: "filter", Layer: "L1"},
			Shortcut{Key: "c", Label: "ssh", Layer: "L2"},
			Shortcut{Key: "p", Label: "ping", Layer: "L2"},
			Shortcut{Key: "e", Label: "exit-node", Layer: "L2"},
			Shortcut{Key: "y", Label: "copy-ip", Layer: "L2"},
			Shortcut{Key: "?", Label: "help", Layer: "L1"},
		)
	case PanelProxmox:
		return append(base,
			Shortcut{Key: "/", Label: "filter", Layer: "L1"},
			Shortcut{Key: "c", Label: "shell/ssh", Layer: "L2"},
			Shortcut{Key: "m", Label: "route /32", Layer: "L2"},
			Shortcut{Key: "i", Label: "setup-ts", Layer: "L2"},
			Shortcut{Key: "g", Label: "grant", Layer: "L2"},
			Shortcut{Key: "?", Label: "help", Layer: "L1"},
		)
	case PanelPermissions:
		return append(base,
			Shortcut{Key: "g", Label: "grant", Layer: "L2"},
			Shortcut{Key: "d", Label: "revoke", Layer: "L2"},
			Shortcut{Key: "a", Label: "approve-route", Layer: "L2"},
			Shortcut{Key: "K", Label: "auth-key", Layer: "L2"},
			Shortcut{Key: "b", Label: "rollback", Layer: "L2"},
			Shortcut{Key: "?", Label: "help", Layer: "L1"},
		)
	default:
		return append(base,
			Shortcut{Key: "[/]", Label: "tabs", Layer: "L1"},
			Shortcut{Key: "j/k", Label: "scroll", Layer: "L1"},
			Shortcut{Key: "R", Label: "refresh", Layer: "L2"},
			Shortcut{Key: "?", Label: "help", Layer: "L1"},
		)
	}
}

// RenderFooter formats contextual shortcuts per /tui-design footer conventions.
func RenderFooter(th theme.Theme, panel PanelID, filtering bool, width int) string {
	items := FooterShortcuts(panel, filtering)
	parts := make([]string, 0, len(items))
	for _, sc := range items {
		parts = append(parts, fmt.Sprintf("%s%s", th.FooterKey.Render("["+sc.Key+"]"), th.FooterLabel.Render(sc.Label)))
	}
	line := " " + strings.Join(parts, "  ")
	if width > 0 && len(line) > width*2 {
		// Safety guard on very narrow widths
		return line
	}
	return line
}

// HelpSections returns the full progressive-disclosure overlay content for '?'.
func HelpSections() []struct {
	Title string
	Items []Shortcut
} {
	return []struct {
		Title string
		Items []Shortcut
	}{
		{
			Title: "L0 — Universal Navigation",
			Items: []Shortcut{
				{Key: "↑/↓", Label: "Move selection up / down"},
				{Key: "Tab / Shift+Tab", Label: "Cycle focus between panels"},
				{Key: "Enter", Label: "Select / primary action"},
				{Key: "Esc", Label: "Close modal / clear filter / cancel"},
				{Key: "q", Label: "Quit LazyScale"},
			},
		},
		{
			Title: "L1 — Vim Motions & Views",
			Items: []Shortcut{
				{Key: "j / k", Label: "Move down / up"},
				{Key: "← / → or h / l", Label: "Switch detail tabs (Summary / Routes / Sessions / Diagnostics / HuJSON)"},
				{Key: "g / G", Label: "Jump to top / bottom"},
				{Key: "1 / 2 / 3 / 4 / 5", Label: "Jump directly to Host / Peers / Proxmox / Permissions / Detail"},
				{Key: "/", Label: "Live fuzzy filter in current list"},
				{Key: "?", Label: "Toggle this help overlay"},
			},
		},
		{
			Title: "L2 — Tailscale & Proxmox Actions",
			Items: []Shortcut{
				{Key: "c", Label: "Connect via SSH (Peer) or pct/SSH shell (PVE Guest)"},
				{Key: "p", Label: "Live Tailscale ping to selected peer"},
				{Key: "n", Label: "Run Tailscale netcheck (DERP latencies & NAT)"},
				{Key: "u", Label: "Toggle Tailscale up / down (inline confirmation)"},
				{Key: "e", Label: "Set / clear selected peer as Exit Node"},
				{Key: "m", Label: "Manage advertised Subnet Routes (CIDR or /32 per container)"},
				{Key: "r", Label: "Toggle accept-routes on local host"},
				{Key: "y", Label: "Copy primary IP / MagicDNS to clipboard"},
				{Key: "s", Label: "Expose / reset Proxmox WebUI (:8006) via tailscale serve"},
				{Key: "i", Label: "Install/configure Tailscale on selected Proxmox LXC/VM (wizard + diff)"},
				{Key: "w", Label: "Run Proxmox Host/Gateway setup wizard (UDP GRO, Subnet Router, Serve :8006)"},
				{Key: "g / d", Label: "Grant isolated access (Zero-Trust) / revoke rule for 1, many, or all VMs/LXCs"},
				{Key: "a / K / b", Label: "Approve pending subnet routes / Create Auth Key / Rollback policy backup"},
				{Key: "R", Label: "Force immediate data refresh"},
			},
		},
		{
			Title: "L3 — Command Mode",
			Items: []Shortcut{
				{Key: ":", Label: "Open command bar (:refresh, :netcheck, :ping <host>, :serve, :theme dark|light)"},
			},
		},
	}
}
