package cache

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eai04191/ghq-tanaoroshi/internal/usage"
)

func TestSaveAndLoad(t *testing.T) {
	s := Store{filepath.Join(t.TempDir(), "new", "usage.json")}
	if got := s.Load(); len(got) != 0 {
		t.Errorf("初回は空のはず: %v", got)
	}
	for _, total := range []int64{1, 2} {
		if err := s.Save(map[string]usage.Usage{"/a": {Total: total}}); err != nil {
			t.Fatal(err)
		}
		if got := s.Load()["/a"].Total; got != total {
			t.Errorf("Total = %d, want %d", got, total)
		}
	}
	if err := os.WriteFile(s.file, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := s.Load(); len(got) != 0 {
		t.Errorf("壊れたキャッシュは空とみなすはず: %v", got)
	}
}
