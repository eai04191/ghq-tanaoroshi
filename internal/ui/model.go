// Package ui は棚卸しの画面。
package ui

import (
	"cmp"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/eai04191/ghq-tanaoroshi/internal/ghq"
	"github.com/eai04191/ghq-tanaoroshi/internal/gitstate"
	"github.com/eai04191/ghq-tanaoroshi/internal/usage"
)

// Deps は画面から行う処理。
type Deps struct {
	Inspect func(path string) (gitstate.State, error)
	Measure func(path string) (usage.Usage, error)
	Trash   func(path string) error
}

type row struct {
	repo   ghq.Repo
	marked bool

	inspected bool
	state     gitstate.State
	stateErr  error

	measured bool // 今回の起動で測り終えた
	usage    usage.Usage
	known    bool // usageに値がある（前回の値を含む）
	usageErr error
}

// blockers は選択も削除もできない理由を返す。調べ終わるまでは選べない。
// 失われるものがあるだけなら選べる。確認画面で内容を示す。
func (r *row) blockers() []string {
	switch {
	case !r.inspected:
		return []string{"確認中"}
	case r.stateErr != nil:
		return []string{"状態を取得できない"}
	}
	b := r.state.Obstacles()
	switch {
	case !r.measured:
		// 計測中はディレクトリを開いているため、ごみ箱への移動が失敗しうる
		b = append(b, "計測中")
	case r.usageErr != nil:
		b = append(b, "容量を計測できない")
	}
	return b
}

// losses は消すと失われるものを返す。
func (r *row) losses() []string {
	if !r.inspected || r.stateErr != nil {
		return nil
	}
	return r.state.Losses()
}

// safe は、消しても失うものがないと確かめられたかを返す。
func (r *row) safe() bool { return len(r.blockers()) == 0 && len(r.losses()) == 0 }

// touched は最後に触った時刻。gitの操作とファイルの更新の新しい方。
func (r *row) touched() (time.Time, bool) {
	if !r.inspected || r.stateErr != nil || !r.known {
		return time.Time{}, false
	}
	t := r.usage.Modified
	if r.state.Operated.After(t) {
		t = r.state.Operated
	}
	return t, !t.IsZero()
}

type mode int

const (
	modeList mode = iota
	modeSearch
	modeConfirm
	modeDeleting
)

type sortKey int

const (
	sortSize sortKey = iota
	sortTouched
	sortName
	sortCount
)

var (
	sizeSteps  = []int64{0, 100 << 20, 500 << 20, 1 << 30}
	staleSteps = []int{0, 30, 90, 180, 365} // 日数
)

type Model struct {
	deps  Deps
	slots chan struct{} // gitプロセスの同時実行数を抑える
	now   func() time.Time

	rows    []*row
	visible []*row
	cursor  int
	offset  int
	moved   bool // カーソルを動かすまでは、並び替わっても先頭に留める
	width   int
	height  int

	mode      mode
	sort      sortKey
	safeOnly  bool
	sizeStep  int
	staleStep int
	query     string

	targets  []*row
	done     int
	freed    int64
	failures []string
	notice   string
}

type inspectedMsg struct {
	row   *row
	state gitstate.State
	err   error
}

type measuredMsg struct {
	row   *row
	usage usage.Usage
	err   error
}

type trashedMsg struct {
	row *row
	err error
}

func New(deps Deps, repos []ghq.Repo, last map[string]usage.Usage) Model {
	m := Model{
		deps:  deps,
		slots: make(chan struct{}, min(runtime.NumCPU(), 8)),
		now:   time.Now,
		width: 100, height: 30,
	}
	for _, repo := range repos {
		u, known := last[repo.Path]
		m.rows = append(m.rows, &row{repo: repo, usage: u, known: known})
	}
	m.arrange()
	return m
}

// Usages は次回の起動で最初に表示する容量を返す。
func (m Model) Usages() map[string]usage.Usage {
	result := map[string]usage.Usage{}
	for _, r := range m.rows {
		if r.known {
			result[r.repo.Path] = r.usage
		}
	}
	return result
}

func (m Model) Init() tea.Cmd { return m.load() }

func (m Model) load() tea.Cmd {
	var cmds []tea.Cmd
	for _, r := range m.rows {
		cmds = append(cmds,
			func() tea.Msg {
				m.slots <- struct{}{}
				defer func() { <-m.slots }()
				s, err := m.deps.Inspect(r.repo.Path)
				return inspectedMsg{r, s, err}
			},
			func() tea.Msg {
				u, err := m.deps.Measure(r.repo.Path)
				return measuredMsg{r, u, err}
			})
	}
	return tea.Batch(cmds...)
}

func (m Model) loading() (inspecting, measuring int) {
	for _, r := range m.rows {
		if !r.inspected {
			inspecting++
		}
		if !r.measured {
			measuring++
		}
	}
	return
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case inspectedMsg:
		msg.row.inspected, msg.row.state, msg.row.stateErr = true, msg.state, msg.err
	case measuredMsg:
		msg.row.measured, msg.row.usageErr = true, msg.err
		msg.row.known = msg.err == nil
		msg.row.usage = msg.usage
	case trashedMsg:
		cmd = m.trashed(msg)
	case tea.PasteMsg:
		if m.mode == modeSearch {
			m.query += strings.Join(strings.Fields(msg.Content), " ")
		}
	case tea.KeyPressMsg:
		cmd = m.key(msg)
	}
	m.arrange()
	return m, cmd
}

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	switch m.mode {
	case modeDeleting:
		return nil // 途中で終わると、どこまで移したか分からなくなる
	case modeConfirm:
		switch s {
		case "y":
			m.mode, m.done, m.freed, m.failures = modeDeleting, 0, 0, nil
			return m.trashNext()
		case "n", "esc", "q", "ctrl+c":
			m.mode, m.targets = modeList, nil
		}
		return nil
	case modeSearch:
		switch s {
		case "enter":
			m.mode = modeList
		case "esc":
			m.mode, m.query = modeList, ""
		case "ctrl+c":
			return tea.Quit
		case "backspace":
			if q := []rune(m.query); len(q) > 0 {
				m.query = string(q[:len(q)-1])
			}
		default:
			m.query += k.Key().Text
		}
		return nil
	}

	m.notice = ""
	switch s {
	case "q", "ctrl+c":
		return tea.Quit
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup", "ctrl+u":
		m.move(-m.listHeight())
	case "pgdown", "ctrl+d":
		m.move(m.listHeight())
	case "home", "g":
		m.move(-len(m.visible))
	case "end", "G":
		m.move(len(m.visible))
	case "space":
		m.toggle()
	case "a":
		m.toggleAll()
	case "s":
		m.sort = (m.sort + 1) % sortCount
	case "1":
		m.safeOnly = !m.safeOnly
	case "2":
		m.sizeStep = (m.sizeStep + 1) % len(sizeSteps)
	case "3":
		m.staleStep = (m.staleStep + 1) % len(staleSteps)
	case "0":
		m.safeOnly, m.sizeStep, m.staleStep, m.query = false, 0, 0, ""
	case "/":
		m.mode = modeSearch
	case "r":
		if i, u := m.loading(); i+u > 0 {
			m.notice = "確認と計測が終わってから更新できます"
			return nil
		}
		for _, r := range m.rows {
			r.inspected, r.measured = false, false
		}
		return m.load()
	case "d":
		m.askDelete()
	}
	return nil
}

func (m *Model) move(delta int) {
	m.moved = true
	m.cursor = max(0, min(len(m.visible)-1, m.cursor+delta))
}

func (m *Model) toggle() {
	if len(m.visible) == 0 {
		return
	}
	r := m.visible[m.cursor]
	if b := r.blockers(); !r.marked && len(b) > 0 {
		m.notice = "選択できません: " + strings.Join(b, " ")
		return
	}
	r.marked = !r.marked
	m.move(1)
}

// toggleAll は表示中の消せるものをすべて選ぶ。すでに全部選ばれていれば外す。
func (m *Model) toggleAll() {
	var safe []*row
	mark := false
	for _, r := range m.visible {
		if r.safe() {
			safe = append(safe, r)
			mark = mark || !r.marked
		}
	}
	for _, r := range safe {
		r.marked = mark
	}
}

// marked は表示中の選択だけを返す。絞り込みで隠れたものを、見えないまま消さないため。
func (m *Model) marked() (shown []*row, hidden int) {
	for _, r := range m.visible {
		if r.marked {
			shown = append(shown, r)
		}
	}
	for _, r := range m.rows {
		if r.marked {
			hidden++
		}
	}
	return shown, hidden - len(shown)
}

func (m *Model) askDelete() {
	targets, hidden := m.marked()
	if len(targets) == 0 {
		if hidden > 0 {
			m.notice = "選択したリポジトリは絞り込みで隠れています"
			return
		}
		if len(m.visible) == 0 {
			return
		}
		targets = []*row{m.visible[m.cursor]}
	}
	for _, r := range targets {
		if b := r.blockers(); len(b) > 0 {
			m.notice = "消せません: " + r.repo.Name + "（" + strings.Join(b, " ") + "）"
			return
		}
	}
	// 件数が多くて省略されても見落とさないよう、失うものがあるリポジトリを先に並べる
	slices.SortStableFunc(targets, func(a, b *row) int {
		return cmp.Compare(min(len(b.losses()), 1), min(len(a.losses()), 1))
	})
	m.mode, m.targets = modeConfirm, targets
}

// trashNext は次の1件を移す。一覧を開いてから変更された場合に備え、直前にもう一度調べる。
func (m *Model) trashNext() tea.Cmd {
	r, deps, confirmed := m.targets[m.done], m.deps, m.targets[m.done].losses()
	return func() tea.Msg {
		s, err := deps.Inspect(r.repo.Path)
		if err != nil {
			return trashedMsg{r, err}
		}
		if b := s.Obstacles(); len(b) > 0 {
			return trashedMsg{r, errors.New("確認後に状態が変わりました: " + strings.Join(b, " "))}
		}
		if b := s.Losses(); len(b) > 0 && !slices.Equal(b, confirmed) {
			return trashedMsg{r, errors.New("確認後に状態が変わりました: " + strings.Join(b, " "))}
		}
		return trashedMsg{r, deps.Trash(r.repo.Path)}
	}
}

func (m *Model) trashed(msg trashedMsg) tea.Cmd {
	m.done++
	msg.row.marked = false
	var cmd tea.Cmd
	if msg.err != nil {
		m.failures = append(m.failures, msg.row.repo.Name+": "+msg.err.Error())
		// 状態が変わっているので調べ直す
		msg.row.inspected = false
		r, deps := msg.row, m.deps
		cmd = func() tea.Msg {
			s, err := deps.Inspect(r.repo.Path)
			return inspectedMsg{r, s, err}
		}
	} else {
		m.freed += msg.row.usage.Total
		m.rows = slices.DeleteFunc(m.rows, func(r *row) bool { return r == msg.row })
	}
	if m.done < len(m.targets) {
		return tea.Batch(cmd, m.trashNext())
	}
	m.mode = modeList
	m.notice = fmt.Sprintf("%d件（%s）をごみ箱へ移しました。容量はごみ箱を空にすると空きます",
		len(m.targets)-len(m.failures), formatSize(m.freed))
	if len(m.failures) > 0 {
		m.notice = fmt.Sprintf("%d件を移し、%d件は失敗: %s",
			len(m.targets)-len(m.failures), len(m.failures), strings.Join(m.failures, " / "))
	}
	m.targets = nil
	return cmd
}

func (m *Model) matches(r *row) bool {
	if m.safeOnly && !r.safe() {
		return false
	}
	if min := sizeSteps[m.sizeStep]; min > 0 && (!r.known || r.usage.Total < min) {
		return false
	}
	if days := staleSteps[m.staleStep]; days > 0 {
		t, ok := r.touched()
		if !ok || m.now().Sub(t) < time.Duration(days)*24*time.Hour {
			return false
		}
	}
	name := strings.ToLower(r.repo.Name)
	for word := range strings.FieldsSeq(strings.ToLower(m.query)) {
		if !strings.Contains(name, word) {
			return false
		}
	}
	return true
}

// arrange は絞り込みと並び替えをやり直し、カーソルを同じリポジトリに合わせる。
func (m *Model) arrange() {
	var current *row
	if m.moved && m.cursor < len(m.visible) {
		current = m.visible[m.cursor]
	}
	visible := make([]*row, 0, len(m.rows))
	for _, r := range m.rows {
		if m.matches(r) {
			visible = append(visible, r)
		}
	}
	slices.SortFunc(visible, func(a, b *row) int {
		return cmp.Or(m.compare(a, b), cmp.Compare(a.repo.Name, b.repo.Name), cmp.Compare(a.repo.Path, b.repo.Path))
	})
	m.visible = visible
	if i := slices.Index(visible, current); i >= 0 {
		m.cursor = i
	}
	m.cursor = max(0, min(m.cursor, len(visible)-1))

	h := m.listHeight()
	m.offset = max(0, min(m.offset, len(visible)-h))
	m.offset = max(m.cursor-h+1, min(m.offset, m.cursor))
}

// compare は大きい順、または長く触っていない順。値がまだないものは後ろに置く。
func (m *Model) compare(a, b *row) int {
	switch m.sort {
	case sortSize:
		size := func(r *row) int64 {
			if !r.known {
				return -1
			}
			return r.usage.Total
		}
		return cmp.Compare(size(b), size(a))
	case sortTouched:
		at, aok := a.touched()
		bt, bok := b.touched()
		switch {
		case aok && bok:
			return at.Compare(bt)
		case aok:
			return -1
		case bok:
			return 1
		}
	}
	return 0
}
