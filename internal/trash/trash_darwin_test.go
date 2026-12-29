package trash

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// ~/.Trashの中身はフルディスクアクセスがないと読めないため、エラーなく元の場所から消えたことだけを確かめる。
// 同じ理由で片付けもできず、ごみ箱に小さなフォルダーが1つ残る。
func TestMove(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ghq-tanaoroshi-test 日本語 'quote\"")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Move(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("元の場所に残っている: %v", err)
	}
}
