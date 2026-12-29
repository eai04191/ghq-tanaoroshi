package trash

import (
	"path/filepath"
	"testing"
)

func TestMoveRejectsBadPath(t *testing.T) {
	if Move("relative") == nil || Move(filepath.Join(t.TempDir(), "none")) == nil {
		t.Error("相対パスと存在しないパスはエラーになるべき")
	}
}
