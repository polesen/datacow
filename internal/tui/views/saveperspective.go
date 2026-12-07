package views

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/tui/style"
)

// SavePerspectiveModel is the inline overlay for naming and saving a perspective.
type SavePerspectiveModel struct {
	theme     *style.Theme
	input     textinput.Model
	errMsg    string
	confirmed bool
	cancelled bool
}

// NewSavePerspectiveModel creates a fresh overlay with the text input focused.
func NewSavePerspectiveModel(t *style.Theme) SavePerspectiveModel {
	ti := newInput()
	ti.Placeholder = "perspective name"
	ti.CharLimit = 80
	ti.SetWidth(30)
	return SavePerspectiveModel{theme: t, input: ti}
}

// WithInitialName pre-populates the name input with an existing perspective name
// so the user can confirm or edit before saving.
func (m SavePerspectiveModel) WithInitialName(name string) SavePerspectiveModel {
	m.input.SetValue(name)
	return m
}

// Focus focuses the text input and returns the Cmd needed.
func (m SavePerspectiveModel) Focus() (SavePerspectiveModel, tea.Cmd) {
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(nil)
	cmd2 := m.input.Focus()
	if cmd == nil {
		return m, cmd2
	}
	return m, tea.Batch(cmd, cmd2)
}

// Update handles key messages for the overlay.
func (m SavePerspectiveModel) Update(msg tea.Msg) (SavePerspectiveModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.Code {
		case tea.KeyEnter:
			if strings.TrimSpace(m.input.Value()) == "" {
				m.errMsg = "name is required"
				return m, nil
			}
			m.confirmed = true
			return m, nil
		case tea.KeyEsc:
			m.cancelled = true
			return m, nil
		default:
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			m.errMsg = ""
			return m, cmd
		}
	default:
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
}

// Name returns the trimmed name value.
func (m SavePerspectiveModel) Name() string { return strings.TrimSpace(m.input.Value()) }

func (m SavePerspectiveModel) InputCursor() *tea.Cursor {
	return OffsetCursor(m.input.Cursor(), 2+len("Name: "), 2)
}

// IsConfirmed reports whether the user pressed Enter with a valid name.
func (m SavePerspectiveModel) IsConfirmed() bool { return m.confirmed }

// IsCancelled reports whether the user pressed Esc.
func (m SavePerspectiveModel) IsCancelled() bool { return m.cancelled }

// SetError updates the error message (used to show IO errors from a failed save).
func (m SavePerspectiveModel) SetError(msg string) SavePerspectiveModel {
	m.confirmed = false
	m.errMsg = msg
	return m
}

// View renders the overlay box.
func (m SavePerspectiveModel) View() string {
	boxW := 42
	inner := boxW - 4 // 2 border chars + 2 padding spaces

	borderStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#7DCFFF")).
		Padding(0, 1)

	var lines []string
	lines = append(lines, m.theme.ColHeader.Render("Save perspective"))
	lines = append(lines, "Name: "+m.input.View())
	if m.errMsg != "" {
		lines = append(lines, m.theme.Error.Render(m.errMsg))
	} else {
		lines = append(lines, "")
	}
	lines = append(lines, m.theme.Muted.Render("Enter confirm · Esc cancel"))

	_ = inner
	content := strings.Join(lines, "\n")
	return borderStyle.Width(boxW).Render(content)
}
