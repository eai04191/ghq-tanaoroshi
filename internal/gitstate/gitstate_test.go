package gitstate

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// clone は、push済みのcommitを1つ持つcloneを作る。
func clone(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	origin, work := filepath.Join(base, "origin.git"), filepath.Join(base, "work")
	run(t, base, "init", "-q", "--bare", "-b", "main", origin)
	run(t, base, "init", "-q", "-b", "main", work)
	run(t, work, "remote", "add", "origin", origin)
	write(t, filepath.Join(work, "a.txt"), "a\n")
	run(t, work, "add", ".")
	run(t, work, "commit", "-qm", "init")
	run(t, work, "push", "-q", "-u", "origin", "main")
	return work
}

func TestLossesAndObstacles(t *testing.T) {
	commit := func(t *testing.T, d string) { run(t, d, "commit", "-q", "--allow-empty", "-m", "local") }
	cases := map[string]struct {
		setup func(t *testing.T, dir string)
		want  []string
	}{
		"push済み": {func(*testing.T, string) {}, nil},
		"未追跡":    {func(t *testing.T, d string) { write(t, filepath.Join(d, "new"), "x") }, []string{"変更1"}},
		"rename": {func(t *testing.T, d string) { run(t, d, "mv", "a.txt", "b.txt") }, []string{"変更1"}},
		"未push":  {commit, []string{"未push1"}},
		"別ブランチの未push": {func(t *testing.T, d string) {
			run(t, d, "switch", "-qc", "topic")
			commit(t, d)
			run(t, d, "switch", "-q", "main")
		}, []string{"未push1"}},
		"detached HEADの未push": {func(t *testing.T, d string) {
			run(t, d, "switch", "-q", "--detach")
			commit(t, d)
		}, []string{"未push1"}},
		"stash": {func(t *testing.T, d string) {
			write(t, filepath.Join(d, "a.txt"), "changed\n")
			run(t, d, "stash", "-q")
		}, []string{"stash1"}},
		"remoteなし": {func(t *testing.T, d string) { run(t, d, "remote", "remove", "origin") }, []string{"remoteなし"}},
		"worktreeあり": {func(t *testing.T, d string) {
			run(t, d, "worktree", "add", "-q", "--detach", filepath.Join(filepath.Dir(d), "wt"))
		}, []string{"worktree1"}},
		"実体の消えたworktree": {func(t *testing.T, d string) {
			wt := filepath.Join(filepath.Dir(d), "wt")
			run(t, d, "worktree", "add", "-q", "--detach", wt)
			if err := os.RemoveAll(wt); err != nil {
				t.Fatal(err)
			}
		}, nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := clone(t)
			c.setup(t, dir)
			s, err := Inspect(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := append(s.Losses(), s.Obstacles()...); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
			if time.Since(s.Operated).Abs() > time.Hour {
				t.Errorf("Operated = %v", s.Operated)
			}
		})
	}
}

func TestEmptyRepository(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	s, err := Inspect(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Losses(); !slices.Equal(got, []string{"remoteなし"}) || s.Branch != "main" {
		t.Errorf("state = %+v, losses = %q", s, got)
	}
}

func TestLinkedWorktreeIsBlocked(t *testing.T) {
	dir := clone(t)
	wt := filepath.Join(filepath.Dir(dir), "wt")
	run(t, dir, "worktree", "add", "-q", "--detach", wt)
	s, err := Inspect(t.Context(), wt)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Linked || len(s.Obstacles()) == 0 {
		t.Errorf("state = %+v", s)
	}
}

// 壊れた.gitを持つディレクトリで、親のリポジトリの「問題なし」を返してはいけない。
func TestBrokenRepositoryDoesNotFallBackToParent(t *testing.T) {
	child := filepath.Join(clone(t), "child")
	if err := os.MkdirAll(filepath.Join(child, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if s, err := Inspect(t.Context(), child); err == nil {
		t.Errorf("エラーになるべき: %+v", s)
	}
}
