package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/whoamijas0n/lazyscale/internal/config"
	"github.com/whoamijas0n/lazyscale/internal/correlator"
	"github.com/whoamijas0n/lazyscale/internal/demo"
	"github.com/whoamijas0n/lazyscale/internal/domain"
	"github.com/whoamijas0n/lazyscale/internal/tui/messages"
)

func newDemoModel(t *testing.T, cfg config.Config) Model {
	t.Helper()
	ps := demo.NewProviderSet()
	corr := correlator.New(ps.Local, ps.Proxmox, ps.ControlPlane, ps.Executor)
	snap, err := corr.Collect(context.Background())
	if err != nil {
		t.Fatalf("demo collect failed: %v", err)
	}
	m := New(Dependencies{
		Config:       cfg,
		Correlator:   corr,
		Local:        ps.Local,
		Proxmox:      ps.Proxmox,
		ControlPlane: ps.ControlPlane,
		Executor:     ps.Executor,
	})
	updated, _ := m.Update(messages.SnapshotMsg{Snapshot: snap})
	return updated.(Model)
}

func TestResponsiveRenderAndThemes(t *testing.T) {
	sizes := [][2]int{
		{60, 18},  // Below minimum size gate
		{80, 24},  // Minimum supported compact mode
		{120, 40}, // Standard multi-panel
		{200, 60}, // Wide terminal
	}
	themes := []struct {
		name    string
		theme   string
		noColor bool
		ascii   bool
	}{
		{"dark", "dark", false, false},
		{"light", "light", false, false},
		{"nocolor", "dark", true, false},
		{"ascii", "dark", true, true},
	}

	for _, tc := range themes {
		for _, sz := range sizes {
			cfg := config.DefaultConfig()
			cfg.Theme = tc.theme
			cfg.NoColor = tc.noColor
			cfg.ASCII = tc.ascii

			m := newDemoModel(t, cfg)
			u, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			m = u.(Model)
			view := m.View()
			if !view.AltScreen {
				t.Fatalf("expected AltScreen=true")
			}
			if sz[0] < minWidth || sz[1] < minHeight {
				if !strings.Contains(view.Content, "Terminal too small") {
					t.Fatalf("expected resize gate at %dx%d, got:\n%s", sz[0], sz[1], view.Content)
				}
				continue
			}
			if !strings.Contains(view.Content, "tailscale-admin") && !strings.Contains(view.Content, "laptop-arch") {
				t.Fatalf("expected demo peer/host content in %s %dx%d view", tc.name, sz[0], sz[1])
			}
			if tc.noColor && strings.Contains(view.Content, "\x1b[38;") {
				t.Fatalf("expected no RGB/256 color escapes in NO_COLOR mode")
			}
		}
	}
}

func TestNavigationAndGrantModalFlow(t *testing.T) {
	m := newDemoModel(t, config.DefaultConfig())
	u, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 40})
	m = u.(Model)

	// Jump to Proxmox panel (3) and verify selection renders
	u, _ = m.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	m = u.(Model)
	view := m.View().Content
	if !strings.Contains(view, "jellyfin-ct") {
		t.Fatalf("expected jellyfin-ct in Proxmox detail view")
	}

	// Open help overlay (?) and close with Esc
	u, _ = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = u.(Model)
	if !strings.Contains(m.View().Content, "Keyboard Shortcuts") {
		t.Fatalf("expected help overlay")
	}
	u, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = u.(Model)

	// Open Grant Builder (g) and step through to HuJSON diff preview
	u, _ = m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	m = u.(Model)
	if !strings.Contains(m.View().Content, "Grant Access to Proxmox") {
		t.Fatalf("expected grant builder modal")
	}
	// Step 0 -> Step 1 -> Step 2 -> Preview
	u, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = u.(Model)
	u, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = u.(Model)
	u, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = u.(Model)
	if cmd == nil {
		t.Fatalf("expected async command to preview HuJSON diff")
	}

	// Ctrl+C must always quit cleanly
	_, quitCmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if quitCmd == nil {
		t.Fatalf("expected Ctrl+C to emit tea.Quit")
	}
}

func TestArrowKeysSwitchAllDetailTabsAndRouteManager(t *testing.T) {
	m := newDemoModel(t, config.DefaultConfig())
	u, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 40})
	m = u.(Model)

	expectedHeaders := []string{
		"Peer Routes",
		"Active Inbound Tailscale Sessions",
		"Live Diagnostics",
		"Tailnet Policy File (HuJSON",
	}
	for _, hdr := range expectedHeaders {
		u, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		m = u.(Model)
		if !strings.Contains(m.View().Content, hdr) {
			t.Fatalf("expected right-arrow tab to render %q", hdr)
		}
	}

	// Open Route Manager ('m') from Proxmox panel and preview /32 route addition
	u, _ = m.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	m = u.(Model)
	u, _ = m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	m = u.(Model)
	view := m.View().Content
	if !strings.Contains(view, "Manage Advertised Subnet Routes") || !strings.Contains(view, "/32") {
		t.Fatalf("expected Route Manager modal with /32 host routes, got:\n%s", view)
	}
	// Add custom CIDR via '+'
	u, _ = m.Update(tea.KeyPressMsg{Code: '+', Text: "+"})
	m = u.(Model)
	for _, r := range "10.10.20.0/24" {
		u, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = u.(Model)
	}
	u, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = u.(Model)
	if !strings.Contains(m.View().Content, "10.10.20.0/24") {
		t.Fatalf("expected custom route 10.10.20.0/24 added to Route Manager")
	}
	// Press Enter to open confirmation diff modal
	u, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = u.(Model)
	if !strings.Contains(m.View().Content, "tailscale set --advertise-routes=") {
		t.Fatalf("expected confirmation modal with tailscale set --advertise-routes command")
	}
}

func TestUnconfiguredAndErrorPermissionsGuidance(t *testing.T) {
	cfg := config.DefaultConfig()
	m := New(Dependencies{Config: cfg})
	u, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 42})
	m = u.(Model)

	// 1. Control Plane not configured -> pressing [g] jumps to [4] with inline setup guide
	u, _ = m.Update(messages.SnapshotMsg{Snapshot: &domain.Snapshot{
		ControlPlaneName:       "Tailscale Cloud",
		ControlPlaneConfigured: false,
		ControlPlaneConnected:  false,
	}})
	m = u.(Model)

	u, _ = m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	m = u.(Model)
	view := m.View().Content
	for _, want := range []string{"lazyscale setup", "policy_file", "LAZYSCALE_TS_API_KEY"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected unconfigured permissions guide to mention %q, got:\n%s", want, view)
		}
	}

	// 2. Control Plane configured but auth/scope error -> must show error, NOT "not configured"
	u, _ = m.Update(messages.SnapshotMsg{Snapshot: &domain.Snapshot{
		ControlPlaneName:       "Tailscale Cloud",
		ControlPlaneConfigured: true,
		ControlPlaneConnected:  false,
		ControlPlaneError:      "policy: HTTP 403 missing scope policy_file:read",
	}})
	m = u.(Model)
	view = m.View().Content
	if strings.Contains(view, "Tailscale Cloud: not configured") {
		t.Fatalf("configured control plane with error should not say 'not configured'")
	}
	if !strings.Contains(view, "403") || !strings.Contains(view, "auth/API error") {
		t.Fatalf("expected auth/API error details in view, got:\n%s", view)
	}
}
