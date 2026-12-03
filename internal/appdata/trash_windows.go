package appdata

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func flushTrashDirectory(*os.Root, string) error { return nil }

func publishTrashFile(dir *os.Root, from, to string) error {
	old, err := windows.UTF16PtrFromString(filepath.Join(dir.Name(), from))
	if err != nil {
		return err
	}
	next, err := windows.UTF16PtrFromString(filepath.Join(dir.Name(), to))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(old, next, windows.MOVEFILE_WRITE_THROUGH)
}
