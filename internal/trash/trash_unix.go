//go:build unix && !darwin

package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Move はFreeDesktop.org Trash仕様（1.0）のごみ箱へpathを移す。GNOMEやKDEのファイルマネージャーから戻せる。
//
// ホームと別のファイルシステムにあるものは、そのファイルシステム直下のごみ箱へ移す。
// ごみ箱を作れない場合は失敗させる。ホームへコピーして元を消すと、途中で失敗したときに壊れるため。
func Move(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("絶対パスではありません: %s", path)
	}
	// 親だけを解決する。path自体がシンボリックリンクなら、リンク先ではなくリンクを移す
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	path = filepath.Join(parent, filepath.Base(path))
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	trash, recorded, err := locate(path)
	if err != nil {
		return err
	}
	return moveInto(trash, path, recorded)
}

// locate は使うごみ箱と、復元用に記録するパスを返す。
func locate(path string) (trash, recorded string, err error) {
	dev, err := device(filepath.Dir(path))
	if err != nil {
		return "", "", err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) { // XDGの仕様で、相対パスの指定は無視する
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	trash = filepath.Join(data, "Trash")
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return "", "", err
	}
	homeDev, err := device(trash)
	if err != nil {
		return "", "", err
	}
	if homeDev == dev {
		return trash, path, nil
	}

	top := filepath.Dir(path)
	for parent := filepath.Dir(top); parent != top; parent = filepath.Dir(top) {
		d, err := device(parent)
		if err != nil {
			return "", "", err
		}
		if d != dev {
			break
		}
		top = parent
	}
	if recorded, err = filepath.Rel(top, path); err != nil {
		return "", "", err
	}
	uid := strconv.Itoa(os.Getuid())
	// 管理者が用意した共有のごみ箱は、sticky bitがありシンボリックリンクでないときだけ使う（仕様の要件）
	shared := filepath.Join(top, ".Trash")
	if info, err := os.Lstat(shared); err == nil && info.IsDir() && info.Mode()&fs.ModeSticky != 0 {
		if trash = filepath.Join(shared, uid); ownDir(trash) == nil {
			return trash, recorded, nil
		}
	}
	trash = filepath.Join(top, ".Trash-"+uid)
	if err := ownDir(trash); err != nil {
		return "", "", fmt.Errorf("%s にごみ箱を用意できません: %w", top, err)
	}
	return trash, recorded, nil
}

// ownDir は自分だけが使うディレクトリを用意する。他人が先に作ったものやシンボリックリンクは使わない。
func ownDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !info.IsDir() || !ok || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s は自分のディレクトリではありません", dir)
	}
	return nil
}

func moveInto(trash, path, recorded string) error {
	files, infos := filepath.Join(trash, "files"), filepath.Join(trash, "info")
	for _, dir := range []string{files, infos} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	content := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
		(&url.URL{Path: recorded}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))

	base := filepath.Base(path)
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s.%d", base, i)
		}
		// 先にinfoを排他的に作り、ごみ箱内での名前を確保する（仕様の手順）
		info := filepath.Join(infos, name+".trashinfo")
		f, err := os.OpenFile(info, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = f.WriteString(content)
		if err = errors.Join(err, f.Close()); err != nil {
			return errors.Join(err, os.Remove(info))
		}
		dest := filepath.Join(files, name)
		if _, err := os.Lstat(dest); err == nil {
			// infoのない実体が残っている。上書きせず別の名前にする
			if err := os.Remove(info); err != nil {
				return err
			}
			continue
		}
		if err := os.Rename(path, dest); err != nil {
			return errors.Join(fmt.Errorf("ごみ箱へ移せませんでした: %w", err), os.Remove(info))
		}
		return nil
	}
}

func device(path string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, &fs.PathError{Op: "stat", Path: path, Err: err}
	}
	return uint64(st.Dev), nil
}
