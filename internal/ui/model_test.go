package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/eai04191/ghq-tanaoroshi/internal/ghq"
	"github.com/eai04191/ghq-tanaoroshi/internal/gitstate"
	"github.com/eai04191/ghq-tanaoroshi/internal/usage"
)

type fake struct {
	states  map[string]gitstate.State
	usages  map[string]usage.Usage
	fail    map[string]error
	trashed []string
}

func daysAgo(n int) time.Time { return time.Now().Add(-time.Duration(n) * 24 * time.Hour) }

func newFake() *fake {
	return &fake{
		states: map[string]gitstate.State{
			"big-old": {Operated: daysAgo(400)}, "big-new": {Operated: daysAgo(1)},
			"small-old": {Operated: daysAgo(400)}, "dirty": {Changes: 2, Operated: daysAgo(400)},
		},
		usages: map[string]usage.Usage{
			"big-old": {Total: 2 << 30}, "big-new": {Total: 3 << 30},
			"small-old": {Total: 1 << 10}, "dirty": {Total: 4 << 30},
		},
		fail: map[string]error{},
	}
}

func (f *fake) model() Model {
	var repos []ghq.Repo
	for name := range f.states {
		repos = append(repos, ghq.Repo{Path: name, Name: name})
	}
	return New(Deps{
		Inspect: func(p string) (gitstate.State, error) { return f.states[p], nil },
		Measure: func(p string) (usage.Usage, error) { return f.usages[p], nil },
		Trash: func(p string) error {
			if err := f.fail[p]; err != nil {
				return err
			}
			f.trashed = append(f.trashed, p)
			return nil
		},
	}, repos, nil)
}

// drain はcmdから出るmsgがなくなるまで処理する。
func drain(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = drain(m, c)
		}
		return m
	}
	next, cmd := m.Update(msg)
	return drain(next.(Model), cmd)
}

func press(m Model, keys ...string) Model {
	for _, k := range keys {
		msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		}
		next, cmd := m.Update(msg)
		m = drain(next.(Model), cmd)
	}
	return m
}

func names(m Model) (n []string) {
	for _, r := range m.visible {
		n = append(n, r.repo.Name)
	}
	return n
}

func expect(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFilterAndSort(t *testing.T) {
	m := newFake().model()
	m = drain(m, m.Init())
	expect(t, names(m), "dirty", "big-new", "big-old", "small-old")
	expect(t, names(press(m, "s", "s")), "big-new", "big-old", "dirty", "small-old")
	expect(t, names(press(m, "1")), "big-new", "big-old", "small-old")
	expect(t, names(press(m, "1", "2", "3")), "big-old")
	expect(t, names(press(m, "1", "2", "3", "0")), "dirty", "big-new", "big-old", "small-old")
	expect(t, names(press(m, "/", "o", "l", "d", "enter")), "big-old", "small-old")
	expect(t, names(press(m, "/", "o", "l", "d", "esc")), "dirty", "big-new", "big-old", "small-old")
}

func TestFileModificationCountsAsTouched(t *testing.T) {
	f := newFake()
	f.usages["big-old"] = usage.Usage{Total: 2 << 30, Modified: daysAgo(2)}
	m := f.model()
	expect(t, names(press(drain(m, m.Init()), "1", "3")), "small-old")
}

func TestDeleteFiltered(t *testing.T) {
	f := newFake()
	m := f.model()
	m = press(drain(m, m.Init()), "1", "3", "a", "d")
	if m.mode != modeConfirm {
		t.Fatalf("確認画面になるべき: %q", m.notice)
	}
	expect(t, f.trashed)
	expect(t, press(m, "n").failures)
	expect(t, f.trashed)
	m = press(m, "y")
	expect(t, f.trashed, "big-old", "small-old")
	expect(t, names(press(m, "0")), "dirty", "big-new")
	if _, ok := m.Usages()["big-old"]; ok {
		t.Error("消したものの容量は保存しない")
	}
}

func TestBlockedCannotBeDeleted(t *testing.T) {
	f := newFake()
	m := f.model()
	if m = press(m, "d"); m.mode != modeList || m.notice == "" {
		t.Error("調べ終わる前は消せないはず")
	}
	f.states["dirty"] = gitstate.State{Worktrees: 1}
	m = press(drain(m, m.Init()), "d") // 先頭はdirty
	if m.mode != modeList || !strings.Contains(m.notice, "worktree1") {
		t.Errorf("notice = %q", m.notice)
	}
	if shown, _ := func() ([]*row, int) { m := press(m, " "); return m.marked() }(); len(shown) > 0 {
		t.Error("選択できないはず")
	}
}

func TestLossyCanBeSelectedAndDeleted(t *testing.T) {
	f := newFake()
	m := f.model()
	m = press(drain(m, m.Init()), "s", "s", " ", "G", "k", " ", "d") // 名前順でbig-newとdirtyを選ぶ
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "うち1件") || !strings.Contains(view, "変更2") {
		t.Errorf("失うものが示されていない:\n%s", view)
	}
	press(m, "y")
	expect(t, f.trashed, "dirty", "big-new") // 失うものがある方を先に並べる
}

func TestLossesAddedAfterConfirmStopDelete(t *testing.T) {
	f := newFake()
	m := f.model()
	m = press(drain(m, m.Init()), "d")
	f.states["dirty"] = gitstate.State{Changes: 3}
	m = press(m, "y")
	expect(t, f.trashed)
	if !strings.Contains(m.notice, "変更3") {
		t.Errorf("notice = %q", m.notice)
	}
}

func TestSelectAllSkipsLossy(t *testing.T) {
	f := newFake()
	m := f.model()
	press(drain(m, m.Init()), "a", "d", "y")
	expect(t, f.trashed, "big-new", "big-old", "small-old")
}

func TestStateIsRecheckedBeforeDelete(t *testing.T) {
	f := newFake()
	f.fail["small-old"] = errors.New("使用中")
	m := f.model()
	m = press(drain(m, m.Init()), "1", "a", "d")
	f.states["big-new"] = gitstate.State{Unpushed: 1}
	m = press(m, "y")
	expect(t, f.trashed, "big-old")
	if !strings.Contains(m.notice, "未push1") || !strings.Contains(m.notice, "使用中") {
		t.Errorf("notice = %q", m.notice)
	}
	expect(t, names(press(m, "0")), "dirty", "big-new", "small-old")
}

func TestHiddenMarksAreNotDeleted(t *testing.T) {
	f := newFake()
	m := f.model()
	m = press(drain(m, m.Init()), "1", "a", "2", "d", "y") // 全選択してから100MB以上に絞る
	expect(t, f.trashed, "big-new", "big-old")
}

func TestViewFitsTerminal(t *testing.T) {
	f := newFake()
	for i := range 40 {
		f.states[fmt.Sprintf("github.com/owner/日本語の長い名前のリポジトリ%02d", i)] = gitstate.State{Branch: "feat/長いブランチ名", Changes: 100, Unpushed: 100, Stashes: 100, Worktrees: 100}
	}
	m := f.model()
	m = drain(m, m.Init())
	for _, size := range [][2]int{{120, 30}, {60, 12}, {20, 8}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m := next.(Model)
		for _, m := range []Model{m, press(m, "G"), press(m, "1", "a", "d")} {
			lines := strings.Split(m.View().Content, "\n")
			if len(lines) > size[1] {
				t.Errorf("%v: %d行ある", size, len(lines))
			}
			for _, l := range lines {
				if w := ansi.StringWidth(l); w > size[0] {
					t.Errorf("%v: 幅%d: %q", size, w, ansi.Strip(l))
				}
			}
		}
		if last := press(m, "G"); last.cursor != len(last.visible)-1 || last.cursor >= last.offset+last.listHeight() {
			t.Errorf("%v: 末尾のカーソルが画面外", size)
		}
	}
}
