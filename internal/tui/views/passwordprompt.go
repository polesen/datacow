package views

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/tui/style"
)

const passwordFooter = "↵ connect   esc cancel"

// PasswordPromptModel is a centered modal that reads one secret with echo off.
// The value is held in memory only; nothing writes it to disk.
type PasswordPromptModel struct {
	theme  *style.Theme
	name   string
	input  textinput.Model
	width  int
	height int
}

func NewPasswordPrompt(theme *style.Theme, name string, width, height int) PasswordPromptModel {
	input := newInput()
	input.EchoMode = textinput.EchoPassword
	input.Placeholder = "password"
	input.Prompt = "> "
	input.CharLimit = 512
	return PasswordPromptModel{
		theme:  theme,
		name:   name,
		input:  input,
		width:  width,
		height: height,
	}
}

// Focus clears the field and starts the cursor blink.
func (m PasswordPromptModel) Focus() (PasswordPromptModel, tea.Cmd) {
	m.input.SetValue("")
	return m, m.input.Focus()
}

func (m PasswordPromptModel) Update(msg tea.Msg) (PasswordPromptModel, tea.Cmd) {
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m PasswordPromptModel) Value() string { return m.input.Value() }

func (m PasswordPromptModel) Resize(width, height int) PasswordPromptModel {
	m.width = width
	m.height = height
	return m
}

func (m PasswordPromptModel) InputCursor() *tea.Cursor {
	if m.width == 0 || m.height == 0 {
		return nil
	}
	panelW := m.panelW()
	lineW := centeredPanelWidth(panelW, m.input.View())
	blockW := max(panelW, lipgloss.Width(passwordFooter), lineW)
	x := centerGap(m.width, blockW) + centerGapInBlock(blockW, lineW) + 1
	y := centerGap(m.height, m.panelHeight()+1) + 1
	return OffsetCursor(m.input.Cursor(), x, y)
}

func (m PasswordPromptModel) panelW() int {
	return min(max(m.width-4, 24), 60)
}

func (m PasswordPromptModel) panelHeight() int { return 5 }

func (m PasswordPromptModel) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}

	panelW := m.panelW()
	innerW := panelW - 2
	b := lipgloss.RoundedBorder()
	bs := m.theme.BorderStrokeActive

	titleText := m.theme.PanelTitleActive.Render(" Password ")
	titleW := lipgloss.Width(titleText)
	rightDashes := innerW - titleW - 1
	if rightDashes < 0 {
		rightDashes = 0
	}
	topLine := bs.Render(b.TopLeft+b.Top) +
		titleText +
		bs.Render(strings.Repeat(b.Top, rightDashes)+b.TopRight)

	inputView := m.input.View()
	inputPad := innerW - lipgloss.Width(inputView)
	if inputPad < 0 {
		inputPad = 0
	}
	inputLine := bs.Render(b.Left) + inputView + strings.Repeat(" ", inputPad) + bs.Render(b.Right)

	divider := bs.Render(b.MiddleLeft + strings.Repeat(b.Top, innerW) + b.MiddleRight)

	label := m.theme.Muted.Render("  Connect to " + m.name)
	labelPad := innerW - lipgloss.Width(label)
	if labelPad < 0 {
		labelPad = 0
	}
	bodyLine := bs.Render(b.Left) + label + strings.Repeat(" ", labelPad) + bs.Render(b.Right)

	bottomLine := bs.Render(b.BottomLeft + strings.Repeat(b.Bottom, innerW) + b.BottomRight)

	panel := strings.Join([]string{topLine, inputLine, divider, bodyLine, bottomLine}, "\n")
	footer := m.theme.Muted.Render(passwordFooter)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
		lipgloss.JoinVertical(lipgloss.Center, panel, footer))
}
