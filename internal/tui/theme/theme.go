package theme

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// Symbols provides status and navigation glyphs with Unicode default and ASCII fallback.
type Symbols struct {
	Online    string
	Offline   string
	Relay     string
	Direct    string
	Selected  string
	Check     string
	Cross     string
	Warn      string
	Info      string
	Checked   string
	Unchecked string
	Spark     []string
}

// Theme defines all semantic color tokens and styles per /tui-design.
// Widgets must NEVER hardcode hex values; always read from Theme.
type Theme struct {
	IsDark  bool
	NoColor bool
	ASCII   bool
	Sym     Symbols

	// Semantic color slots
	FgDefault       color.Color
	FgMuted         color.Color
	FgEmphasis      color.Color
	BgBase          color.Color
	BgSurface       color.Color
	BgOverlay       color.Color
	BgSelection     color.Color
	AccentPrimary   color.Color
	AccentSecondary color.Color
	StatusSuccess   color.Color
	StatusWarning   color.Color
	StatusError     color.Color
	StatusInfo      color.Color

	// Pre-composed semantic text styles
	TextDefault  lipgloss.Style
	TextMuted    lipgloss.Style
	TextEmphasis lipgloss.Style
	Accent       lipgloss.Style
	AccentAlt    lipgloss.Style
	Success      lipgloss.Style
	Warning      lipgloss.Style
	Error        lipgloss.Style
	Info         lipgloss.Style
	SelectedRow  lipgloss.Style
	TabActive    lipgloss.Style
	TabInactive  lipgloss.Style
	FooterKey    lipgloss.Style
	FooterLabel  lipgloss.Style
	DiffAdd      lipgloss.Style
	DiffRemove   lipgloss.Style
	DiffHeader   lipgloss.Style
	BrandBadge   lipgloss.Style
	HeaderMeta   lipgloss.Style
}

// New builds a semantic Theme for dark/light terminals, respecting NO_COLOR and ASCII fallback.
func New(isDark, noColor, ascii bool) Theme {
	sym := Symbols{
		Online:    "●",
		Offline:   "○",
		Relay:     "◐",
		Direct:    "⚡",
		Selected:  "▸",
		Check:     "✓",
		Cross:     "✗",
		Warn:      "⚠",
		Info:      "ℹ",
		Checked:   "☑",
		Unchecked: "☐",
		Spark:     []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"},
	}
	if ascii {
		sym = Symbols{
			Online:    "*",
			Offline:   "o",
			Relay:     "~",
			Direct:    "+",
			Selected:  ">",
			Check:     "OK",
			Cross:     "NO",
			Warn:      "!",
			Info:      "i",
			Checked:   "[x]",
			Unchecked: "[ ]",
			Spark:     []string{".", "_", "-", "=", "+", "*", "#", "@"},
		}
	}

	t := Theme{
		IsDark:  isDark,
		NoColor: noColor,
		ASCII:   ascii,
		Sym:     sym,
	}

	if noColor {
		t.TextDefault = lipgloss.NewStyle()
		t.TextMuted = lipgloss.NewStyle().Faint(true)
		t.TextEmphasis = lipgloss.NewStyle().Bold(true)
		t.Accent = lipgloss.NewStyle().Bold(true).Underline(true)
		t.AccentAlt = lipgloss.NewStyle().Bold(true)
		t.Success = lipgloss.NewStyle().Bold(true)
		t.Warning = lipgloss.NewStyle().Bold(true)
		t.Error = lipgloss.NewStyle().Bold(true).Reverse(true)
		t.Info = lipgloss.NewStyle().Italic(true)
		t.SelectedRow = lipgloss.NewStyle().Reverse(true).Bold(true)
		t.TabActive = lipgloss.NewStyle().Reverse(true).Bold(true).Padding(0, 1)
		t.TabInactive = lipgloss.NewStyle().Faint(true).Padding(0, 1)
		t.FooterKey = lipgloss.NewStyle().Bold(true)
		t.FooterLabel = lipgloss.NewStyle().Faint(true)
		t.DiffAdd = lipgloss.NewStyle().Bold(true)
		t.DiffRemove = lipgloss.NewStyle().Faint(true)
		t.DiffHeader = lipgloss.NewStyle().Underline(true).Bold(true)
		t.BrandBadge = lipgloss.NewStyle().Reverse(true).Bold(true).Padding(0, 1)
		t.HeaderMeta = lipgloss.NewStyle().Faint(true)
		return t
	}

	ld := lipgloss.LightDark(isDark)

	// Warm Amber / Orange / Gold palette inspired by Tailscale, tuned for WCAG AA (>=4.5:1)
	// in both dark and light terminals. Lip Gloss v2 downsamples cleanly to 256 and 16 ANSI.
	t.FgDefault = ld(lipgloss.Color("#261f18"), lipgloss.Color("#ebe3d5"))
	t.FgMuted = ld(lipgloss.Color("#736454"), lipgloss.Color("#9e907e"))
	t.FgEmphasis = ld(lipgloss.Color("#140f0a"), lipgloss.Color("#fff5e4"))
	t.BgBase = ld(lipgloss.Color("#fdfaf6"), lipgloss.Color("#181512"))
	t.BgSurface = ld(lipgloss.Color("#f5ede3"), lipgloss.Color("#221d18"))
	t.BgOverlay = ld(lipgloss.Color("#efe3d3"), lipgloss.Color("#2b241d"))
	t.BgSelection = ld(lipgloss.Color("#fde6c4"), lipgloss.Color("#4a3219"))
	t.AccentPrimary = ld(lipgloss.Color("#c2410c"), lipgloss.Color("#ff9e44"))
	t.AccentSecondary = ld(lipgloss.Color("#b45309"), lipgloss.Color("#ffd166"))
	t.StatusSuccess = ld(lipgloss.Color("#15803d"), lipgloss.Color("#4ade80"))
	t.StatusWarning = ld(lipgloss.Color("#a16207"), lipgloss.Color("#facc15"))
	t.StatusError = ld(lipgloss.Color("#b91c1c"), lipgloss.Color("#f87171"))
	t.StatusInfo = ld(lipgloss.Color("#0369a1"), lipgloss.Color("#38bdf8"))

	t.TextDefault = lipgloss.NewStyle().Foreground(t.FgDefault)
	t.TextMuted = lipgloss.NewStyle().Foreground(t.FgMuted)
	t.TextEmphasis = lipgloss.NewStyle().Foreground(t.FgEmphasis).Bold(true)
	t.Accent = lipgloss.NewStyle().Foreground(t.AccentPrimary).Bold(true)
	t.AccentAlt = lipgloss.NewStyle().Foreground(t.AccentSecondary).Bold(true)
	t.Success = lipgloss.NewStyle().Foreground(t.StatusSuccess).Bold(true)
	t.Warning = lipgloss.NewStyle().Foreground(t.StatusWarning).Bold(true)
	t.Error = lipgloss.NewStyle().Foreground(t.StatusError).Bold(true)
	t.Info = lipgloss.NewStyle().Foreground(t.StatusInfo)
	t.SelectedRow = lipgloss.NewStyle().Background(t.BgSelection).Foreground(t.FgEmphasis).Bold(true)
	t.TabActive = lipgloss.NewStyle().Background(t.AccentPrimary).Foreground(t.BgBase).Bold(true).Padding(0, 1)
	t.TabInactive = lipgloss.NewStyle().Foreground(t.FgMuted).Padding(0, 1)
	t.FooterKey = lipgloss.NewStyle().Foreground(t.AccentPrimary).Bold(true)
	t.FooterLabel = lipgloss.NewStyle().Foreground(t.FgMuted)
	t.DiffAdd = lipgloss.NewStyle().Foreground(t.StatusSuccess)
	t.DiffRemove = lipgloss.NewStyle().Foreground(t.StatusError)
	t.DiffHeader = lipgloss.NewStyle().Foreground(t.StatusInfo).Bold(true)
	t.BrandBadge = lipgloss.NewStyle().Background(t.AccentPrimary).Foreground(t.BgBase).Bold(true).Padding(0, 1)
	t.HeaderMeta = lipgloss.NewStyle().Foreground(t.FgMuted)
	return t
}

// PanelStyle returns the bordered container style for an active (Heavy) or inactive (Light) panel.
func (t Theme) PanelStyle(focused bool, width, height int) lipgloss.Style {
	border := lipgloss.NormalBorder()
	if focused {
		border = lipgloss.ThickBorder()
	}
	if t.ASCII {
		border = lipgloss.ASCIIBorder()
	}

	s := lipgloss.NewStyle().
		Border(border).
		Width(max(10, width)).
		Height(max(3, height))

	if !t.NoColor {
		if focused {
			s = s.BorderForeground(t.AccentPrimary)
		} else {
			s = s.BorderForeground(t.FgMuted)
		}
	} else if !focused {
		s = s.BorderForeground(lipgloss.NoColor{})
	}
	return s
}

// ModalStyle returns the container style for centered modal overlays.
func (t Theme) ModalStyle(width int) lipgloss.Style {
	border := lipgloss.RoundedBorder()
	if t.ASCII {
		border = lipgloss.ASCIIBorder()
	}
	s := lipgloss.NewStyle().
		Border(border).
		Padding(1, 2).
		Width(max(36, width))
	if !t.NoColor {
		s = s.BorderForeground(t.AccentSecondary).Background(t.BgOverlay).Foreground(t.FgDefault)
	}
	return s
}

// RenderSparkline renders a slice of normalized values [0..1] using block characters.
func (t Theme) RenderSparkline(values []float64) string {
	if len(values) == 0 || len(t.Sym.Spark) == 0 {
		return ""
	}
	var b strings.Builder
	maxIdx := len(t.Sym.Spark) - 1
	for _, v := range values {
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		idx := int(v * float64(maxIdx))
		if idx > maxIdx {
			idx = maxIdx
		}
		b.WriteString(t.Sym.Spark[idx])
	}
	return b.String()
}

// RenderDiff highlights unified diff lines using semantic tokens.
func (t Theme) RenderDiff(diffText string) string {
	lines := strings.Split(diffText, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---") || strings.HasPrefix(line, "@@"):
			out = append(out, t.DiffHeader.Render(line))
		case strings.HasPrefix(line, "+"):
			out = append(out, t.DiffAdd.Render(line))
		case strings.HasPrefix(line, "-"):
			out = append(out, t.DiffRemove.Render(line))
		default:
			out = append(out, t.TextDefault.Render(line))
		}
	}
	return strings.Join(out, "\n")
}
