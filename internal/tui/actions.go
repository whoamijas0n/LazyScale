package tui

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"

	"github.com/whoamijas0n/lazyscale/internal/domain"
	"github.com/whoamijas0n/lazyscale/internal/policy"
	"github.com/whoamijas0n/lazyscale/internal/tui/keymap"
	"github.com/whoamijas0n/lazyscale/internal/tui/messages"
	"github.com/whoamijas0n/lazyscale/internal/tui/modals"
	"github.com/whoamijas0n/lazyscale/internal/tui/theme"
)

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()

	// Never trap Ctrl+C — always exit cleanly restoring terminal state.
	if k == "ctrl+c" {
		return m, tea.Quit
	}

	// 1. Inline moderate confirmation has priority
	if m.inlineConfirmPrompt != "" {
		switch k {
		case "y", "Y":
			fn := m.inlineConfirmFn
			m.inlineConfirmPrompt = ""
			m.inlineConfirmFn = nil
			if fn != nil {
				return m, fn()
			}
			return m, nil
		case "esc", "n", "N":
			m.inlineConfirmPrompt = ""
			m.inlineConfirmFn = nil
			m.setStatus("Cancelled", false)
			return m, nil
		}
		return m, nil
	}

	// 2. Modal focus trap
	if m.modalKind != modals.KindNone {
		return m.handleModalKey(msg)
	}

	// 3. Live filter input mode (/)
	if m.filtering {
		switch k {
		case "esc":
			m.filtering = false
			m.filterQuery = ""
			m.clampCursors()
			return m, nil
		case "enter":
			m.filtering = false
			m.clampCursors()
			return m, nil
		case "backspace":
			if len(m.filterQuery) > 0 {
				r := []rune(m.filterQuery)
				m.filterQuery = string(r[:len(r)-1])
				m.clampCursors()
			}
			return m, nil
		default:
			if txt := msg.Key().Text; txt != "" {
				m.filterQuery += txt
				m.clampCursors()
			}
		}
		return m, nil
	}

	// 4. Command mode (:)
	if m.cmdMode {
		switch k {
		case "esc":
			m.cmdMode = false
			m.cmdInput = ""
			return m, nil
		case "enter":
			raw := strings.TrimSpace(m.cmdInput)
			m.cmdMode = false
			m.cmdInput = ""
			return m.executeCommand(raw)
		case "backspace":
			if len(m.cmdInput) > 0 {
				r := []rune(m.cmdInput)
				m.cmdInput = string(r[:len(r)-1])
			}
			return m, nil
		default:
			if txt := msg.Key().Text; txt != "" {
				m.cmdInput += txt
			}
		}
		return m, nil
	}

	// 5. Normal L0 / L1 / L2 / L3 navigation and actions
	switch k {
	case "q":
		return m, tea.Quit
	case "?":
		m.modalKind = modals.KindHelp
		return m, nil
	case ":":
		m.cmdMode = true
		m.cmdInput = ""
		return m, nil
	case "/":
		m.filtering = true
		return m, nil
	case "esc":
		if m.filterQuery != "" {
			m.filterQuery = ""
			m.clampCursors()
			m.setStatus("Filter cleared", false)
		}
		return m, nil
	case "tab":
		m.focusPanel((m.focused + 1) % 5)
		return m, nil
	case "shift+tab":
		m.focusPanel((m.focused + 4) % 5)
		return m, nil
	case "1":
		m.focusPanel(keymap.PanelHost)
		return m, nil
	case "2":
		m.focusPanel(keymap.PanelPeers)
		return m, nil
	case "3":
		m.focusPanel(keymap.PanelProxmox)
		return m, nil
	case "4":
		m.focusPanel(keymap.PanelPermissions)
		return m, nil
	case "5":
		m.focusPanel(keymap.PanelDetail)
		return m, nil
	case "j", "down":
		m.moveCursor(1)
		return m, nil
	case "k", "up":
		m.moveCursor(-1)
		return m, nil
	case "G":
		m.jumpBottom()
		return m, nil
	case "left", "h", "[":
		m.detailTab = (m.detailTab + 4) % 5
		m.detailScroll = 0
		return m, nil
	case "right", "l", "]":
		m.detailTab = (m.detailTab + 1) % 5
		m.detailScroll = 0
		return m, nil
	case "R":
		return m, m.startBusy("Refreshing Tailscale & Proxmox...", m.fetchSnapshotCmd())

	// L2 contextual actions
	case "c", "enter":
		return m.handleConnectOrPrimary()
	case "p":
		return m.triggerPing()
	case "n":
		return m.triggerNetCheck()
	case "y":
		return m.copySelectedAddress()
	case "u":
		return m.promptToggleUpDown()
	case "e":
		return m.promptToggleExitNode()
	case "r":
		return m.promptToggleAcceptRoutes()
	case "m":
		return m.openRouteManager()
	case "g":
		return m.openGrantBuilder()
	case "d":
		return m.triggerRevokeRule()
	case "a":
		return m.triggerApprovePendingRoutes()
	case "K":
		return m.triggerCreateAuthKey()
	case "b":
		return m.triggerPolicyRollback()
	case "i":
		return m.triggerGuestSetupPlan()
	case "s":
		return m.promptToggleServePVE()
	case "w":
		return m.triggerHostSetupPlan()
	}

	return m, nil
}

func (m Model) handleModalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch m.modalKind {
	case modals.KindHelp:
		if k == "esc" || k == "?" || k == "q" || k == "enter" {
			m.modalKind = modals.KindNone
		}
		return m, nil

	case modals.KindAuthKey:
		switch k {
		case "esc", "enter", "q":
			m.modalKind = modals.KindNone
			m.authKeyModal = nil
		case "y":
			if m.authKeyModal != nil {
				if err := clipboard.WriteAll(m.authKeyModal.Key); err != nil {
					m.setStatus("Clipboard unavailable (copy manually from modal)", true)
				} else {
					m.setStatus("Auth key copied to clipboard", false)
				}
			}
		}
		return m, nil

	case modals.KindDiffConfirm:
		switch k {
		case "esc", "n", "N":
			m.modalKind = modals.KindNone
			m.pendingPolicyDiff = nil
			m.pendingOpApply = nil
			m.setStatus("Cancelled — no changes applied", false)
			return m, nil
		case "j", "down":
			m.diffModal.Scroll++
			return m, nil
		case "k", "up":
			if m.diffModal.Scroll > 0 {
				m.diffModal.Scroll--
			}
			return m, nil
		case "y", "Y":
			m.modalKind = modals.KindNone
			if m.pendingPolicyDiff != nil {
				pp := m.pendingPolicyDiff
				m.pendingPolicyDiff = nil
				return m, m.startBusy("Backing up & pushing HuJSON policy...", m.applyPolicyPushCmd(pp.diff, pp.etag))
			}
			if m.pendingOpApply != nil {
				fn := m.pendingOpApply
				m.pendingOpApply = nil
				return m, m.startBusy("Applying Proxmox operation...", m.applyOpCmd(fn))
			}
		}
		return m, nil

	case modals.KindGrantBuilder:
		return m.handleGrantBuilderKey(msg)

	case modals.KindRouteManager:
		return m.handleRouteManagerKey(msg)
	}
	return m, nil
}

func (m Model) handleGrantBuilderKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "esc" {
		m.modalKind = modals.KindNone
		return m, nil
	}

	switch m.grantModal.Step {
	case 0: // Principal selection
		switch k {
		case "up":
			if m.grantModal.PrincipalIdx > 0 {
				m.grantModal.PrincipalIdx--
				m.grantModal.PrincipalInput = m.grantModal.KnownPrincipals[m.grantModal.PrincipalIdx]
			}
		case "down":
			if m.grantModal.PrincipalIdx < len(m.grantModal.KnownPrincipals)-1 {
				m.grantModal.PrincipalIdx++
				m.grantModal.PrincipalInput = m.grantModal.KnownPrincipals[m.grantModal.PrincipalIdx]
			}
		case "backspace":
			r := []rune(m.grantModal.PrincipalInput)
			if len(r) > 0 {
				m.grantModal.PrincipalInput = string(r[:len(r)-1])
			}
		case "enter":
			if strings.TrimSpace(m.grantModal.PrincipalInput) == "" {
				return m, nil
			}
			m.grantModal.Step = 1
		default:
			if txt := msg.Key().Text; txt != "" {
				m.grantModal.PrincipalInput += txt
			}
		}

	case 1: // Targets (1, many, or all)
		switch k {
		case "up", "k":
			if m.grantModal.TargetCursor > 0 {
				m.grantModal.TargetCursor--
			}
		case "down", "j":
			if m.grantModal.TargetCursor < len(m.grantModal.TargetOptions)-1 {
				m.grantModal.TargetCursor++
			}
		case "space", " ":
			if m.grantModal.TargetCursor >= 0 && m.grantModal.TargetCursor < len(m.grantModal.TargetOptions) {
				m.grantModal.AllGuestsMode = false
				m.grantModal.TargetOptions[m.grantModal.TargetCursor].Selected = !m.grantModal.TargetOptions[m.grantModal.TargetCursor].Selected
			}
		case "a":
			m.grantModal.AllGuestsMode = !m.grantModal.AllGuestsMode
		case "backspace":
			m.grantModal.Step = 0
		case "enter":
			m.grantModal.Step = 2
		}

	case 2: // Ports & Zero-Trust isolation
		switch k {
		case "up":
			if m.grantModal.PortIdx > 0 {
				m.grantModal.PortIdx--
			}
		case "down":
			if m.grantModal.PortIdx < len(m.grantModal.PortPresets)-1 {
				m.grantModal.PortIdx++
			}
		case "z", "Z":
			m.grantModal.EnforceIsolation = !m.grantModal.EnforceIsolation
		case "backspace":
			if len(m.grantModal.CustomPorts) > 0 {
				r := []rune(m.grantModal.CustomPorts)
				m.grantModal.CustomPorts = string(r[:len(r)-1])
			} else {
				m.grantModal.Step = 1
			}
		case "enter":
			spec := m.buildGrantSpec()
			m.modalKind = modals.KindNone
			return m, m.startBusy("Generating & validating HuJSON diff...", m.previewGrantDiffCmd(spec))
		default:
			if txt := msg.Key().Text; txt != "" {
				m.grantModal.CustomPorts += txt
			}
		}
	}
	return m, nil
}

func (m Model) openRouteManager() (tea.Model, tea.Cmd) {
	if m.deps.Local == nil || m.snap == nil || m.snap.Local == nil {
		m.setStatus("Local Tailscale unavailable — cannot configure advertised routes", true)
		return m, nil
	}
	selectedSet := map[string]bool{}
	var opts []modals.RouteOption
	seen := map[string]int{}

	addOpt := func(cidr, label string, selected bool) {
		cidr = strings.TrimSpace(cidr)
		if cidr == "" {
			return
		}
		if idx, exists := seen[cidr]; exists {
			if selected {
				opts[idx].Selected = true
			}
			if opts[idx].Label == "(currently advertised)" && label != "" {
				opts[idx].Label = label
			}
			return
		}
		seen[cidr] = len(opts)
		opts = append(opts, modals.RouteOption{CIDR: cidr, Label: label, Selected: selected})
	}

	for _, r := range m.snap.Local.AdvertisedRoutes {
		selectedSet[r] = true
		addOpt(r, "(currently advertised)", true)
	}
	if m.snap.HostAudit != nil {
		for _, br := range m.snap.HostAudit.Bridges {
			if br.CIDR != "" {
				addOpt(br.CIDR, fmt.Sprintf("Bridge %s (full LAN)", br.Name), selectedSet[br.CIDR])
			}
		}
	}

	focusCursor := 0
	selGuest := m.selectedGuest()
	for _, cg := range m.snap.Guests {
		ip := cg.Guest.PrimaryLANIP()
		if ip == "" || strings.Contains(ip, ":") {
			continue
		}
		cidr := ip + "/32"
		kind := "CT"
		if cg.Guest.Type == domain.GuestVM {
			kind = "VM"
		}
		addOpt(cidr, fmt.Sprintf("%s %d %s (isolated host /32)", kind, cg.Guest.VMID, cg.Guest.Name), selectedSet[cidr])
		if m.focused == keymap.PanelProxmox && selGuest != nil && selGuest.Guest.VMID == cg.Guest.VMID {
			focusCursor = seen[cidr]
		}
	}

	hasCP := m.deps.ControlPlane != nil && m.deps.ControlPlane.Configured()
	m.routeModal = modals.RouteManagerState{
		SelfHostname:    m.snap.Local.Self.HostName,
		Options:         opts,
		Cursor:          focusCursor,
		AutoApprove:     hasCP,
		HasControlPlane: hasCP,
	}
	m.modalKind = modals.KindRouteManager
	return m, nil
}

func (m Model) handleRouteManagerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if m.routeModal.AddingCustom {
		switch k {
		case "esc":
			m.routeModal.AddingCustom = false
			m.routeModal.CustomInput = ""
			m.routeModal.InputErr = ""
			return m, nil
		case "backspace":
			r := []rune(m.routeModal.CustomInput)
			if len(r) > 0 {
				m.routeModal.CustomInput = string(r[:len(r)-1])
			}
			m.routeModal.InputErr = ""
			return m, nil
		case "enter":
			cidr := strings.TrimSpace(m.routeModal.CustomInput)
			// Convenience: if user typed a bare IPv4 like 192.168.1.101, normalize to /32
			if !strings.Contains(cidr, "/") && domain.ValidateIP(cidr) == nil {
				if strings.Contains(cidr, ":") {
					cidr += "/128"
				} else {
					cidr += "/32"
				}
			}
			if err := domain.ValidateCIDR(cidr); err != nil {
				m.routeModal.InputErr = err.Error()
				return m, nil
			}
			found := false
			for i := range m.routeModal.Options {
				if m.routeModal.Options[i].CIDR == cidr {
					m.routeModal.Options[i].Selected = true
					m.routeModal.Cursor = i
					found = true
					break
				}
			}
			if !found {
				m.routeModal.Options = append(m.routeModal.Options, modals.RouteOption{
					CIDR:     cidr,
					Label:    "(custom route)",
					Selected: true,
				})
				m.routeModal.Cursor = len(m.routeModal.Options) - 1
			}
			m.routeModal.AddingCustom = false
			m.routeModal.CustomInput = ""
			m.routeModal.InputErr = ""
			return m, nil
		default:
			if txt := msg.Key().Text; txt != "" {
				m.routeModal.CustomInput += txt
				m.routeModal.InputErr = ""
			}
		}
		return m, nil
	}

	switch k {
	case "esc":
		m.modalKind = modals.KindNone
		return m, nil
	case "up", "k":
		if m.routeModal.Cursor > 0 {
			m.routeModal.Cursor--
		}
	case "down", "j":
		if m.routeModal.Cursor < len(m.routeModal.Options)-1 {
			m.routeModal.Cursor++
		}
	case "space", " ":
		if m.routeModal.Cursor >= 0 && m.routeModal.Cursor < len(m.routeModal.Options) {
			m.routeModal.Options[m.routeModal.Cursor].Selected = !m.routeModal.Options[m.routeModal.Cursor].Selected
		}
	case "+":
		m.routeModal.AddingCustom = true
		m.routeModal.CustomInput = ""
		m.routeModal.InputErr = ""
	case "x":
		for i := range m.routeModal.Options {
			m.routeModal.Options[i].Selected = false
		}
	case "a":
		if m.routeModal.HasControlPlane {
			m.routeModal.AutoApprove = !m.routeModal.AutoApprove
		}
	case "enter":
		selected := make([]string, 0)
		for _, o := range m.routeModal.Options {
			if o.Selected {
				selected = append(selected, o.CIDR)
			}
		}
		return m.confirmAdvertisedRoutes(selected, m.routeModal.AutoApprove)
	}
	return m, nil
}

func (m Model) confirmAdvertisedRoutes(routes []string, autoApprove bool) (tea.Model, tea.Cmd) {
	local := m.deps.Local
	cp := m.deps.ControlPlane
	dryRun := m.deps.DryRun
	selfID := ""
	selfHost := "local"
	var prevRoutes []string
	if m.snap != nil && m.snap.Local != nil {
		selfID = m.snap.Local.Self.ID
		selfHost = m.snap.Local.Self.HostName
		prevRoutes = m.snap.Local.AdvertisedRoutes
	}

	cmds := []string{fmt.Sprintf("tailscale set --advertise-routes=%s", strings.Join(routes, ","))}
	if autoApprove && cp != nil && cp.Configured() && selfID != "" && len(routes) > 0 {
		cmds = append(cmds, fmt.Sprintf("%s: approve routes [%s] on %s", cp.Name(), strings.Join(routes, ","), selfHost))
	}

	oldTxt := strings.Join(prevRoutes, "\n")
	newTxt := strings.Join(routes, "\n")
	if oldTxt == "" {
		oldTxt = "(none)"
	}
	if newTxt == "" {
		newTxt = "(none)"
	}
	diffTxt := policy.UnifiedDiff("advertised-routes (current)", "advertised-routes (proposed)", oldTxt, newTxt)

	plan := domain.OperationPlan{
		Title:       "Update Advertised Subnet Routes (" + selfHost + ")",
		Description: "Changes which LAN CIDRs / /32 hosts this node advertises to the tailnet",
		DryRun:      dryRun,
		TargetHost:  selfHost,
		Commands:    cmds,
		FileDiff:    diffTxt,
	}

	m.diffModal = modals.DiffConfirmState{
		Title:        plan.Title,
		Subtitle:     plan.Description,
		DiffText:     plan.FileDiff,
		Commands:     plan.Commands,
		ConfirmLabel: "Apply Advertised Routes",
	}
	if dryRun {
		m.diffModal.Warnings = []string{"--dry-run active: routes will not be modified"}
	}
	m.pendingPolicyDiff = nil
	m.pendingOpApply = func() (domain.OperationResult, error) {
		if dryRun {
			return domain.OperationResult{Applied: false, Plan: plan, Output: "Dry-run simulated"}, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := local.SetUp(ctx, domain.UpOptions{AdvertiseRoutes: routes}); err != nil {
			return domain.OperationResult{Plan: plan}, fmt.Errorf("tailscale set --advertise-routes failed: %w", err)
		}
		if autoApprove && cp != nil && cp.Configured() && selfID != "" {
			if err := cp.ApproveRoutes(ctx, selfID, routes); err != nil {
				return domain.OperationResult{Applied: true, Plan: plan}, fmt.Errorf("routes advertised locally, but control plane auto-approve failed: %w", err)
			}
		}
		return domain.OperationResult{Applied: true, Plan: plan}, nil
	}
	m.modalKind = modals.KindDiffConfirm
	return m, nil
}

func (m *Model) focusPanel(p keymap.PanelID) {
	m.focused = p
	if p != keymap.PanelDetail {
		m.lastLeftPane = p
	}
	m.detailScroll = 0
}

func (m *Model) moveCursor(delta int) {
	switch m.focused {
	case keymap.PanelPeers:
		peers := m.filteredPeers()
		m.peerCursor = clampInt(m.peerCursor+delta, 0, max(0, len(peers)-1))
	case keymap.PanelProxmox:
		guests := m.filteredGuests()
		m.guestCursor = clampInt(m.guestCursor+delta, 0, max(0, len(guests)-1))
	case keymap.PanelPermissions:
		n := 0
		if m.snap != nil && m.snap.Policy != nil {
			n = len(m.snap.Policy.Rules)
		}
		m.ruleCursor = clampInt(m.ruleCursor+delta, 0, max(0, n-1))
	case keymap.PanelDetail:
		m.detailScroll = max(0, m.detailScroll+delta)
	}
}

func (m *Model) jumpBottom() {
	switch m.focused {
	case keymap.PanelPeers:
		m.peerCursor = max(0, len(m.filteredPeers())-1)
	case keymap.PanelProxmox:
		m.guestCursor = max(0, len(m.filteredGuests())-1)
	case keymap.PanelPermissions:
		if m.snap != nil && m.snap.Policy != nil {
			m.ruleCursor = max(0, len(m.snap.Policy.Rules)-1)
		}
	}
}

func (m *Model) clampCursors() {
	m.peerCursor = clampInt(m.peerCursor, 0, max(0, len(m.filteredPeers())-1))
	m.guestCursor = clampInt(m.guestCursor, 0, max(0, len(m.filteredGuests())-1))
	if m.snap != nil && m.snap.Policy != nil {
		m.ruleCursor = clampInt(m.ruleCursor, 0, max(0, len(m.snap.Policy.Rules)-1))
	} else {
		m.ruleCursor = 0
	}
}

func (m Model) filteredPeers() []domain.Peer {
	if m.snap == nil {
		return nil
	}
	var source []domain.Peer
	if m.snap.Local != nil {
		source = m.snap.Local.Peers
	} else if len(m.snap.CPDevices) > 0 {
		source = make([]domain.Peer, 0, len(m.snap.CPDevices))
		for _, d := range m.snap.CPDevices {
			source = append(source, d.ToPeer())
		}
		sort.Slice(source, func(i, j int) bool {
			if source[i].Online != source[j].Online {
				return source[i].Online
			}
			return strings.ToLower(source[i].HostName) < strings.ToLower(source[j].HostName)
		})
	}
	if len(source) == 0 {
		return nil
	}
	if m.filterQuery == "" {
		return source
	}
	q := strings.ToLower(m.filterQuery)
	var out []domain.Peer
	for _, p := range source {
		hay := strings.ToLower(p.HostName + " " + p.DNSName + " " + p.PrimaryIP() + " " + p.UserLogin + " " + strings.Join(p.Tags, " "))
		if fuzzyContains(hay, q) {
			out = append(out, p)
		}
	}
	return out
}

func (m Model) filteredGuests() []domain.CorrelatedGuest {
	if m.snap == nil {
		return nil
	}
	if m.filterQuery == "" {
		return m.snap.Guests
	}
	q := strings.ToLower(m.filterQuery)
	var out []domain.CorrelatedGuest
	for _, g := range m.snap.Guests {
		hay := strings.ToLower(fmt.Sprintf("%d %s %s %s", g.Guest.VMID, g.Guest.Name, g.Guest.PrimaryLANIP(), g.Guest.Type))
		if fuzzyContains(hay, q) {
			out = append(out, g)
		}
	}
	return out
}

func (m Model) selectedPeer() *domain.Peer {
	peers := m.filteredPeers()
	if len(peers) == 0 || m.peerCursor < 0 || m.peerCursor >= len(peers) {
		return nil
	}
	p := peers[m.peerCursor]
	return &p
}

func (m Model) selectedGuest() *domain.CorrelatedGuest {
	guests := m.filteredGuests()
	if len(guests) == 0 || m.guestCursor < 0 || m.guestCursor >= len(guests) {
		return nil
	}
	g := guests[m.guestCursor]
	return &g
}

func (m Model) selectedRule() *domain.AccessRule {
	if m.snap == nil || m.snap.Policy == nil || len(m.snap.Policy.Rules) == 0 {
		return nil
	}
	if m.ruleCursor < 0 || m.ruleCursor >= len(m.snap.Policy.Rules) {
		return nil
	}
	r := m.snap.Policy.Rules[m.ruleCursor]
	return &r
}

func (m Model) handleConnectOrPrimary() (tea.Model, tea.Cmd) {
	switch m.focused {
	case keymap.PanelPeers:
		p := m.selectedPeer()
		if p == nil {
			m.setStatus("No peer selected", true)
			return m, nil
		}
		target := p.PrimaryIP()
		if target == "" {
			target = strings.TrimSuffix(p.DNSName, ".")
		}
		if m.deps.Config.Tailscale.SSHUser != "" {
			target = m.deps.Config.Tailscale.SSHUser + "@" + target
		}
		cmd := exec.Command("ssh", target)
		return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
			return messages.SSHFinishedMsg{Target: p.HostName, Err: err}
		})

	case keymap.PanelProxmox:
		g := m.selectedGuest()
		if g == nil {
			m.setStatus("No Proxmox guest selected", true)
			return m, nil
		}
		// Prefer direct SSH if guest has a Tailscale IP or LAN IP; otherwise pct enter for local LXC
		if g.TailscalePeer != nil && g.TailscalePeer.PrimaryIP() != "" {
			target := "root@" + g.TailscalePeer.PrimaryIP()
			return m, tea.ExecProcess(exec.Command("ssh", target), func(err error) tea.Msg {
				return messages.SSHFinishedMsg{Target: g.Guest.Name, Err: err}
			})
		}
		if g.Guest.Type == domain.GuestLXC && m.deps.Executor != nil {
			if m.deps.Executor.IsLocal() {
				c := exec.Command("pct", "enter", fmt.Sprintf("%d", g.Guest.VMID))
				return m, tea.ExecProcess(c, func(err error) tea.Msg {
					return messages.SSHFinishedMsg{Target: fmt.Sprintf("CT %d", g.Guest.VMID), Err: err}
				})
			}
			if m.deps.Config.Proxmox.SSHHost != "" {
				c := exec.Command("ssh", "-t", m.deps.Config.Proxmox.SSHHost, "pct", "enter", fmt.Sprintf("%d", g.Guest.VMID))
				return m, tea.ExecProcess(c, func(err error) tea.Msg {
					return messages.SSHFinishedMsg{Target: fmt.Sprintf("CT %d", g.Guest.VMID), Err: err}
				})
			}
		}
		if ip := g.Guest.PrimaryLANIP(); ip != "" {
			return m, tea.ExecProcess(exec.Command("ssh", "root@"+ip), func(err error) tea.Msg {
				return messages.SSHFinishedMsg{Target: g.Guest.Name, Err: err}
			})
		}
		m.setStatus("No reachable IP/shell method for "+g.Guest.Name, true)
	}
	return m, nil
}

func (m Model) triggerPing() (tea.Model, tea.Cmd) {
	if m.deps.Local == nil {
		m.setStatus("Local Tailscale unavailable", true)
		return m, nil
	}
	var target string
	if m.focused == keymap.PanelProxmox {
		if g := m.selectedGuest(); g != nil && g.TailscalePeer != nil {
			target = g.TailscalePeer.PrimaryIP()
		}
	}
	if target == "" {
		if p := m.selectedPeer(); p != nil {
			target = p.PrimaryIP()
			if target == "" {
				target = p.HostName
			}
		}
	}
	if target == "" {
		m.setStatus("Select a Tailscale peer to ping", true)
		return m, nil
	}
	local := m.deps.Local
	cmd := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := local.Ping(ctx, target, 3)
		return messages.PingDoneMsg{Target: target, Results: res, Err: err}
	}
	return m, m.startBusy("Pinging "+target+"...", cmd)
}

func (m Model) triggerNetCheck() (tea.Model, tea.Cmd) {
	if m.deps.Local == nil {
		m.setStatus("Local Tailscale unavailable", true)
		return m, nil
	}
	local := m.deps.Local
	cmd := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := local.NetCheck(ctx)
		return messages.NetCheckDoneMsg{Result: res, Err: err}
	}
	return m, m.startBusy("Running tailscale netcheck...", cmd)
}

func (m Model) copySelectedAddress() (tea.Model, tea.Cmd) {
	var val string
	switch m.focused {
	case keymap.PanelHost:
		if m.snap != nil && m.snap.Local != nil {
			val = m.snap.Local.Self.PrimaryIP()
		}
	case keymap.PanelPeers:
		if p := m.selectedPeer(); p != nil {
			val = p.PrimaryIP()
		}
	case keymap.PanelProxmox:
		if g := m.selectedGuest(); g != nil {
			if g.TailscalePeer != nil {
				val = g.TailscalePeer.PrimaryIP()
			} else {
				val = g.Guest.PrimaryLANIP()
			}
		}
	}
	if val == "" {
		m.setStatus("Nothing to copy", true)
		return m, nil
	}
	if err := clipboard.WriteAll(val); err != nil {
		m.setStatus("IP: "+val+" (no clipboard utility detected)", false)
		return m, nil
	}
	m.setStatus("Copied "+val+" to clipboard", false)
	return m, nil
}

func (m Model) promptToggleUpDown() (tea.Model, tea.Cmd) {
	if m.deps.Local == nil || m.snap == nil || m.snap.Local == nil {
		m.setStatus("Local Tailscale unavailable", true)
		return m, nil
	}
	currentlyUp := m.snap.Local.BackendState == "Running"
	local := m.deps.Local
	if currentlyUp {
		m.inlineConfirmPrompt = "Bring local Tailscale DOWN? (may drop Tailscale SSH)"
		m.inlineConfirmFn = func() tea.Cmd {
			return m.startBusy("Stopping Tailscale...", func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				err := local.SetDown(ctx)
				return messages.ActionDoneMsg{Summary: "Tailscale is now DOWN", Err: err, TriggerReload: true}
			})
		}
	} else {
		m.inlineConfirmPrompt = "Bring local Tailscale UP?"
		m.inlineConfirmFn = func() tea.Cmd {
			return m.startBusy("Starting Tailscale...", func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				err := local.SetUp(ctx, domain.UpOptions{})
				return messages.ActionDoneMsg{Summary: "Tailscale is now UP", Err: err, TriggerReload: true}
			})
		}
	}
	return m, nil
}

func (m Model) promptToggleExitNode() (tea.Model, tea.Cmd) {
	if m.deps.Local == nil {
		return m, nil
	}
	p := m.selectedPeer()
	if p == nil || !p.ExitNodeOption {
		m.setStatus("Selected peer is not an Exit Node", true)
		return m, nil
	}
	local := m.deps.Local
	target := p.PrimaryIP()
	prompt := fmt.Sprintf("Route traffic through Exit Node %s (%s)?", p.HostName, target)
	if p.ExitNodeActive {
		target = ""
		prompt = fmt.Sprintf("Disable Exit Node %s?", p.HostName)
	}
	m.inlineConfirmPrompt = prompt
	m.inlineConfirmFn = func() tea.Cmd {
		return m.startBusy("Updating Exit Node...", func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := local.SetUp(ctx, domain.UpOptions{ExitNode: &target})
			return messages.ActionDoneMsg{Summary: "Exit Node updated", Err: err, TriggerReload: true}
		})
	}
	return m, nil
}

func (m Model) promptToggleAcceptRoutes() (tea.Model, tea.Cmd) {
	if m.deps.Local == nil || m.snap == nil || m.snap.Local == nil {
		return m, nil
	}
	nextVal := !m.snap.Local.AcceptRoutes
	local := m.deps.Local
	m.inlineConfirmPrompt = fmt.Sprintf("Set --accept-routes=%v on local node?", nextVal)
	m.inlineConfirmFn = func() tea.Cmd {
		return m.startBusy("Updating accept-routes...", func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := local.SetUp(ctx, domain.UpOptions{AcceptRoutes: &nextVal})
			return messages.ActionDoneMsg{Summary: fmt.Sprintf("accept-routes=%v", nextVal), Err: err, TriggerReload: true}
		})
	}
	return m, nil
}

func (m Model) openGrantBuilder() (tea.Model, tea.Cmd) {
	if m.deps.ControlPlane == nil || !m.deps.ControlPlane.Configured() {
		m.focusPanel(keymap.PanelPermissions)
		m.detailTab = 0
		m.setStatus("Control Plane not configured — see setup guide in [4] Permissions (or run 'lazyscale setup')", true)
		return m, nil
	}
	if m.snap == nil || m.snap.Policy == nil {
		m.focusPanel(keymap.PanelPermissions)
		m.detailTab = 0
		if m.snap != nil && m.snap.ControlPlaneError != "" {
			m.setStatus("Cannot load policy: "+m.snap.ControlPlaneError, true)
		} else {
			m.setStatus("Policy not loaded yet — check [4] Permissions for details or press [R] to refresh", true)
		}
		return m, nil
	}
	principals := []string{}
	for g := range m.snap.Policy.Groups {
		principals = append(principals, g)
	}
	for _, u := range m.snap.CPUsers {
		if u.LoginName != "" {
			principals = append(principals, u.LoginName)
		}
	}
	if len(principals) == 0 {
		principals = []string{"autogroup:member"}
	}

	var targets []modals.TargetOption
	selectedGuest := m.selectedGuest()
	for _, cg := range m.snap.Guests {
		kind := "CT"
		if cg.Guest.Type == domain.GuestVM {
			kind = "VM"
		}
		targetAddr := cg.Guest.PrimaryLANIP()
		if targetAddr != "" && !strings.Contains(targetAddr, ":") && !strings.Contains(targetAddr, "/") {
			targetAddr += "/32"
		}
		if cg.TailscalePeer != nil && len(cg.TailscalePeer.Tags) > 0 {
			targetAddr = cg.TailscalePeer.Tags[0]
		} else if cg.TailscalePeer != nil && cg.TailscalePeer.PrimaryIP() != "" {
			targetAddr = cg.TailscalePeer.PrimaryIP()
		}
		if targetAddr == "" {
			continue
		}
		preSel := selectedGuest != nil && selectedGuest.Guest.VMID == cg.Guest.VMID
		targets = append(targets, modals.TargetOption{
			Label:    fmt.Sprintf("%s %d %s", kind, cg.Guest.VMID, cg.Guest.Name),
			Target:   targetAddr,
			Selected: preSel,
		})
	}
	if len(targets) == 0 && m.snap.Local != nil {
		for _, p := range m.snap.Local.Peers {
			addr := p.PrimaryIP()
			if len(p.Tags) > 0 {
				addr = p.Tags[0]
			}
			if addr != "" {
				targets = append(targets, modals.TargetOption{Label: p.HostName, Target: addr})
			}
		}
	} else if len(targets) == 0 && len(m.snap.CPDevices) > 0 {
		for _, d := range m.snap.CPDevices {
			p := d.ToPeer()
			addr := p.PrimaryIP()
			if len(p.Tags) > 0 {
				addr = p.Tags[0]
			}
			if addr != "" {
				targets = append(targets, modals.TargetOption{Label: p.HostName, Target: addr})
			}
		}
	}

	m.grantModal = modals.GrantBuilderState{
		Step:             0,
		KnownPrincipals:  principals,
		PrincipalInput:   principals[0],
		TargetOptions:    targets,
		HasOpenAllowAll:  m.snap.Policy.HasOpenAllowAll,
		EnforceIsolation: m.snap.Policy.HasOpenAllowAll,
		AdminPrincipal:   "autogroup:admin",
		PortPresets: []string{
			"* (All ports)",
			"tcp:22 (SSH)",
			"tcp:80,tcp:443 (HTTP/HTTPS)",
			"tcp:8006 (Proxmox WebUI)",
			"tcp:5432 (PostgreSQL)",
			"tcp:8096 (Jellyfin)",
		},
	}
	m.modalKind = modals.KindGrantBuilder
	return m, nil
}

func (m Model) buildGrantSpec() domain.AccessGrantSpec {
	var targets []string
	if m.grantModal.AllGuestsMode {
		targets = []string{"*"}
		if m.snap != nil && m.snap.HostAudit != nil && len(m.snap.HostAudit.Bridges) > 0 && m.snap.HostAudit.Bridges[0].CIDR != "" {
			targets = []string{m.snap.HostAudit.Bridges[0].CIDR}
		}
	} else {
		for _, opt := range m.grantModal.TargetOptions {
			if opt.Selected {
				targets = append(targets, opt.Target)
			}
		}
		if len(targets) == 0 && len(m.grantModal.TargetOptions) > 0 {
			targets = []string{m.grantModal.TargetOptions[m.grantModal.TargetCursor].Target}
		}
	}

	var ports []string
	if strings.TrimSpace(m.grantModal.CustomPorts) != "" {
		for _, p := range strings.Split(m.grantModal.CustomPorts, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				ports = append(ports, trimmed)
			}
		}
	} else if m.grantModal.PortIdx >= 0 && m.grantModal.PortIdx < len(m.grantModal.PortPresets) {
		preset := strings.SplitN(m.grantModal.PortPresets[m.grantModal.PortIdx], " ", 2)[0]
		for _, p := range strings.Split(preset, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				ports = append(ports, trimmed)
			}
		}
	}

	preferGrants := true
	if m.snap != nil && m.snap.Policy != nil && m.snap.Policy.Format == domain.PolicyACLs {
		preferGrants = false
	}

	return domain.AccessGrantSpec{
		Principals:       []string{strings.TrimSpace(m.grantModal.PrincipalInput)},
		Targets:          targets,
		Ports:            ports,
		PreferGrants:     preferGrants,
		EnforceIsolation: m.grantModal.EnforceIsolation && !m.grantModal.AllGuestsMode,
		AdminPrincipal:   m.grantModal.AdminPrincipal,
	}
}

func (m Model) previewGrantDiffCmd(spec domain.AccessGrantSpec) tea.Cmd {
	cp := m.deps.ControlPlane
	raw := m.snap.Policy.RawHuJSON
	etag := m.snap.Policy.ETag
	return func() tea.Msg {
		diff, err := policy.AddAccessRule(raw, spec)
		if err != nil {
			return messages.PolicyDiffReadyMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		validation := "Validated OK via " + cp.Name()
		if err := cp.ValidatePolicy(ctx, diff.NewRaw); err != nil {
			return messages.PolicyDiffReadyMsg{Err: fmt.Errorf("policy validation failed: %w", err)}
		}
		return messages.PolicyDiffReadyMsg{
			Title:      "Confirm HuJSON Policy Update",
			Diff:       diff,
			ETag:       etag,
			Validation: validation,
		}
	}
}

func (m Model) triggerRevokeRule() (tea.Model, tea.Cmd) {
	if m.deps.ControlPlane == nil || m.snap == nil || m.snap.Policy == nil {
		m.setStatus("No policy loaded", true)
		return m, nil
	}
	rule := m.selectedRule()
	if rule == nil {
		m.setStatus("Select a permission rule in panel [4] to revoke", true)
		return m, nil
	}
	cp := m.deps.ControlPlane
	raw := m.snap.Policy.RawHuJSON
	etag := m.snap.Policy.ETag
	ruleID := rule.ID
	return m, m.startBusy("Computing revoke diff...", func() tea.Msg {
		diff, err := policy.RemoveRule(raw, ruleID)
		if err != nil {
			return messages.PolicyDiffReadyMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := cp.ValidatePolicy(ctx, diff.NewRaw); err != nil {
			return messages.PolicyDiffReadyMsg{Err: fmt.Errorf("validation failed: %w", err)}
		}
		return messages.PolicyDiffReadyMsg{
			Title:      "Confirm Rule Revocation (" + ruleID + ")",
			Diff:       diff,
			ETag:       etag,
			Validation: "Validated OK via " + cp.Name(),
		}
	})
}

func (m Model) triggerPolicyRollback() (tea.Model, tea.Cmd) {
	if m.deps.ControlPlane == nil || m.snap == nil || m.snap.Policy == nil {
		m.setStatus("No policy loaded", true)
		return m, nil
	}
	cp := m.deps.ControlPlane
	backupDir := m.deps.Config.BackupDir
	current := m.snap.Policy.RawHuJSON
	etag := m.snap.Policy.ETag
	return m, m.startBusy("Loading latest backup...", func() tea.Msg {
		path, oldContent, err := policy.LatestBackup(backupDir)
		if err != nil {
			return messages.PolicyDiffReadyMsg{Err: err}
		}
		diff := domain.PolicyDiff{
			OldRaw:     current,
			NewRaw:     oldContent,
			Unified:    policy.UnifiedDiff("current", path, current, oldContent),
			HasChanges: current != oldContent,
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := cp.ValidatePolicy(ctx, oldContent); err != nil {
			return messages.PolicyDiffReadyMsg{Err: err}
		}
		return messages.PolicyDiffReadyMsg{
			Title:      "Rollback Policy to Backup",
			Diff:       diff,
			ETag:       etag,
			Validation: "Restoring from " + path,
		}
	})
}

func (m Model) applyPolicyPushCmd(diff domain.PolicyDiff, etag string) tea.Cmd {
	cp := m.deps.ControlPlane
	backupDir := m.deps.Config.BackupDir
	dryRun := m.deps.DryRun
	return func() tea.Msg {
		bPath, err := policy.SaveBackup(backupDir, diff.OldRaw)
		if err != nil {
			return messages.ActionDoneMsg{Err: fmt.Errorf("backup failed (push aborted): %w", err)}
		}
		if dryRun {
			return messages.ActionDoneMsg{Summary: "DRY-RUN: backup saved to " + bPath + " (push skipped)"}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := cp.SetPolicy(ctx, diff.NewRaw, etag); err != nil {
			return messages.ActionDoneMsg{Err: fmt.Errorf("policy push failed (backup safe at %s): %w", bPath, err)}
		}
		return messages.ActionDoneMsg{Summary: "Policy pushed! Backup saved to " + bPath, TriggerReload: true}
	}
}

func (m Model) triggerApprovePendingRoutes() (tea.Model, tea.Cmd) {
	if m.deps.ControlPlane == nil || m.snap == nil {
		return m, nil
	}
	for _, dev := range m.snap.CPDevices {
		if len(dev.AdvertisedRoutes) > len(dev.EnabledRoutes) {
			d := dev
			cp := m.deps.ControlPlane
			m.inlineConfirmPrompt = fmt.Sprintf("Approve routes %s on %s?", strings.Join(d.AdvertisedRoutes, ","), d.Hostname)
			m.inlineConfirmFn = func() tea.Cmd {
				return m.startBusy("Approving routes...", func() tea.Msg {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					err := cp.ApproveRoutes(ctx, d.ID, d.AdvertisedRoutes)
					return messages.ActionDoneMsg{Summary: "Approved routes on " + d.Hostname, Err: err, TriggerReload: true}
				})
			}
			return m, nil
		}
	}
	m.setStatus("No pending subnet routes to approve", false)
	return m, nil
}

func (m Model) triggerCreateAuthKey() (tea.Model, tea.Cmd) {
	if m.deps.ControlPlane == nil || !m.deps.ControlPlane.Configured() {
		m.setStatus("Control plane not configured", true)
		return m, nil
	}
	cp := m.deps.ControlPlane
	var tags []string
	if g := m.selectedGuest(); g != nil {
		prefix := "ct"
		if g.Guest.Type == domain.GuestVM {
			prefix = "vm"
		}
		tags = []string{fmt.Sprintf("tag:pve-%s-%d", prefix, g.Guest.VMID)}
	}
	return m, m.startBusy("Creating pre-authorized key...", func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		k, err := cp.CreateAuthKey(ctx, domain.AuthKeyRequest{
			Description:   "lazyscale-generated",
			Preauthorized: true,
			Ephemeral:     false,
			Tags:          tags,
			ExpirySeconds: 3600,
		})
		return messages.AuthKeyCreatedMsg{Key: k, Err: err}
	})
}

func (m Model) triggerGuestSetupPlan() (tea.Model, tea.Cmd) {
	if m.deps.Operator == nil {
		m.setStatus("Proxmox operator unavailable (no Proxmox host connection)", true)
		return m, nil
	}
	g := m.selectedGuest()
	if g == nil {
		m.setStatus("Select an LXC or VM in panel [3] first", true)
		return m, nil
	}
	op := m.deps.Operator
	dryRun := m.deps.DryRun

	if g.Guest.Type == domain.GuestVM {
		opts := domain.VMSetupOptions{
			VMID:      g.Guest.VMID,
			GuestName: g.Guest.Name,
			LANIP:     g.Guest.PrimaryLANIP(),
			UseAgent:  g.TailscalePeer == nil,
			Tags:      []string{fmt.Sprintf("tag:pve-vm-%d", g.Guest.VMID)},
		}
		return m, m.startBusy(fmt.Sprintf("Planning Tailscale setup for VM %d...", opts.VMID), func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			plan, err := op.PlanVMSetup(ctx, opts)
			if err != nil {
				return messages.OperationPlanReadyMsg{Err: err}
			}
			return messages.OperationPlanReadyMsg{
				Plan: plan,
				ApplyFn: func() (domain.OperationResult, error) {
					if dryRun {
						return domain.OperationResult{Applied: false, Plan: plan, Output: "Dry-run completed"}, nil
					}
					c2, cancel2 := context.WithTimeout(context.Background(), 2*time.Minute)
					defer cancel2()
					return op.ApplyVMSetup(c2, opts)
				},
			}
		})
	}

	opts := domain.LXCSetupOptions{
		VMID:           g.Guest.VMID,
		GuestName:      g.Guest.Name,
		PatchTUN:       !g.Guest.HasTUN,
		RestartIfPatch: !g.Guest.HasTUN,
		InstallTS:      g.TailscalePeer == nil,
		Tags:           []string{fmt.Sprintf("tag:pve-ct-%d", g.Guest.VMID)},
	}
	return m, m.startBusy(fmt.Sprintf("Planning Tailscale setup for CT %d...", opts.VMID), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		plan, err := op.PlanLXCSetup(ctx, opts)
		if err != nil {
			return messages.OperationPlanReadyMsg{Err: err}
		}
		return messages.OperationPlanReadyMsg{
			Plan: plan,
			ApplyFn: func() (domain.OperationResult, error) {
				if dryRun {
					return domain.OperationResult{Applied: false, Plan: plan, Output: "Dry-run completed"}, nil
				}
				c2, cancel2 := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel2()
				return op.ApplyLXCSetup(c2, opts)
			},
		}
	})
}

func (m Model) promptToggleServePVE() (tea.Model, tea.Cmd) {
	if m.deps.Local == nil || m.snap == nil || m.snap.Local == nil {
		m.setStatus("Local Tailscale unavailable", true)
		return m, nil
	}
	local := m.deps.Local
	dryRun := m.deps.DryRun
	if len(m.snap.Local.Serve.Entries) > 0 {
		m.inlineConfirmPrompt = "Reset local `tailscale serve` proxy rules?"
		m.inlineConfirmFn = func() tea.Cmd {
			return m.startBusy("Resetting tailscale serve...", func() tea.Msg {
				if dryRun {
					return messages.ActionDoneMsg{Summary: "DRY-RUN: would run tailscale serve reset"}
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				err := local.ResetServe(ctx)
				return messages.ActionDoneMsg{Summary: "Tailscale serve reset", Err: err, TriggerReload: true}
			})
		}
		return m, nil
	}

	target := "https+insecure://127.0.0.1:8006"
	if m.snap.HostAudit != nil && len(m.snap.HostAudit.Bridges) > 0 && m.snap.HostAudit.Bridges[0].Address != "" {
		target = fmt.Sprintf("https+insecure://%s:8006", m.snap.HostAudit.Bridges[0].Address)
	}
	m.inlineConfirmPrompt = fmt.Sprintf("Expose Proxmox WebUI over Tailscale HTTPS (%s)?", target)
	m.inlineConfirmFn = func() tea.Cmd {
		return m.startBusy("Configuring tailscale serve...", func() tea.Msg {
			if dryRun {
				return messages.ActionDoneMsg{Summary: "DRY-RUN: would run tailscale serve --bg " + target}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := local.ServePort(ctx, target, false)
			return messages.ActionDoneMsg{Summary: "Proxmox WebUI exposed via tailscale serve", Err: err, TriggerReload: true}
		})
	}
	return m, nil
}

func (m Model) triggerHostSetupPlan() (tea.Model, tea.Cmd) {
	if m.deps.Operator == nil {
		m.setStatus("Proxmox operator unavailable", true)
		return m, nil
	}
	opts := domain.HostSetupOptions{
		EnableIPForward: true,
		EnableUDPGRO:    true,
		ExposePVEWebUI:  true,
	}
	if m.snap != nil && m.snap.HostAudit != nil {
		opts.PrimaryNIC = m.snap.HostAudit.PrimaryNIC
		for _, br := range m.snap.HostAudit.Bridges {
			if br.CIDR != "" {
				opts.SubnetCIDRs = append(opts.SubnetCIDRs, br.CIDR)
			}
			if opts.PVEHostIP == "" && br.Address != "" {
				opts.PVEHostIP = br.Address
			}
		}
	}
	op := m.deps.Operator
	dryRun := m.deps.DryRun
	return m, m.startBusy("Planning Proxmox Host/Gateway network optimization...", func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		plan, err := op.PlanHostSetup(ctx, opts)
		if err != nil {
			return messages.OperationPlanReadyMsg{Err: err}
		}
		return messages.OperationPlanReadyMsg{
			Plan: plan,
			ApplyFn: func() (domain.OperationResult, error) {
				if dryRun {
					return domain.OperationResult{Applied: false, Plan: plan, Output: "Dry-run completed"}, nil
				}
				c2, cancel2 := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel2()
				return op.ApplyHostSetup(c2, opts)
			},
		}
	})
}

func (m Model) applyOpCmd(fn func() (domain.OperationResult, error)) tea.Cmd {
	return func() tea.Msg {
		res, err := fn()
		if err != nil {
			return messages.ActionDoneMsg{Err: err}
		}
		msg := res.Plan.Title + " — completed"
		if !res.Applied {
			msg = res.Plan.Title + " — dry-run simulated"
		}
		if res.BackupPath != "" {
			msg += " (backup: " + res.BackupPath + ")"
		}
		return messages.ActionDoneMsg{Summary: msg, TriggerReload: true}
	}
}

func (m Model) executeCommand(raw string) (tea.Model, tea.Cmd) {
	parts := strings.Fields(raw)
	if len(parts) == 0 {
		return m, nil
	}
	switch parts[0] {
	case "q", "quit":
		return m, tea.Quit
	case "refresh", "reload":
		return m, m.startBusy("Refreshing...", m.fetchSnapshotCmd())
	case "netcheck":
		return m.triggerNetCheck()
	case "ping":
		if len(parts) > 1 && m.deps.Local != nil {
			target := parts[1]
			local := m.deps.Local
			return m, m.startBusy("Pinging "+target+"...", func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				res, err := local.Ping(ctx, target, 3)
				return messages.PingDoneMsg{Target: target, Results: res, Err: err}
			})
		}
		return m.triggerPing()
	case "theme":
		if len(parts) > 1 {
			switch strings.ToLower(parts[1]) {
			case "dark":
				m.theme = theme.New(true, m.deps.Config.NoColor, m.deps.Config.ASCII)
				m.setStatus("Theme switched to dark", false)
			case "light":
				m.theme = theme.New(false, m.deps.Config.NoColor, m.deps.Config.ASCII)
				m.setStatus("Theme switched to light", false)
			case "nocolor":
				m.theme = theme.New(m.theme.IsDark, true, m.deps.Config.ASCII)
				m.setStatus("NO_COLOR monochrome mode enabled", false)
			}
		}
	case "help":
		m.modalKind = modals.KindHelp
	default:
		m.setStatus("Unknown command :"+parts[0], true)
	}
	return m, nil
}

func (m *Model) startBusy(label string, work tea.Cmd) tea.Cmd {
	m.busyOpID++
	opID := m.busyOpID
	m.busyLabel = label
	m.showSpinner = false
	delay := tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg {
		return messages.SpinnerDelayMsg{OpID: opID}
	})
	return tea.Batch(work, delay)
}

func (m *Model) clearBusy() {
	m.busyLabel = ""
	m.showSpinner = false
}

func (m *Model) setStatus(msg string, isErr bool) {
	m.statusMessage = msg
	m.statusIsErr = isErr
}

func (m Model) fetchSnapshotCmd() tea.Cmd {
	corr := m.deps.Correlator
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		snap, err := corr.Collect(ctx)
		return messages.SnapshotMsg{Snapshot: snap, Err: err}
	}
}

func (m Model) scheduleTick() tea.Cmd {
	interval := m.deps.Config.RefreshInterval()
	return tea.Tick(interval, func(t time.Time) tea.Msg {
		return messages.TickMsg{At: t}
	})
}

func fuzzyContains(haystack, needle string) bool {
	if strings.Contains(haystack, needle) {
		return true
	}
	ni := 0
	nr := []rune(needle)
	for _, r := range haystack {
		if r == nr[ni] {
			ni++
			if ni == len(nr) {
				return true
			}
		}
	}
	return false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
