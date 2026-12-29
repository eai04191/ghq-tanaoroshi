// ghq-tanaoroshiは、ghq管理下のリポジトリの状態と容量を一覧し、不要なものをごみ箱へ送るTUI。
package main

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/eai04191/ghq-tanaoroshi/internal/cache"
	"github.com/eai04191/ghq-tanaoroshi/internal/ghq"
	"github.com/eai04191/ghq-tanaoroshi/internal/gitstate"
	"github.com/eai04191/ghq-tanaoroshi/internal/trash"
	"github.com/eai04191/ghq-tanaoroshi/internal/ui"
	"github.com/eai04191/ghq-tanaoroshi/internal/usage"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ghq-tanaoroshi:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 {
		return fmt.Errorf("引数は受け付けません: %q", os.Args[1:])
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	repos, err := ghq.List(ctx)
	if err != nil {
		return err
	}
	store, err := cache.Open()
	if err != nil {
		return err
	}
	final, err := tea.NewProgram(ui.New(ui.Deps{
		Inspect: func(path string) (gitstate.State, error) { return gitstate.Inspect(ctx, path) },
		Measure: func(path string) (usage.Usage, error) { return usage.Measure(ctx, path) },
		Trash:   trash.Move,
	}, repos, store.Load())).Run()
	cancel()
	if err != nil {
		return err
	}
	return store.Save(final.(ui.Model).Usages())
}
