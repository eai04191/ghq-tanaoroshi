package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	bold   = lipgloss.NewStyle().Bold(true)
	faint  = lipgloss.NewStyle().Faint(true)
	safe   = lipgloss.NewStyle().Foreground(lipgloss.Green)
	warn   = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	danger = lipgloss.NewStyle().Foreground(lipgloss.Red)
	accent = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
)

const (
	headerLines = 3 // 集計、絞り込み、列名
	footerLines = 3 // 選択行の詳細、通知、キー操作

	sizeWidth    = 9
	touchedWidth = 9
	stateWidth   = 30
)

func (m Model) listHeight() int { return max(1, m.height-headerLines-footerLines) }

func (m Model) View() tea.View {
	var lines []string
	if m.mode == modeConfirm || m.mode == modeDeleting {
		lines = m.confirmLines()
	} else {
		lines = m.listLines()
	}
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, m.width, "…")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.WindowTitle = "ghq-tanaoroshi"
	return v
}

func (m Model) listLines() []string {
	lines := []string{m.summary(), m.filters(), faint.Render("    " +
		left("容量", sizeWidth) + left(".git", sizeWidth) + left("最終", touchedWidth) +
		"  " + right("状態", stateWidth) + "  リポジトリ")}

	h := m.listHeight()
	for i := m.offset; i < min(m.offset+h, len(m.visible)); i++ {
		lines = append(lines, m.renderRow(m.visible[i], i == m.cursor))
	}
	if len(m.visible) == 0 {
		lines = append(lines, faint.Render("    該当するリポジトリはありません"))
	}
	for len(lines) < headerLines+h {
		lines = append(lines, "")
	}
	return append(lines, m.detail(), warn.Render("  "+m.notice), m.help())
}

func (m Model) summary() string {
	var total int64
	for _, r := range m.rows {
		total += r.usage.Total
	}
	s := bold.Render("棚卸し") + fmt.Sprintf("  %d件 %s", len(m.rows), formatSize(total))
	if shown, hidden := m.marked(); len(shown)+hidden > 0 {
		var size int64
		for _, r := range shown {
			size += r.usage.Total
		}
		s += accent.Render(fmt.Sprintf("  選択 %d件 %s", len(shown), formatSize(size)))
		if hidden > 0 {
			s += faint.Render(fmt.Sprintf("（ほか%d件は絞り込みで非表示）", hidden))
		}
	}
	if i, u := m.loading(); i+u > 0 {
		s += faint.Render(fmt.Sprintf("  残り: 状態 %d件 容量 %d件", i, u))
	}
	return s
}

func (m Model) filters() string {
	item := func(on bool, label string) string {
		if on {
			return accent.Render(label)
		}
		return faint.Render(label)
	}
	size, stale := "2 容量:すべて", "3 最終:すべて"
	if n := sizeSteps[m.sizeStep]; n > 0 {
		size = "2 容量:" + formatSize(n) + "以上"
	}
	if d := staleSteps[m.staleStep]; d > 0 {
		stale = fmt.Sprintf("3 最終:%d日以上前", d)
	}
	query := "/ 検索"
	if m.mode == modeSearch {
		query = "/ " + m.query + "█"
	} else if m.query != "" {
		query = "/ " + m.query
	}
	order := [...]string{"大きい順", "古い順", "名前順"}[m.sort]
	return strings.Join([]string{
		item(m.safeOnly, "1 消せるものだけ"),
		item(m.sizeStep > 0, size),
		item(m.staleStep > 0, stale),
		item(m.mode == modeSearch || m.query != "", query),
		faint.Render(fmt.Sprintf("s %s  %d件表示", order, len(m.visible))),
	}, "  ")
}

func (m Model) renderRow(r *row, selected bool) string {
	cursor, mark := "  ", "  "
	if selected {
		cursor = accent.Render("> ")
	}
	if r.marked {
		mark = accent.Render("* ")
	}
	total, git := "-", "-"
	if r.known {
		total, git = formatSize(r.usage.Total), formatSize(r.usage.Git)
	} else if r.usageErr != nil {
		total = "失敗"
	}
	sizes := left(total, sizeWidth) + left(git, sizeWidth)
	if !r.measured {
		sizes = faint.Render(sizes) // 前回の値
	}
	touched := "-"
	if t, ok := r.touched(); ok {
		touched = formatAge(m.now().Sub(t))
	}

	name := r.repo.Name
	if selected {
		name = bold.Render(name)
	}
	if r.state.Branch != "" {
		name += faint.Render(" " + r.state.Branch)
	}
	return cursor + mark + sizes + left(touched, touchedWidth) + "  " + renderState(r) + "  " + name
}

func renderState(r *row) string {
	b := append(r.losses(), r.blockers()...)
	style := warn
	switch {
	case len(b) == 0:
		return safe.Render(right("消せる", stateWidth))
	case !r.inspected || len(b) == 1 && !r.measured:
		style = faint
	case r.stateErr != nil || r.usageErr != nil:
		style = danger
	}
	return style.Render(right(strings.Join(b, " "), stateWidth))
}

func (m Model) detail() string {
	if len(m.visible) == 0 {
		return ""
	}
	r := m.visible[m.cursor]
	s := "  " + strings.Join(append(append(r.losses(), r.blockers()...), r.repo.Path), "  ")
	for _, err := range []error{r.stateErr, r.usageErr} {
		if err != nil {
			s += "  " + strings.Join(strings.Fields(err.Error()), " ")
		}
	}
	return faint.Render(s)
}

func (m Model) help() string {
	if m.mode == modeSearch {
		return faint.Render("  Enter 確定  Esc 取り消し")
	}
	return faint.Render("  ↑↓ 移動  Space 選択  a 表示中の消せるものを全選択  d ごみ箱へ  0 絞り込み解除  r 更新  q 終了")
}

func (m Model) confirmLines() []string {
	var total int64
	lossy := 0
	for _, r := range m.targets {
		total += r.usage.Total
		if len(r.losses()) > 0 {
			lossy++
		}
	}
	lines := []string{
		bold.Render(fmt.Sprintf("  %d件（%s）をごみ箱へ移します", len(m.targets), formatSize(total))),
		faint.Render("  .envなど、gitがignoreしているファイルも一緒に移ります"),
	}
	if lossy > 0 {
		lines = append(lines, danger.Render(fmt.Sprintf("  うち%d件は、commitやpushをしていない内容がここにしかありません", lossy)))
	}
	lines = append(lines, "")
	h := max(1, m.height-len(lines)-3)
	shown := m.targets
	if len(shown) > h {
		shown = shown[:h-1]
	}
	for _, r := range shown {
		lines = append(lines, "  "+left(formatSize(r.usage.Total), sizeWidth)+"  "+r.repo.Name+"  "+warn.Render(strings.Join(r.losses(), " ")))
	}
	if n := len(m.targets) - len(shown); n > 0 {
		lines = append(lines, fmt.Sprintf("  ほか%d件", n))
	}
	if m.mode == modeDeleting {
		return append(lines, "", accent.Render(fmt.Sprintf("  移動中 %d/%d", m.done, len(m.targets))))
	}
	return append(lines, "", "  "+danger.Render("y ごみ箱へ移す")+"  n やめる")
}

func left(s string, width int) string {
	return strings.Repeat(" ", max(0, width-ansi.StringWidth(s))) + s
}

func right(s string, width int) string {
	s = ansi.Truncate(s, width, "…")
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

func formatSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

func formatAge(d time.Duration) string {
	if days := int(d / (24 * time.Hour)); days > 0 {
		return fmt.Sprintf("%d日前", days)
	}
	return "今日"
}
