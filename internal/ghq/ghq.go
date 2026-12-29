// Package ghq はghqコマンドから管理下のリポジトリを得る。
package ghq

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

type Repo struct {
	Path string // 絶対パス
	Name string // rootからの相対パス（例: github.com/x-motemen/ghq）
}

func List(ctx context.Context) ([]Repo, error) {
	roots, err := lines(ctx, "root", "--all")
	if err != nil {
		return nil, err
	}
	paths, err := lines(ctx, "list", "--full-path")
	if err != nil {
		return nil, err
	}
	repos := make([]Repo, 0, len(paths))
	for _, p := range paths {
		p = filepath.Clean(p)
		repos = append(repos, Repo{Path: p, Name: name(roots, p)})
	}
	return repos, nil
}

// name はrootが入れ子のとき、最も内側のrootからの相対パスを返す。
func name(roots []string, path string) string {
	best := filepath.ToSlash(path)
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if rel = filepath.ToSlash(rel); len(rel) < len(best) {
			best = rel
		}
	}
	return best
}

func lines(ctx context.Context, args ...string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "ghq", args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("ghq %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("ghq %s: %w", strings.Join(args, " "), err)
	}
	var result []string
	for line := range strings.Lines(string(out)) {
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			result = append(result, line)
		}
	}
	return result, nil
}
