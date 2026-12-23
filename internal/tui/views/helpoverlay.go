package views

import (
	"strings"

	"charm.land/lipgloss/v2"

	tkeys "github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
)

const (
	helpColGap   = 4
	helpMaxCols  = 6
	helpKeySep   = 2
	helpHeadMark = "▍ "
)

// HelpOverlayView renders the full-screen keybinding reference.
type HelpOverlayView struct {
	theme  *style.Theme
	keys   tkeys.Map
	width  int
	height int
}

// NewHelpOverlayView constructs a HelpOverlayView with the given key map.
func NewHelpOverlayView(t *style.Theme, k tkeys.Map) HelpOverlayView {
	return HelpOverlayView{theme: t, keys: k}
}

// SetSize updates the view dimensions.
func (v *HelpOverlayView) SetSize(w, h int) {
	v.width = w
	v.height = h
}

type helpRow struct {
	key  string
	desc string
}

type helpBlock struct {
	title  string
	rows   []helpRow
	keyW   int
	width  int
	height int
}

func (v *HelpOverlayView) View() string {
	if v.width == 0 || v.height == 0 {
		return ""
	}

	blocks := v.buildBlocks()
	colW, ranges, trunc := v.chooseLayout(blocks)
	availH := v.height - 1

	var sb strings.Builder
	sb.WriteString(v.theme.HeaderTitle.Render(" Keybindings"))
	sb.WriteString("\n")

	if len(blocks) > 0 && len(ranges) > 0 {
		colLines := make([][]string, len(ranges))
		maxRows := 0
		for c, r := range ranges {
			lines := v.renderColumn(blocks[r[0]:r[1]], colW, trunc)
			colLines[c] = lines
			if len(lines) > maxRows {
				maxRows = len(lines)
			}
		}
		if maxRows > availH {
			maxRows = availH
		}
		for row := 0; row < maxRows; row++ {
			cells := make([]string, len(ranges))
			for c := range ranges {
				cell := ""
				if row < len(colLines[c]) {
					cell = colLines[c][row]
				}
				if pad := colW - lipgloss.Width(cell); pad > 0 {
					cell += strings.Repeat(" ", pad)
				}
				cells[c] = cell
			}
			line := strings.TrimRight(strings.Join(cells, strings.Repeat(" ", helpColGap)), " ")
			sb.WriteString(line)
			sb.WriteString("\n")
		}
	}

	return lipgloss.NewStyle().Width(v.width).Height(v.height).Render(strings.TrimSuffix(sb.String(), "\n"))
}

func (v *HelpOverlayView) buildBlocks() []helpBlock {
	groups := v.keys.Groups()
	blocks := make([]helpBlock, 0, len(groups))
	for _, g := range groups {
		b := helpBlock{title: g.Title}
		heading := helpHeadMark + g.Title
		b.width = lipgloss.Width(heading)
		for _, kb := range g.Bindings {
			h := kb.Help()
			b.rows = append(b.rows, helpRow{key: h.Key, desc: h.Desc})
			if w := lipgloss.Width(h.Key); w > b.keyW {
				b.keyW = w
			}
		}
		for _, r := range b.rows {
			if w := b.keyW + helpKeySep + lipgloss.Width(r.desc); w > b.width {
				b.width = w
			}
		}
		b.height = 1 + len(b.rows)
		blocks = append(blocks, b)
	}
	return blocks
}

func (v *HelpOverlayView) chooseLayout(blocks []helpBlock) (int, [][]int, bool) {
	if len(blocks) == 0 {
		return v.width, nil, false
	}
	availH := v.height - 1
	maxCols := len(blocks)
	if maxCols > helpMaxCols {
		maxCols = helpMaxCols
	}
	heights := make([]int, len(blocks))
	maxBlockW, maxKeyW := 0, 0
	for i, b := range blocks {
		heights[i] = b.height
		if b.width > maxBlockW {
			maxBlockW = b.width
		}
		if b.keyW > maxKeyW {
			maxKeyW = b.keyW
		}
	}

	for cols := 1; cols <= maxCols; cols++ {
		colW := (v.width - (cols-1)*helpColGap) / cols
		if colW <= 0 || maxBlockW > colW {
			continue
		}
		ranges, maxH := bestPartition(heights, cols)
		if maxH <= availH {
			return colW, ranges, false
		}
	}

	bestCols, bestW, bestRanges, bestH := 0, 0, [][]int(nil), 0
	for cols := 1; cols <= maxCols; cols++ {
		colW := (v.width - (cols-1)*helpColGap) / cols
		if colW <= 0 || maxKeyW+helpKeySep > colW {
			continue
		}
		ranges, maxH := bestPartition(heights, cols)
		if maxH <= availH {
			return colW, ranges, true
		}
		if bestCols == 0 || maxH < bestH {
			bestCols, bestW, bestRanges, bestH = cols, colW, ranges, maxH
		}
	}
	if bestCols != 0 {
		return bestW, bestRanges, true
	}
	all := [][]int{{0, len(blocks)}}
	return v.width, all, true
}

func bestPartition(heights []int, cols int) ([][]int, int) {
	n := len(heights)
	if cols > n {
		cols = n
	}
	if cols <= 0 || n == 0 {
		return nil, 0
	}

	prefix := make([]int, n+1)
	for i, h := range heights {
		prefix[i+1] = prefix[i] + h
	}
	colHeight := func(start, end int) int {
		if end <= start {
			return 0
		}
		return prefix[end] - prefix[start] + (end - start - 1)
	}

	const inf = int(^uint(0) >> 1)
	dp := make([][]int, cols+1)
	prev := make([][]int, cols+1)
	for k := 0; k <= cols; k++ {
		dp[k] = make([]int, n+1)
		prev[k] = make([]int, n+1)
		for i := range dp[k] {
			dp[k][i] = inf
			prev[k][i] = -1
		}
	}
	dp[0][0] = 0
	for k := 1; k <= cols; k++ {
		for end := k; end <= n; end++ {
			for split := k - 1; split < end; split++ {
				if dp[k-1][split] == inf {
					continue
				}
				worst := dp[k-1][split]
				if h := colHeight(split, end); h > worst {
					worst = h
				}
				if worst < dp[k][end] {
					dp[k][end] = worst
					prev[k][end] = split
				}
			}
		}
	}

	ranges := make([][]int, 0, cols)
	for k, end := cols, n; k >= 1; k-- {
		start := prev[k][end]
		ranges = append(ranges, []int{start, end})
		end = start
	}
	for i, j := 0, len(ranges)-1; i < j; i, j = i+1, j-1 {
		ranges[i], ranges[j] = ranges[j], ranges[i]
	}
	return ranges, dp[cols][n]
}

func (v *HelpOverlayView) renderColumn(blocks []helpBlock, colW int, trunc bool) []string {
	var lines []string
	for i, b := range blocks {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, v.theme.ColHeader.Render(helpHeadMark+b.title))
		room := colW - b.keyW - helpKeySep
		for _, r := range b.rows {
			desc := r.desc
			if trunc && room < 1 {
				desc = ""
			} else if trunc {
				desc = fitDesc(desc, room)
			}
			pad := b.keyW - lipgloss.Width(r.key)
			line := v.theme.StatusKey.Render(r.key) + strings.Repeat(" ", pad) +
				strings.Repeat(" ", helpKeySep)
			if desc != "" {
				line += v.theme.StatusDesc.Render(desc)
			}
			lines = append(lines, line)
		}
	}
	return lines
}

// fitDesc shortens s to w cells, marking the cut.
func fitDesc(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && lipgloss.Width(string(runes)+"…") > w {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}
