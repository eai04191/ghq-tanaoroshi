package trash

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// FinderへのAppleEventではなくNSFileManagerを使う。Finderの操作を許可する確認が出ず、cgoも要らないため。
const script = `
ObjC.import("Foundation");
function run(argv) {
	const error = $();
	const url = $.NSURL.fileURLWithPath(argv[0]);
	if (!$.NSFileManager.defaultManager.trashItemAtURLResultingItemURLError(url, null, error)) {
		throw new Error(ObjC.unwrap(error.localizedDescription));
	}
}`

// Move はpathをごみ箱へ移す。ごみ箱のないボリュームでは、完全削除せずに失敗する。
func Move(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("絶対パスではありません: %s", path)
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	out, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", script, filepath.Clean(path)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ごみ箱へ移せませんでした: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("ごみ箱へ移した後もフォルダーが残っています")
	}
	return nil
}
