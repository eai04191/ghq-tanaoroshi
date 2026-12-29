package usage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMeasure(t *testing.T) {
	root := t.TempDir()
	now := time.Now().Truncate(time.Second)
	files := map[string]struct {
		size int
		at   time.Time
	}{
		"a":                 {10, now.Add(-48 * time.Hour)},
		"src/deep/b":        {20, now.Add(-24 * time.Hour)},
		"future":            {5, now.Add(24 * time.Hour)},
		".git/objects/pack": {300, now.Add(-time.Hour)},
		"src/.git/x":        {1, now.Add(-72 * time.Hour)}, // ルート直下でない.gitは作業ツリー側
	}
	for name, f := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, f.size), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, f.at, f.at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Measure(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 336 || got.Git != 300 || !got.Modified.Equal(now.Add(-24*time.Hour)) {
		t.Errorf("got %+v", got)
	}
}

func TestMeasureErrors(t *testing.T) {
	if _, err := Measure(t.Context(), filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("存在しないパスはエラーになるべき")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Measure(ctx, t.TempDir()); err == nil {
		t.Error("中断はエラーになるべき")
	}
}
