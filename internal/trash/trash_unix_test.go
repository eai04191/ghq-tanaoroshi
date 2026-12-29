//go:build unix && !darwin

package trash

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func makeRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "obj"), []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
}

func TestMoveToHomeTrash(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(base, "data")
	t.Setenv("XDG_DATA_HOME", data)
	repo := filepath.Join(base, "日本 100%")

	// infoのない実体が残っていても上書きしない
	orphan := filepath.Join(data, "Trash", "files", "日本 100%.2")
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"日本 100%", "日本 100%.3"} {
		makeRepo(t, repo)
		if err := Move(repo); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(repo); !os.IsNotExist(err) {
			t.Errorf("元の場所に残っている: %v", err)
		}
		if _, err := os.Stat(filepath.Join(data, "Trash", "files", name, ".git", "obj")); err != nil {
			t.Error(err)
		}
		info, err := os.ReadFile(filepath.Join(data, "Trash", "info", name+".trashinfo"))
		if err != nil {
			t.Fatal(err)
		}
		if want := "[Trash Info]\nPath=" + base + "/%E6%97%A5%E6%9C%AC%20100%25\nDeletionDate="; !strings.HasPrefix(string(info), want) {
			t.Errorf("info = %q, want prefix %q", info, want)
		}
	}
	if entries, err := os.ReadDir(orphan); err != nil || len(entries) != 0 {
		t.Errorf("既存の実体に触れている: %v %v", entries, err)
	}
}

// ホームと別のファイルシステムでは、その直下のごみ箱に相対パスで記録する。
func TestMoveOnOtherFilesystem(t *testing.T) {
	const shm = "/dev/shm"
	data := t.TempDir()
	a, errA := device(shm)
	b, errB := device(data)
	if errA != nil || errB != nil || a == b {
		t.Skip("別のファイルシステムを用意できない")
	}
	t.Setenv("XDG_DATA_HOME", data)
	parent, err := os.MkdirTemp(shm, "tanaoroshi-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(parent)
	name := filepath.Base(parent) + "-repo" // 他と重ならない名前
	repo := filepath.Join(parent, name)
	makeRepo(t, repo)
	if err := Move(repo); err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(shm, ".Trash-"+strconv.Itoa(os.Getuid()))
	body, info := filepath.Join(trash, "files", name), filepath.Join(trash, "info", name+".trashinfo")
	defer os.RemoveAll(body)
	defer os.Remove(info)
	if _, err := os.Stat(filepath.Join(body, ".git", "obj")); err != nil {
		t.Error(err)
	}
	got, err := os.ReadFile(info)
	if err != nil {
		t.Fatal(err)
	}
	if want := "\nPath=" + filepath.Base(parent) + "/" + name + "\n"; !strings.Contains(string(got), want) {
		t.Errorf("info = %q, want %q", got, want)
	}
}

func TestMoveSymlinkKeepsTarget(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	target, link := filepath.Join(base, "target"), filepath.Join(base, "link")
	makeRepo(t, target)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Move(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, ".git", "obj")); err != nil {
		t.Error(err)
	}
}
