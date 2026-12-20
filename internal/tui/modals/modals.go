package modals

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/whoamijas0n/lazyscale/internal/domain"
	"github.com/whoamijas0n/lazyscale/internal/tui/keymap"
	"github.com/whoamijas0n/lazyscale/internal/tui/theme"
)

// Kind identifies which modal (if any) currently holds the focus trap.
type Kind int

const (
	KindNone Kind = iota
	KindHelp
	KindDiffConfirm
	KindGrantBuilder
	KindRouteManager
	KindAuthKey
)

// DiffConfirmState holds data for severe confirmations showing a unified diff before applying.
type DiffConfirmState struct {
	Title           string
	Subtitle        string
	DiffText        string
	Commands        []string
	Warnings        []string
	BackupNote      string
	RequiresRestart bool
	Scroll          int
	ConfirmLabel    string
	OnConfirm       func()
}

// GrantBuilderState supports granting a user/group access to 1, multiple, or all Proxmox VMs/LXCs,
// including Zero-Trust isolation (replacing open * -> * rules with autogroup:admin -> *).
type GrantBuilderState struct {
	Step            int // 0=Principal, 1=Targets (multi-select), 2=Ports & Isolation
	PrincipalInput  string
	KnownPrincipals []string
	PrincipalIdx    int

	TargetOptions []TargetOption
	TargetCursor  int
	AllGuestsMode bool

	HasOpenAllowAll  bool
	EnforceIsolation bool
	AdminPrincipal   string

	PortPresets []string
	PortIdx     int
	CustomPorts string
	EditingText bool
}

// TargetOption is a selectable Proxmox VM/LXC or tag target in the grant builder.
type TargetOption struct {
	Label    string
	Target   string // tag:pve-ct-102, 192.168.1.101/32, or CIDR
	Selected bool
}

// RouteOption represents a candidate or currently advertised Subnet Route (CIDR or /32 host).
type RouteOption struct {
	CIDR     string
	Label    string
	Selected bool
}

// RouteManagerState backs the interactive Subnet Route manager modal ('m').
type RouteManagerState struct {
	SelfHostname    string
	Options         []RouteOption
	Cursor          int
	CustomInput     string
	AddingCustom    bool
	AutoApprove     bool
	HasControlPlane bool
	InputErr        string
}

// RenderHelp renders the full progressive-disclosure '?' help overlay.
func RenderHelp(th theme.Theme, width, height int) string {
	modalW := min(max(54, width-10), 86)
	var b strings.Builder
	b.WriteString(th.TextEmphasis.Render("LazyScale — Keyboard Shortcuts & Layers") + "\n")
	b.WriteString(th.TextMuted.Render(strings.Repeat("─", max(10, modalW-6))) + "\n\n")

	for _, sec := range keymap.HelpSections() {
		b.WriteString(th.Accent.Render(sec.Title) + "\n")
		for _, item := range sec.Items {
			keyCol := th.FooterKey.Width(18).Render(item.Key)
			b.WriteString("  " + keyCol + " " + th.TextDefault.Render(item.Label) + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString(th.TextMuted.Render("Press [?] or [Esc] to close"))
	content := clampLines(b.String(), max(10, height-6))
	return th.ModalStyle(modalW).Render(content)
}

// RenderDiffConfirm renders a severe confirmation modal with scrollable unified diff.
func RenderDiffConfirm(th theme.Theme, st DiffConfirmState, width, height int) string {
	modalW := min(max(60, width-8), 104)
	innerW := max(30, modalW-6)

	var b strings.Builder
	b.WriteString(th.Warning.Render(th.Sym.Warn+" "+st.Title) + "\n")
	if st.Subtitle != "" {
		b.WriteString(th.TextMuted.Render(st.Subtitle) + "\n")
	}
	b.WriteString(th.TextMuted.Render(strings.Repeat("─", innerW)) + "\n")

	if st.BackupNote != "" {
		b.WriteString(th.Info.Render(th.Sym.Info+" Backup: "+st.BackupNote) + "\n")
	}
	if st.RequiresRestart {
		b.WriteString(th.Warning.Render(th.Sym.Warn+" Requires container restart to activate /dev/net/tun") + "\n")
	}
	for _, w := range st.Warnings {
		b.WriteString(th.Warning.Render(th.Sym.Warn+" "+w) + "\n")
	}

	var bodyLines []string
	if len(st.Commands) > 0 {
		bodyLines = append(bodyLines, th.Accent.Render("Planned commands:"))
		for _, c := range st.Commands {
			bodyLines = append(bodyLines, "  $ "+c)
		}
		bodyLines = append(bodyLines, "")
	}
	if strings.TrimSpace(st.DiffText) != "" {
		bodyLines = append(bodyLines, th.Accent.Render("Unified Diff Preview:"))
		rendered := th.RenderDiff(st.DiffText)
		bodyLines = append(bodyLines, strings.Split(rendered, "\n")...)
	}

	maxBody := max(6, height-14)
	start := min(st.Scroll, max(0, len(bodyLines)-maxBody))
	end := min(len(bodyLines), start+maxBody)
	for _, line := range bodyLines[start:end] {
		b.WriteString(line + "\n")
	}
	if len(bodyLines) > maxBody {
		b.WriteString(th.TextMuted.Render(fmt.Sprintf("  (showing lines %d-%d of %d — j/k to scroll)", start+1, end, len(bodyLines))) + "\n")
	}

	b.WriteString("\n" + th.TextMuted.Render(strings.Repeat("─", innerW)) + "\n")
	confirmText := st.ConfirmLabel
	if confirmText == "" {
		confirmText = "Apply Changes"
	}
	b.WriteString(th.Success.Render("[y] "+confirmText) + "   " + th.Error.Render("[Esc/n] Cancel") + "   " + th.TextMuted.Render("[j/k] Scroll"))
	return th.ModalStyle(modalW).Render(b.String())
}

// RenderGrantBuilder renders the interactive permission grant modal (1, multiple, or all VMs/LXCs).
func RenderGrantBuilder(th theme.Theme, st GrantBuilderState, width, height int) string {
	modalW := min(max(60, width-10), 92)
	innerW := max(30, modalW-6)

	var b strings.Builder
	b.WriteString(th.TextEmphasis.Render("Grant Access to Proxmox VMs / LXCs (HuJSON Safe)") + "\n")
	steps := []string{"1. User/Group", "2. Targets (1 / Many / All)", "3. Ports"}
	var stepLine []string
	for i, s := range steps {
		if i == st.Step {
			stepLine = append(stepLine, th.TabActive.Render(s))
		} else {
			stepLine = append(stepLine, th.TabInactive.Render(s))
		}
	}
	b.WriteString(strings.Join(stepLine, " ") + "\n")
	b.WriteString(th.TextMuted.Render(strings.Repeat("─", innerW)) + "\n\n")

	switch st.Step {
	case 0:
		b.WriteString(th.Accent.Render("Select user/group (j/k) or type custom principal:") + "\n")
		b.WriteString(th.Info.Render("Principal: ") + th.TextEmphasis.Render(st.PrincipalInput+"_") + "\n\n")
		for i, p := range st.KnownPrincipals {
			prefix := "  "
			line := p
			if i == st.PrincipalIdx {
				prefix = th.Sym.Selected + " "
				line = th.SelectedRow.Render(line)
			}
			b.WriteString(prefix + line + "\n")
		}
		b.WriteString("\n" + th.TextMuted.Render("[↑/↓] pick known  [type] custom user/group  [Enter] next  [Esc] cancel"))

	case 1:
		b.WriteString(th.Accent.Render("Select 1 VM/LXC, multiple (Space), or [a] toggle ALL:") + "\n\n")
		allBox := th.Sym.Unchecked
		if st.AllGuestsMode {
			allBox = th.Sym.Checked
		}
		b.WriteString(th.Warning.Render(fmt.Sprintf("  %s [a] ALL Proxmox guests / subnet (*)", allBox)) + "\n\n")
		maxRows := max(5, height-18)
		for i, opt := range st.TargetOptions {
			if i >= maxRows {
				b.WriteString(th.TextMuted.Render(fmt.Sprintf("  ... +%d more", len(st.TargetOptions)-maxRows)) + "\n")
				break
			}
			box := th.Sym.Unchecked
			if opt.Selected || st.AllGuestsMode {
				box = th.Sym.Checked
			}
			row := fmt.Sprintf("%s %-30s %s", box, opt.Label, th.TextMuted.Render("("+opt.Target+")"))
			if i == st.TargetCursor {
				b.WriteString(th.SelectedRow.Render(th.Sym.Selected+" "+row) + "\n")
			} else {
				b.WriteString("  " + row + "\n")
			}
		}
		b.WriteString("\n" + th.TextMuted.Render("[Space] toggle target  [a] all  [Enter] next  [Backspace] back  [Esc] cancel"))

	case 2:
		b.WriteString(th.Accent.Render("Choose allowed ports (↑/↓) or type comma-separated (e.g. tcp:22,tcp:8080):") + "\n\n")
		for i, preset := range st.PortPresets {
			prefix := "  "
			if i == st.PortIdx {
				prefix = th.Sym.Selected + " "
				b.WriteString(th.SelectedRow.Render(prefix+preset) + "\n")
			} else {
				b.WriteString(prefix + preset + "\n")
			}
		}
		b.WriteString("\n" + th.Info.Render("Custom override: ") + th.TextEmphasis.Render(st.CustomPorts+"_") + "\n\n")

		isoBox := th.Sym.Unchecked
		if st.EnforceIsolation {
			isoBox = th.Sym.Checked
		}
		adminLbl := st.AdminPrincipal
		if adminLbl == "" {
			adminLbl = "autogroup:admin"
		}
		if st.HasOpenAllowAll {
			b.WriteString(th.Warning.Render(th.Sym.Warn+" Open allow-all (* → *) detected in current policy!") + "\n")
			b.WriteString(th.Accent.Render(fmt.Sprintf("  %s [z] Isolate user: replace (* → *) with (%s → *) so user ONLY sees chosen container(s)", isoBox, adminLbl)) + "\n")
		} else {
			b.WriteString(th.Success.Render(th.Sym.Check+" Zero-Trust active (no open * → * rule) — user will ONLY access selected target(s)") + "\n")
		}
		b.WriteString("\n" + th.TextMuted.Render("[z] toggle isolation  [Enter] Preview HuJSON Diff & Validate  [Esc] cancel"))
	}

	return th.ModalStyle(modalW).Render(b.String())
}

// RenderRouteManager renders the interactive Subnet Routes ('m') modal for advertising
// full bridge CIDRs or isolated /32 per-container routes directly from the TUI.
func RenderRouteManager(th theme.Theme, st RouteManagerState, width, height int) string {
	modalW := min(max(62, width-8), 96)
	innerW := max(34, modalW-6)

	var b strings.Builder
	b.WriteString(th.TextEmphasis.Render("Manage Advertised Subnet Routes — "+st.SelfHostname) + "\n")
	b.WriteString(th.TextMuted.Render("Advertise a full bridge CIDR (e.g. /24) or isolate a single container (/32)") + "\n")
	b.WriteString(th.TextMuted.Render(strings.Repeat("─", innerW)) + "\n\n")

	maxRows := max(5, height-17)
	start := 0
	if st.Cursor >= maxRows {
		start = st.Cursor - maxRows + 1
	}
	if len(st.Options) == 0 {
		b.WriteString(th.TextMuted.Render("  No routes listed yet — press [+] to add a CIDR (e.g. 192.168.1.101/32)") + "\n")
	} else {
		for i := start; i < min(len(st.Options), start+maxRows); i++ {
			opt := st.Options[i]
			box := th.Sym.Unchecked
			if opt.Selected {
				box = th.Sym.Checked
			}
			row := fmt.Sprintf("%s %-18s %s", box, opt.CIDR, opt.Label)
			if i == st.Cursor && !st.AddingCustom {
				b.WriteString(th.SelectedRow.Width(innerW).Render(th.Sym.Selected+" "+row) + "\n")
			} else {
				b.WriteString("  " + row + "\n")
			}
		}
		if len(st.Options) > maxRows {
			b.WriteString(th.TextMuted.Render(fmt.Sprintf("  (%d/%d routes — j/k to scroll)", st.Cursor+1, len(st.Options))) + "\n")
		}
	}

	b.WriteString("\n")
	if st.AddingCustom {
		b.WriteString(th.Accent.Render("Add CIDR (e.g. 192.168.1.101/32 or 10.10.0.0/24): ") + th.TextEmphasis.Render(st.CustomInput+"_") + "\n")
	} else {
		b.WriteString(th.TextMuted.Render("[+] Add custom CIDR   [x] Uncheck all") + "\n")
	}
	if st.InputErr != "" {
		b.WriteString(th.Error.Render(th.Sym.Cross+" "+st.InputErr) + "\n")
	}

	if st.HasControlPlane {
		appBox := th.Sym.Unchecked
		if st.AutoApprove {
			appBox = th.Sym.Checked
		}
		b.WriteString("\n" + th.Info.Render(fmt.Sprintf("  %s [a] Auto-approve selected routes in Control Plane", appBox)) + "\n")
	}

	b.WriteString("\n" + th.TextMuted.Render(strings.Repeat("─", innerW)) + "\n")
	if st.AddingCustom {
		b.WriteString(th.Success.Render("[Enter] Add CIDR") + "   " + th.TextMuted.Render("[Esc] Back to list"))
	} else {
		b.WriteString(th.Success.Render("[Space] Toggle") + "  " + th.Accent.Render("[+] Custom CIDR") + "  " + th.Success.Render("[Enter] Preview & Apply") + "  " + th.Error.Render("[Esc] Cancel"))
	}
	return th.ModalStyle(modalW).Render(b.String())
}

// RenderAuthKey renders a newly generated Auth Key modal.
func RenderAuthKey(th theme.Theme, key *domain.AuthKeyResult, width int) string {
	modalW := min(max(56, width-12), 84)
	var b strings.Builder
	b.WriteString(th.Success.Render(th.Sym.Check+" Pre-Auth Key Generated") + "\n\n")
	b.WriteString(th.TextMuted.Render("ID:      ") + key.ID + "\n")
	b.WriteString(th.TextMuted.Render("Expires: ") + key.Expires.Format("2006-01-02 15:04 MST") + "\n\n")
	b.WriteString(th.Accent.Render("Key (shown once):") + "\n")
	b.WriteString(lipgloss.NewStyle().Bold(true).Render(key.Key) + "\n\n")
	b.WriteString(th.TextMuted.Render("[y] Copy key to clipboard   [Esc/Enter] Close"))
	return th.ModalStyle(modalW).Render(b.String())
}

func clampLines(s string, maxLines int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= maxLines {
		return s
	}
	return strings.Join(lines[:maxLines], "\n")
}
