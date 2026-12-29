// Package usage はリポジトリの容量と、最後にファイルが更新された時刻を測る。
package usage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

type Usage struct {
	Total    int64     `json:"total"`
	Git      int64     `json:"git"`      // Totalのうち.gitの分
	Modified time.Time `json:"modified"` // .git以外で最も新しい更新時刻
}

// 複数のリポジトリを同時に測っても、ディスクへの同時アクセスはこの数に収める。
var slots = make(chan struct{}, min(runtime.NumCPU(), 8))

// Measure は論理サイズの合計を返す。シンボリックリンクとジャンクションの先は数えない。
//
// ハードリンクは区別しない。判定には全ファイルを開く必要があり、計測が大幅に遅くなるため。
// pnpmのnode_modulesのように実体を共有していると、消して空く容量より大きく出る。
func Measure(ctx context.Context, root string) (Usage, error) {
	w := walker{ctx: ctx, now: time.Now()}
	w.wg.Add(1)
	w.walk(root, root, false)
	w.wg.Wait()
	return w.usage, w.err
}

type walker struct {
	ctx   context.Context
	now   time.Time
	wg    sync.WaitGroup
	mu    sync.Mutex
	usage Usage
	err   error
}

func (w *walker) walk(root, dir string, inGit bool) {
	defer w.wg.Done()
	entries, err := w.read(dir)
	if err != nil {
		// 計測中に消えたディレクトリは0バイトとして扱う
		if dir == root || !errors.Is(err, fs.ErrNotExist) {
			w.fail(err)
		}
		return
	}
	var size int64
	var modified time.Time
	for _, e := range entries {
		if e.IsDir() {
			w.wg.Add(1)
			go w.walk(root, filepath.Join(dir, e.Name()), inGit || dir == root && e.Name() == ".git")
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			w.fail(err)
			return
		}
		if !info.Mode().IsRegular() {
			continue
		}
		size += info.Size()
		if m := info.ModTime(); m.After(modified) && !m.After(w.now) {
			modified = m
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.usage.Total += size
	if inGit {
		w.usage.Git += size
	} else if modified.After(w.usage.Modified) {
		w.usage.Modified = modified
	}
}

func (w *walker) read(dir string) ([]os.DirEntry, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-w.ctx.Done():
		return nil, w.ctx.Err()
	}
	if err := w.ctx.Err(); err != nil {
		return nil, err
	}
	return os.ReadDir(dir)
}

func (w *walker) fail(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err == nil {
		w.err = err
	}
}
