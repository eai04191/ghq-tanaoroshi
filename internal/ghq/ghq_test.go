package ghq

import (
	"path/filepath"
	"testing"
)

func TestNameUsesInnermostRoot(t *testing.T) {
	base := t.TempDir()
	inner := filepath.Join(base, "work")
	roots := []string{base, inner}
	for path, want := range map[string]string{
		filepath.Join(base, "github.com", "a", "b"):  "github.com/a/b",
		filepath.Join(inner, "github.com", "a", "b"): "github.com/a/b",
	} {
		if got := name(roots, path); got != want {
			t.Errorf("name(%q) = %q, want %q", path, got, want)
		}
	}
}
