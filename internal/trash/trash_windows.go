//go:build amd64 || arm64

// 32bit版WindowsはSHFILEOPSTRUCTの詰め方が異なるため対象外。

package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var shFileOperation = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

const (
	foDelete = 3

	fofNoConfirmation  = 0x0010
	fofAllowUndo       = 0x0040
	fofWantNukeWarning = 0x4000
)

type shFileOpStruct struct {
	hwnd          uintptr
	fn            uint32
	from          *uint16
	to            *uint16
	flags         uint16
	aborted       int32
	nameMappings  uintptr
	progressTitle *uint16
}

// Move はpathをごみ箱へ移す。
//
// ごみ箱に入らない大きさなどで完全削除になる場合は、Windowsが確認ダイアログを出す。
// FOF_WANTNUKEWARNINGを外すと、確認なしで完全削除されてしまう。
func Move(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("絶対パスではありません: %s", path)
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	from, err := windows.UTF16FromString(filepath.Clean(path))
	if err != nil {
		return err
	}
	from = append(from, 0) // 複数パスを渡せる形式なので、末尾に終端がもう1つ要る

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	op := shFileOpStruct{
		fn:    foDelete,
		from:  &from[0],
		flags: fofAllowUndo | fofNoConfirmation | fofWantNukeWarning,
	}
	code, _, _ := shFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(from)
	if op.aborted != 0 {
		return errors.New("削除が中止されました")
	}
	if code != 0 {
		return fmt.Errorf("ごみ箱へ移せませんでした（SHFileOperation: 0x%X）。他のアプリが開いていないか確認してください", code)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("ごみ箱へ移した後もフォルダーが残っています")
	}
	return nil
}
