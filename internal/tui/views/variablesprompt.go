package views

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/tui/style"
)

const variablesFooter = "↵ run   esc cancel"

// VariablesPromptModel is a full-screen overlay that collects one value per
// unbound query variable. Enter submits once every field has a value; Esc
// cancels back to the table list. Empty fields keep the prompt open so the user
// can finish filling them.
type VariablesPromptModel struct {
	theme     *style.Theme
	names     []string
	inputs    []textinput.Model
	focus     int
	width     int
	height    int
	submitted bool
	cancelled bool
}

// NewVariablesPromptModel builds an overlay with one labelled input per variable.
func NewVariablesPromptModel(theme *style.Theme, vars []dataset.Variable, width, height int) VariablesPromptModel {
	names := make([]string, len(vars))
	inputs := make([]textinput.Model, len(vars))
	for i, v := range vars {
		ti := newInput()
		ti.Placeholder = "value"
		ti.CharLimit = 512
		ti.SetWidth(30)
		names[i] = v.Name
		inputs[i] = ti
	}
	return VariablesPromptModel{theme: theme, names: names, inputs: inputs, width: width, height: height}
}

// Focus focuses the first input and starts its cursor blink.
func (m VariablesPromptModel) Focus() (VariablesPromptModel, tea.Cmd) {
	m.focus = 0
	m.submitted = false
	m.cancelled = false
	for i := range m.inputs {
		m.inputs[i].Blur()
	}
	if len(m.inputs) == 0 {
		return m, nil
	}
	return m, m.inputs[0].Focus()
}

// Values returns the entered value for each variable name.
func (m VariablesPromptModel) Values() map[string]string {
	out := make(map[string]string, len(m.inputs))
	for i, in := range m.inputs {
		out[m.names[i]] = in.Value()
	}
	return out
}

// IsSubmitted reports whether the user pressed Enter with every field filled.
func (m VariablesPromptModel) IsSubmitted() bool { return m.submitted }

// IsCancelled reports whether the user pressed Esc.
func (m VariablesPromptModel) IsCancelled() bool { return m.cancelled }

// Update handles key messages for the overlay.
func (m VariablesPromptModel) Update(msg tea.Msg) (VariablesPromptModel, tea.Cmd) {
	if len(m.inputs) == 0 {
		return m, nil
	}
	kp, ok := msg.(tea.KeyPressMsg)
	if !ok {
		var cmd tea.Cmd
		m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
		return m, cmd
	}

	switch {
	case kp.Code == tea.KeyTab:
		return m.focusInput(m.focus + 1)
	case kp.String() == "shift+tab":
		return m.focusInput(m.focus - 1)
	case kp.Code == tea.KeyEnter:
		if m.allFilled() {
			m.submitted = true
		}
		return m, nil
	case kp.Code == tea.KeyEsc:
		m.cancelled = true
		return m, nil
	default:
		var cmd tea.Cmd
		m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
		return m, cmd
	}
}

// allFilled reports whether every input has a non-empty value.
func (m VariablesPromptModel) allFilled() bool {
	for _, in := range m.inputs {
		if strings.TrimSpace(in.Value()) == "" {
			return false
		}
	}
	return true
}

// focusInput moves focus to the input at idx, wrapping around.
func (m VariablesPromptModel) focusInput(idx int) (VariablesPromptModel, tea.Cmd) {
	n := len(m.inputs)
	m.focus = ((idx % n) + n) % n
	for i := range m.inputs {
		m.inputs[i].Blur()
	}
	return m, m.inputs[m.focus].Focus()
}

// Resize stores the new terminal dimensions.
func (m VariablesPromptModel) Resize(width, height int) VariablesPromptModel {
	m.width = width
	m.height = height
	return m
}

// InputCursor maps the focused input's cursor into the frame.
func (m VariablesPromptModel) InputCursor() *tea.Cursor {
	if m.width == 0 || m.height == 0 || len(m.inputs) == 0 {
		return nil
	}
	c := m.inputs[m.focus].Cursor()
	if c == nil {
		return nil
	}
	// Content rows: one title line, then one line per input.
	contentRow := 1 + m.focus
	prefixW := lipgloss.Width("  " + m.names[m.focus] + ": ")
	panelHeight := len(m.inputs) + 3 // title + inputs + blank + footer
	panelTop := centerGap(m.height, panelHeight+2)
	panelLeft := centerGap(m.width, m.boxW())
	// One border cell and one padding cell to the left of the content.
	return OffsetCursor(c, panelLeft+2+prefixW, panelTop+1+contentRow)
}

// boxW is the rendered panel width: two border cells, two padding cells, and the
// widest content line.
func (m VariablesPromptModel) boxW() int {
	widest := lipgloss.Width(m.theme.ColHeader.Render("Query variables"))
	for i, name := range m.names {
		line := lipgloss.Width("  "+name+": ") + lipgloss.Width(m.inputs[i].View())
		if line > widest {
			widest = line
		}
	}
	footer := lipgloss.Width(variablesFooter)
	if footer > widest {
		widest = footer
	}
	return widest + 4
}

// View renders the centered overlay.
func (m VariablesPromptModel) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}

	var lines []string
	lines = append(lines, m.theme.ColHeader.Render("Query variables"))
	for i, name := range m.names {
		label := m.theme.PanelTitleInactive.Render("  " + name + ": ")
		lines = append(lines, label+m.inputs[i].View())
	}
	lines = append(lines, "")
	lines = append(lines, m.theme.Muted.Render(variablesFooter))

	panel := m.theme.PanelActive.Padding(0, 1).Width(m.boxW()).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, panel)
}
