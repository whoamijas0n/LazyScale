package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/whoamijas0n/lazyscale/internal/config"
	"github.com/whoamijas0n/lazyscale/internal/correlator"
	"github.com/whoamijas0n/lazyscale/internal/domain"
	"github.com/whoamijas0n/lazyscale/internal/tui/keymap"
	"github.com/whoamijas0n/lazyscale/internal/tui/messages"
	"github.com/whoamijas0n/lazyscale/internal/tui/modals"
	"github.com/whoamijas0n/lazyscale/internal/tui/panels"
	"github.com/whoamijas0n/lazyscale/internal/tui/theme"
)

const (
	minWidth  = 80
	minHeight = 24
	wideBreak = 100
)

// Dependencies wires domain services into the TUI without leaking HTTP/exec details into views.
type Dependencies struct {
	Config       config.Config
	Correlator   *correlator.Service
	Local        domain.LocalNodeProvider
	Proxmox      domain.ProxmoxProvider
	ControlPlane domain.ControlPlaneProvider
	Operator     domain.ProxmoxOperator
	Executor     domain.HostExecutor
	DryRun       bool
}

// Model is the root Bubble Tea v2 model for LazyScale.
type Model struct {
	deps  Dependencies
	theme theme.Theme

	width  int
	height int

	snap *domain.Snapshot

	focused      keymap.PanelID
	lastLeftPane keymap.PanelID
	detailTab    int
	detailScroll int

	peerCursor  int
	guestCursor int
	ruleCursor  int

	// Live fuzzy filter (/)
	filtering   bool
	filterQuery string

	// Command mode (:)
	cmdMode  bool
	cmdInput string

	// Inline moderate confirmation ("Press y to confirm ...")
	inlineConfirmPrompt string
	inlineConfirmFn     func() tea.Cmd

	// Modal focus trap
	modalKind         modals.Kind
	diffModal         modals.DiffConfirmState
	grantModal        modals.GrantBuilderState
	routeModal        modals.RouteManagerState
	authKeyModal      *domain.AuthKeyResult
	pendingPolicyDiff *pendingPolicyPush
	pendingOpApply    func() (domain.OperationResult, error)

	// Async feedback + 200ms delayed spinner
	spinner       spinner.Model
	busyOpID      int
	busyLabel     string
	showSpinner   bool
	statusMessage string
	statusIsErr   bool

	// Diagnostics state
	pingResults []domain.PingResult
	netCheck    *domain.NetCheckResult
}

// New creates a new LazyScale Bubble Tea v2 root model.
func New(deps Dependencies) Model {
	isDark := true
	if strings.EqualFold(deps.Config.Theme, "light") {
		isDark = false
	}
	th := theme.New(isDark, deps.Config.NoColor, deps.Config.ASCII)

	sp := spinner.New(spinner.WithSpinner(spinner.Dot))
	if !th.NoColor {
		sp.Style = th.Accent
	}

	return Model{
		deps:          deps,
		theme:         th,
		focused:       keymap.PanelPeers,
		lastLeftPane:  keymap.PanelPeers,
		spinner:       sp,
		statusMessage: "Ready",
	}
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.fetchSnapshotCmd(),
		m.scheduleTick(),
	}
	if strings.EqualFold(m.deps.Config.Theme, "auto") && !m.deps.Config.NoColor {
		cmds = append(cmds, tea.RequestBackgroundColor)
	}
	return tea.Batch(cmds...)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.BackgroundColorMsg:
		if strings.EqualFold(m.deps.Config.Theme, "auto") {
			m.theme = theme.New(msg.IsDark(), m.deps.Config.NoColor, m.deps.Config.ASCII)
			if !m.theme.NoColor {
				m.spinner.Style = m.theme.Accent
			}
		}
		return m, nil

	case spinner.TickMsg:
		if m.showSpinner {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
		return m, nil

	case messages.SpinnerDelayMsg:
		if msg.OpID == m.busyOpID && m.busyLabel != "" {
			m.showSpinner = true
			return m, m.spinner.Tick
		}
		return m, nil

	case messages.TickMsg:
		return m, tea.Batch(m.fetchSnapshotCmd(), m.scheduleTick())

	case messages.SnapshotMsg:
		m.clearBusy()
		if msg.Snapshot != nil {
			m.snap = msg.Snapshot
			m.clampCursors()
		}
		if msg.Err != nil {
			m.setStatus("Refresh warning: "+msg.Err.Error(), true)
		}
		return m, nil

	case messages.PingDoneMsg:
		m.clearBusy()
		if msg.Err != nil {
			m.setStatus("Ping failed: "+msg.Err.Error(), true)
			return m, nil
		}
		m.pingResults = msg.Results
		m.detailTab = 3 // Diagnostics tab
		m.setStatus(fmt.Sprintf("Pinged %s (%d samples)", msg.Target, len(msg.Results)), false)
		return m, nil

	case messages.NetCheckDoneMsg:
		m.clearBusy()
		if msg.Err != nil {
			m.setStatus("NetCheck failed: "+msg.Err.Error(), true)
			return m, nil
		}
		m.netCheck = msg.Result
		m.detailTab = 3
		m.setStatus("NetCheck complete — preferred DERP: "+msg.Result.PreferredDERP, false)
		return m, nil

	case messages.SSHFinishedMsg:
		if msg.Err != nil {
			m.setStatus(fmt.Sprintf("Session to %s ended: %v", msg.Target, msg.Err), true)
		} else {
			m.setStatus(fmt.Sprintf("Returned from %s", msg.Target), false)
		}
		return m, m.fetchSnapshotCmd()

	case messages.ActionDoneMsg:
		m.clearBusy()
		if msg.Err != nil {
			m.setStatus(msg.Err.Error(), true)
			return m, nil
		}
		m.setStatus(msg.Summary, false)
		if msg.TriggerReload {
			return m, m.fetchSnapshotCmd()
		}
		return m, nil

	case messages.AuthKeyCreatedMsg:
		m.clearBusy()
		if msg.Err != nil {
			m.setStatus("Auth key error: "+msg.Err.Error(), true)
			return m, nil
		}
		m.authKeyModal = msg.Key
		m.modalKind = modals.KindAuthKey
		return m, nil

	case messages.PolicyDiffReadyMsg:
		m.clearBusy()
		if msg.Err != nil {
			m.setStatus("Policy error: "+msg.Err.Error(), true)
			return m, nil
		}
		if !msg.Diff.HasChanges {
			m.setStatus("No policy changes produced", false)
			return m, nil
		}
		subtitle := "Validated against Control Plane"
		if msg.Validation != "" {
			subtitle = msg.Validation
		}
		diffCopy := msg.Diff
		etag := msg.ETag
		m.diffModal = modals.DiffConfirmState{
			Title:        msg.Title,
			Subtitle:     subtitle,
			DiffText:     msg.Diff.Unified,
			BackupNote:   m.deps.Config.BackupDir + "/policy-<timestamp>.hujson (0600)",
			ConfirmLabel: "Backup & Push HuJSON Policy",
			OnConfirm: func() {
				// handled explicitly in confirmDiffModal
				_ = diffCopy
				_ = etag
			},
		}
		// Store pending push state via closure triggered by confirm handler
		m.pendingPolicyDiff = &pendingPolicyPush{diff: diffCopy, etag: etag}
		m.pendingOpApply = nil
		m.modalKind = modals.KindDiffConfirm
		return m, nil

	case messages.OperationPlanReadyMsg:
		m.clearBusy()
		if msg.Err != nil {
			m.setStatus("Plan failed: "+msg.Err.Error(), true)
			return m, nil
		}
		m.diffModal = modals.DiffConfirmState{
			Title:           msg.Plan.Title,
			Subtitle:        msg.Plan.Description + " (" + msg.Plan.TargetHost + ")",
			DiffText:        msg.Plan.FileDiff,
			Commands:        msg.Plan.Commands,
			Warnings:        msg.Plan.Warnings,
			BackupNote:      msg.Plan.BackupPath,
			RequiresRestart: msg.Plan.RequiresRestart,
			ConfirmLabel:    "Execute on " + msg.Plan.TargetHost,
		}
		if m.deps.DryRun {
			m.diffModal.Warnings = append(m.diffModal.Warnings, "--dry-run active: confirmation will simulate without mutating state")
		}
		m.pendingPolicyDiff = nil
		m.pendingOpApply = msg.ApplyFn
		m.modalKind = modals.KindDiffConfirm
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

type pendingPolicyPush struct {
	diff domain.PolicyDiff
	etag string
}

// pending fields embedded via private state on Model (added below through methods)
// Note: Go structs cannot add fields outside declaration; we define them directly on Model below.

func (m Model) View() tea.View {
	content := m.renderContent()
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "LazyScale — Tailscale & Proxmox TUI"
	return v
}

func (m Model) renderContent() string {
	w, h := m.width, m.height
	if w == 0 || h == 0 {
		w, h = 120, 40
	}

	// Minimum terminal size gate (80x24 per /tui-design)
	if w < minWidth || h < minHeight {
		msg := fmt.Sprintf(
			"Terminal too small (%dx%d)\nMinimum supported size: %dx%d\nResize your terminal or press [q] to quit.",
			w, h, minWidth, minHeight,
		)
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.theme.Warning.Render(msg))
	}

	// Layout heights: reserve 3 lines for 1-line header + status bar + footer
	mainH := max(10, h-3)

	headerLine := m.renderHeaderBar(w)
	var body string
	if w < wideBreak {
		body = m.renderCompactLayout(w, mainH)
	} else {
		body = m.renderMultiPanelLayout(w, mainH)
	}

	statusLine := m.renderStatusBar(w)
	footerLine := keymap.RenderFooter(m.theme, m.focused, m.filtering || m.cmdMode, w)

	screen := lipgloss.JoinVertical(lipgloss.Left, headerLine, body, statusLine, footerLine)

	// Modal focus trap overlay
	if m.modalKind != modals.KindNone {
		var modalView string
		switch m.modalKind {
		case modals.KindHelp:
			modalView = modals.RenderHelp(m.theme, w, h)
		case modals.KindDiffConfirm:
			modalView = modals.RenderDiffConfirm(m.theme, m.diffModal, w, h)
		case modals.KindGrantBuilder:
			modalView = modals.RenderGrantBuilder(m.theme, m.grantModal, w, h)
		case modals.KindRouteManager:
			modalView = modals.RenderRouteManager(m.theme, m.routeModal, w, h)
		case modals.KindAuthKey:
			if m.authKeyModal != nil {
				modalView = modals.RenderAuthKey(m.theme, m.authKeyModal, w)
			}
		}
		if modalView != "" {
			return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, modalView)
		}
	}

	return screen
}

func (m Model) renderMultiPanelLayout(w, mainH int) string {
	leftW := max(34, min(46, w*36/100))
	rightW := w - leftW

	// Distribute vertical height across 4 persistent left panels
	hHost := 6
	rem := max(12, mainH-hHost)
	hPeers := rem * 38 / 100
	hPVE := rem * 34 / 100
	hPerms := rem - hPeers - hPVE

	peers := m.filteredPeers()
	guests := m.filteredGuests()

	p1 := panels.RenderHostPanel(m.theme, m.snap, m.focused == keymap.PanelHost, leftW, hHost)
	p2 := panels.RenderPeersPanel(m.theme, peers, m.peerCursor, m.filterQuery, m.focused == keymap.PanelPeers, leftW, hPeers)
	p3 := panels.RenderProxmoxPanel(m.theme, m.snap, guests, m.guestCursor, m.filterQuery, m.focused == keymap.PanelProxmox, leftW, hPVE)
	p4 := panels.RenderPermissionsPanel(m.theme, m.snap, m.ruleCursor, m.focused == keymap.PanelPermissions, leftW, hPerms)

	leftCol := lipgloss.JoinVertical(lipgloss.Left, p1, p2, p3, p4)

	rightPane := panels.RenderDetailPanel(
		m.theme,
		m.snap,
		int(m.lastLeftPane),
		m.selectedPeer(),
		m.selectedGuest(),
		m.selectedRule(),
		m.detailTab,
		m.pingResults,
		m.netCheck,
		m.detailScroll,
		m.focused == keymap.PanelDetail,
		rightW,
		mainH,
	)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftCol, rightPane)
}

func (m Model) renderCompactLayout(w, mainH int) string {
	// Stacked single-panel switcher for narrow terminals (80..99 cols) preserving selection
	labels := []string{"[1] Host", "[2] Peers", "[3] Proxmox", "[4] Perms", "[5] Detail"}
	var pills []string
	for i, lbl := range labels {
		if keymap.PanelID(i) == m.focused {
			pills = append(pills, m.theme.TabActive.Render(lbl))
		} else {
			pills = append(pills, m.theme.TabInactive.Render(lbl))
		}
	}
	header := " " + strings.Join(pills, " ")
	paneH := max(8, mainH-1)

	var pane string
	switch m.focused {
	case keymap.PanelHost:
		pane = panels.RenderHostPanel(m.theme, m.snap, true, w, paneH)
	case keymap.PanelPeers:
		pane = panels.RenderPeersPanel(m.theme, m.filteredPeers(), m.peerCursor, m.filterQuery, true, w, paneH)
	case keymap.PanelProxmox:
		pane = panels.RenderProxmoxPanel(m.theme, m.snap, m.filteredGuests(), m.guestCursor, m.filterQuery, true, w, paneH)
	case keymap.PanelPermissions:
		pane = panels.RenderPermissionsPanel(m.theme, m.snap, m.ruleCursor, true, w, paneH)
	default:
		pane = panels.RenderDetailPanel(
			m.theme, m.snap, int(m.lastLeftPane),
			m.selectedPeer(), m.selectedGuest(), m.selectedRule(),
			m.detailTab, m.pingResults, m.netCheck, m.detailScroll, true, w, paneH,
		)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, pane)
}

func (m Model) renderHeaderBar(w int) string {
	badge := m.theme.BrandBadge.Render("LazyScale")
	var parts []string
	if m.deps.Config.ActiveProfile != "" {
		parts = append(parts, m.theme.AccentAlt.Render("profile:"+m.deps.Config.ActiveProfile))
	}
	if m.snap != nil {
		if m.snap.Local != nil && m.snap.Local.TailnetName != "" {
			parts = append(parts, m.theme.HeaderMeta.Render("tailnet:")+m.theme.TextDefault.Render(m.snap.Local.TailnetName))
		}
		if m.snap.ProxmoxEnabled {
			parts = append(parts, m.theme.HeaderMeta.Render("pve:")+m.theme.Accent.Render(m.snap.ProxmoxMode))
		}
		if m.snap.ControlPlaneConnected {
			parts = append(parts, m.theme.HeaderMeta.Render("cp:")+m.theme.Success.Render(m.snap.ControlPlaneName))
		}
	}
	if m.deps.DryRun {
		parts = append(parts, m.theme.Warning.Render("[DRY-RUN]"))
	}
	_ = w
	if len(parts) == 0 {
		return " " + badge
	}
	return " " + badge + "  " + strings.Join(parts, m.theme.HeaderMeta.Render(" │ "))
}

func (m Model) renderStatusBar(w int) string {
	if m.inlineConfirmPrompt != "" {
		return " " + m.theme.Warning.Render(m.theme.Sym.Warn+" "+m.inlineConfirmPrompt+"  [y] confirm  [Esc] cancel")
	}
	if m.filtering {
		return " " + m.theme.Accent.Render("Filter /") + m.theme.TextEmphasis.Render(m.filterQuery+"_")
	}
	if m.cmdMode {
		return " " + m.theme.Accent.Render(":") + m.theme.TextEmphasis.Render(m.cmdInput+"_")
	}
	left := ""
	if m.showSpinner && m.busyLabel != "" {
		left = m.spinner.View() + " " + m.theme.Info.Render(m.busyLabel)
	} else if m.statusIsErr {
		left = m.theme.Error.Render(m.theme.Sym.Cross + " " + m.statusMessage)
	} else {
		left = m.theme.Success.Render(m.theme.Sym.Check) + " " + m.theme.TextDefault.Render(m.statusMessage)
	}

	modeTag := ""
	if m.deps.DryRun {
		modeTag = m.theme.Warning.Render("[DRY-RUN] ")
	}
	topo := ""
	if m.snap != nil {
		topo = m.theme.TextMuted.Render(fmt.Sprintf("%s  updated %s", m.snap.Topology, m.snap.Timestamp.Format("15:04:05")))
	}
	_ = w
	return " " + modeTag + left + "   " + topo
}
