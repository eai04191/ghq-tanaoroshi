//go:build !windows

package trash

import "errors"

// Move は未対応。一覧はどのOSでも使えるが、完全削除で代用すると戻せなくなるため失敗させる。
func Move(string) error {
	return errors.New("ごみ箱への移動はWindowsにのみ対応しています")
}
