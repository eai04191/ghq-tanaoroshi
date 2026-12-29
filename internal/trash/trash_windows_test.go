//go:build amd64 || arm64

package trash

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// 完全削除ではなくごみ箱に入ったことを、ごみ箱の管理ファイル（$I）に元のパスがあることで確かめる。
func TestMoveGoesToRecycleBin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "日本語 repo")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// gitのオブジェクトと同じく読み取り専用のファイルを含める
	if err := os.WriteFile(filepath.Join(dir, ".git", "obj"), []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := Move(dir); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(filepath.VolumeName(dir)+`\`, "$Recycle.Bin", user.User.Sid.String())
	infos, err := filepath.Glob(filepath.Join(bin, "$I*"))
	if err != nil {
		t.Fatal(err)
	}
	var want []byte
	for _, u := range utf16.Encode([]rune(dir)) {
		want = binary.LittleEndian.AppendUint16(want, u)
	}
	for _, info := range infos {
		data, err := os.ReadFile(info)
		if err != nil || !bytes.Contains(data, want) {
			continue
		}
		body := filepath.Join(bin, strings.Replace(filepath.Base(info), "$I", "$R", 1))
		if _, err := os.Stat(filepath.Join(body, ".git", "obj")); err != nil {
			t.Error(err)
		}
		// テストが入れたものだけを片付ける
		if err := os.RemoveAll(body); err != nil {
			t.Error(err)
		}
		if err := os.Remove(info); err != nil {
			t.Error(err)
		}
		return
	}
	t.Error("ごみ箱に見つかりません")
}

func TestMoveRejectsBadPath(t *testing.T) {
	if Move("relative") == nil || Move(filepath.Join(t.TempDir(), "none")) == nil {
		t.Error("相対パスと存在しないパスはエラーになるべき")
	}
}
