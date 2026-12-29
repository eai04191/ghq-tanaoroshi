// Package gitstate は、リポジトリを消すと失われるものがあるかを調べる。
package gitstate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type State struct {
	Branch    string // detached HEADなら空
	Changes   int    // 未commitの変更（未追跡を含む）
	Unpushed  int    // どのリモート追跡ブランチからも辿れないcommit
	Stashes   int
	NoRemote  bool
	Worktrees int       // 別の場所にあるworktreeの数
	Linked    bool      // .gitが別の場所にある（worktreeなど）
	Operated  time.Time // 最後にHEADが動いた時刻。reflogがなければゼロ値
}

// Losses は、消すと手元から失われるものを返す。
//
// 判定は手元のリモート追跡ブランチに基づき、fetchはしない。次は検出しない。
//   - tagだけから辿れるcommit。リモートで消えたブランチのtagが大半で、ほぼ全件が該当してしまうため
//   - submoduleの別ブランチにある未pushのcommitと、ignoreされたファイル
//
// どちらも、ごみ箱から戻せることを前提に許容している。
func (s State) Losses() []string {
	var b []string
	if s.Changes > 0 {
		b = append(b, fmt.Sprintf("変更%d", s.Changes))
	}
	if s.NoRemote {
		b = append(b, "remoteなし")
	} else if s.Unpushed > 0 {
		b = append(b, fmt.Sprintf("未push%d", s.Unpushed))
	}
	if s.Stashes > 0 {
		b = append(b, fmt.Sprintf("stash%d", s.Stashes))
	}
	return b
}

// Obstacles は、消すと別の場所にあるworktreeや本体を壊してしまう理由を返す。
func (s State) Obstacles() []string {
	var b []string
	if s.Worktrees > 0 {
		b = append(b, fmt.Sprintf("worktree%d", s.Worktrees))
	}
	if s.Linked {
		b = append(b, ".gitが別の場所")
	}
	return b
}

func Inspect(ctx context.Context, path string) (State, error) {
	var s State
	dotGit := filepath.Join(path, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return s, err
	}
	s.Linked = !info.IsDir()

	out, err := git(ctx, path, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=normal", "--ignore-submodules=none")
	if err != nil {
		return s, err
	}
	unborn := s.parseStatus(out)

	if out, err = git(ctx, path, "remote"); err != nil {
		return s, err
	}
	s.NoRemote = len(bytes.TrimSpace(out)) == 0

	args := []string{"rev-list", "--count", "--branches"}
	if !unborn {
		args = append(args, "HEAD")
	}
	if out, err = git(ctx, path, append(args, "--not", "--remotes")...); err != nil {
		return s, err
	}
	if s.Unpushed, err = strconv.Atoi(strings.TrimSpace(string(out))); err != nil {
		return s, fmt.Errorf("git rev-list: %w", err)
	}

	if out, err = git(ctx, path, "stash", "list", "--format=%H"); err != nil {
		return s, err
	}
	s.Stashes = bytes.Count(out, []byte("\n"))

	if out, err = git(ctx, path, "worktree", "list", "--porcelain"); err != nil {
		return s, err
	}
	s.Worktrees = countWorktrees(string(out))
	s.Operated = lastOperation(filepath.Join(dotGit, "logs", "HEAD"))
	return s, nil
}

func (s *State) parseStatus(out []byte) (unborn bool) {
	records := strings.Split(string(out), "\x00")
	for i := 0; i < len(records); i++ {
		r := records[i]
		switch {
		case r == "# branch.oid (initial)":
			unborn = true
		case strings.HasPrefix(r, "# branch.head "):
			if head := strings.TrimPrefix(r, "# branch.head "); head != "(detached)" {
				s.Branch = head
			}
		case r == "" || r[0] == '#':
		default:
			s.Changes++
			if r[0] == '2' {
				i++ // renameは、次のレコードに変更前のパスが入る
			}
		}
	}
	return unborn
}

// countWorktrees は、先頭にある本体と、実体が消えたworktreeを除いて数える。
func countWorktrees(out string) int {
	n := 0
	entries := strings.Split(strings.TrimSpace(strings.ReplaceAll(out, "\r\n", "\n")), "\n\n")
	for _, e := range entries[1:] {
		if !strings.Contains(e, "\nprunable") {
			n++
		}
	}
	return n
}

// lastOperation はreflogの最終行「<old> <new> <name> <<mail>> <unix時刻> <tz>\t<message>」を読む。
func lastOperation(path string) time.Time {
	data, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}
	data = bytes.TrimRight(data, "\n")
	head, _, _ := strings.Cut(string(data[bytes.LastIndexByte(data, '\n')+1:]), "\t")
	fields := strings.Fields(head)
	if len(fields) < 2 {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(fields[len(fields)-2], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

func git(ctx context.Context, path string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", path}, args...)...)
	for _, kv := range os.Environ() {
		switch key, _, _ := strings.Cut(kv, "="); strings.ToUpper(key) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_NAMESPACE":
			// 呼び出し元の指定が残っていると、全件で同じリポジトリを調べてしまう
		default:
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env,
		"GIT_OPTIONAL_LOCKS=0",                        // 一覧するだけでindexを書き換えない
		"GIT_CEILING_DIRECTORIES="+filepath.Dir(path), // .gitが壊れているとき、親のリポジトリを調べない
	)
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			line, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n")
			return nil, fmt.Errorf("git %s: %s", args[0], line)
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}
