package style

import "charm.land/lipgloss/v2"

// Theme holds every style the TUI renders with. Lip Gloss v2 dropped
// AdaptiveColor: a style is now a plain value with no terminal behind it, so
// the light/dark choice has to be made explicitly and carried to each view.
//
// Views hold a *Theme rather than a copy. The App owns the one instance and
// re-applies it in place when the terminal reports its background colour, so
// every view re-renders in the new palette without a broadcast message.
type Theme struct {
	HeaderTitle lipgloss.Style
	HeaderMeta  lipgloss.Style
	HeaderFill  lipgloss.Style

	Content    lipgloss.Style
	StatusBar  lipgloss.Style
	StatusKey  lipgloss.Style
	StatusDesc lipgloss.Style
	Separator  lipgloss.Style

	RowSelected          lipgloss.Style
	RowNormal            lipgloss.Style
	RowHighlight         lipgloss.Style
	ColHeader            lipgloss.Style
	ColHeaderActive      lipgloss.Style
	FKColHeader          lipgloss.Style
	FKColHeaderActive    lipgloss.Style
	RefByColHeader       lipgloss.Style
	RefByColHeaderActive lipgloss.Style
	NullValue            lipgloss.Style
	CursorCell           lipgloss.Style
	FKCell               lipgloss.Style
	DrillSep             lipgloss.Style

	PanelActive          lipgloss.Style
	PanelInactive        lipgloss.Style
	PanelTitleActive     lipgloss.Style
	PanelTitleInactive   lipgloss.Style
	BorderStrokeActive   lipgloss.Style
	BorderStrokeInactive lipgloss.Style

	DialogSurface lipgloss.Style

	Error            lipgloss.Style
	Muted            lipgloss.Style
	QueryLabel       lipgloss.Style
	Progress         lipgloss.Style
	StatusConnected  lipgloss.Style
	GotoMatch        lipgloss.Style
	SearchHighlight  lipgloss.Style
	PerspectiveBadge lipgloss.Style

	FilterPill         lipgloss.Style
	FilterPillSelected lipgloss.Style
	FilterBar          lipgloss.Style
	FilterBarHeld      lipgloss.Style
	FilterBarFlash     lipgloss.Style
	ExportBar          lipgloss.Style
}

// New builds a theme for the given terminal background.
func New(isDark bool) *Theme {
	t := &Theme{}
	t.Apply(isDark)
	return t
}

// Apply re-themes in place. Callers that hold the pointer see the new palette
// on their next render.
func (t *Theme) Apply(isDark bool) {
	ld := lipgloss.LightDark(isDark)

	primary := ld(lipgloss.Color("#0066CC"), lipgloss.Color("#7DCFFF"))
	muted := ld(lipgloss.Color("#8C909E"), lipgloss.Color("#565F89"))
	text := ld(lipgloss.Color("#1A1A2E"), lipgloss.Color("#C0CAF5"))
	bg := ld(lipgloss.Color("#FAFAFA"), lipgloss.Color("#1A1B26"))
	border := ld(lipgloss.Color("#D0D5E3"), lipgloss.Color("#3B4261"))
	key := ld(lipgloss.Color("#6A5ACD"), lipgloss.Color("#BB9AF7"))
	refBy := ld(lipgloss.Color("#3A6E00"), lipgloss.Color("#9ECE6A"))

	headerBase := lipgloss.NewStyle().Background(primary).Padding(0, 1)

	t.HeaderTitle = headerBase.Bold(true).Foreground(bg)
	t.HeaderMeta = headerBase.Foreground(bg)
	t.HeaderFill = lipgloss.NewStyle().Background(primary)

	t.Content = lipgloss.NewStyle().Foreground(text)
	t.StatusBar = lipgloss.NewStyle().Foreground(muted).Background(border).Padding(0, 1)
	t.StatusKey = lipgloss.NewStyle().Foreground(key).Bold(true)
	t.StatusDesc = lipgloss.NewStyle().Foreground(muted)
	t.Separator = lipgloss.NewStyle().Foreground(border)

	t.RowSelected = lipgloss.NewStyle().Background(primary).Foreground(bg).Bold(true)
	t.RowNormal = lipgloss.NewStyle().Foreground(text)
	t.RowHighlight = lipgloss.NewStyle().Background(border).Foreground(text)
	t.ColHeader = lipgloss.NewStyle().Foreground(primary).Bold(true)
	t.ColHeaderActive = lipgloss.NewStyle().Foreground(primary).Bold(true).Underline(true)
	t.FKColHeader = lipgloss.NewStyle().Foreground(key).Bold(true)
	t.FKColHeaderActive = lipgloss.NewStyle().Foreground(key).Bold(true).Underline(true)
	t.RefByColHeader = lipgloss.NewStyle().Foreground(refBy).Bold(true)
	t.RefByColHeaderActive = lipgloss.NewStyle().Foreground(refBy).Bold(true).Underline(true)
	t.NullValue = lipgloss.NewStyle().Foreground(muted).Italic(true)
	t.CursorCell = lipgloss.NewStyle().Background(primary).Foreground(bg).Bold(true)
	t.FKCell = lipgloss.NewStyle().Background(key).Foreground(bg).Bold(true)
	t.DrillSep = lipgloss.NewStyle().Foreground(primary).Bold(true)

	t.PanelActive = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(primary)
	t.PanelInactive = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border)
	t.PanelTitleActive = lipgloss.NewStyle().Foreground(primary).Bold(true)
	t.PanelTitleInactive = lipgloss.NewStyle().Foreground(muted)
	t.BorderStrokeActive = lipgloss.NewStyle().Foreground(primary)
	t.BorderStrokeInactive = lipgloss.NewStyle().Foreground(border)

	t.Error = lipgloss.NewStyle().Foreground(lipgloss.Color("#F7768E"))
	// DialogSurface is the raised background a modal body sits on: one step
	// lighter than the page in dark mode, one step darker in light mode.
	t.DialogSurface = lipgloss.NewStyle().
		Foreground(text).
		Background(ld(lipgloss.Color("#EEEEF2"), lipgloss.Color("#24273A")))
	t.Muted = lipgloss.NewStyle().Foreground(muted)
	t.QueryLabel = lipgloss.NewStyle().Foreground(muted).Italic(true)
	t.Progress = lipgloss.NewStyle().Foreground(primary)
	t.StatusConnected = lipgloss.NewStyle().Foreground(primary)
	t.GotoMatch = lipgloss.NewStyle().Foreground(key).Bold(true)
	t.SearchHighlight = lipgloss.NewStyle().Foreground(key).Bold(true)
	t.PerspectiveBadge = lipgloss.NewStyle().Foreground(ld(lipgloss.Color("#007A6E"), lipgloss.Color("#73DACA"))).Italic(true)

	t.FilterPill = lipgloss.NewStyle().Foreground(bg).Background(key).Padding(0, 1)
	t.FilterPillSelected = lipgloss.NewStyle().Foreground(bg).Background(primary).Bold(true).Padding(0, 1)
	t.FilterBar = lipgloss.NewStyle().Foreground(text).Background(border).Padding(0, 1)
	t.FilterBarHeld = lipgloss.NewStyle().
		Foreground(lipgloss.Color("#1A1B26")).
		Background(ld(lipgloss.Color("#B8670A"), lipgloss.Color("#E0AF68"))).
		Padding(0, 1)
	t.FilterBarFlash = lipgloss.NewStyle().
		Foreground(lipgloss.Color("#1A1B26")).
		Background(lipgloss.Color("#FF9E64")).
		Bold(true).
		Padding(0, 1)
	t.ExportBar = lipgloss.NewStyle().Foreground(text).Background(border).Padding(0, 1)
}
