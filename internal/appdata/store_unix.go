//go:build !windows

package appdata

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func privateDirectory(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	var info unix.Stat_t
	if err := unix.Lstat(path, &info); err != nil {
		return err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFDIR || info.Mode&0077 != 0 || info.Uid != uint32(os.Geteuid()) {
		return os.ErrPermission
	}
	return nil
}

func lockFile(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrBusy
	}
	if err != nil {
		return errors.New("cannot lock the application data directory")
	}
	return nil
}

func publish(root *os.Root, from, to string) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := root.Rename(from, to); err != nil {
		return err
	}
	return dir.Sync()
}
