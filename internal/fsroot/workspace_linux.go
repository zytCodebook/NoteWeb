package fsroot

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const rootedResolve = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_XDEV | unix.RESOLVE_NO_SYMLINKS

func preflightRoot(string) error { return nil }

func identify(file *os.File) (Identity, error) {
	var info unix.Stat_t
	err := unix.Fstat(int(file.Fd()), &info)
	return Identity{Volume: fmt.Sprintf("%x", info.Dev), File: fmt.Sprintf("%x", info.Ino)}, err
}

func checkRoot(file *os.File) error {
	how := unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: rootedResolve}
	fd, err := unix.Openat2(int(file.Fd()), ".", &how)
	if err != nil {
		return ErrBoundary
	}
	return unix.Close(fd)
}

func confirmPath(root *os.File, path string, file *os.File) error {
	// Check the assembled path from the registered root in case a traversed directory moved.
	how := unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: rootedResolve}
	fd, err := unix.Openat2(int(root.Fd()), path, &how)
	if err != nil {
		return ErrChanged
	}
	defer unix.Close(fd)
	var resolved, held unix.Stat_t
	if unix.Fstat(fd, &resolved) != nil || unix.Fstat(int(file.Fd()), &held) != nil ||
		resolved.Dev != held.Dev || resolved.Ino != held.Ino {
		return ErrChanged
	}
	return nil
}

func openChild(parent *os.File, entry fs.DirEntry, directory bool, volume string) (*os.File, error) {
	// O_PATH inspects the child without opening a device, pipe or other special file for I/O.
	how := unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC | unix.O_NOFOLLOW,
		Resolve: rootedResolve}
	fd, err := unix.Openat2(int(parent.Fd()), entry.Name(), &how)
	if errors.Is(err, unix.EXDEV) || errors.Is(err, unix.ELOOP) {
		return nil, ErrBoundary
	}
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	var metadata unix.Stat_t
	if err := unix.Fstat(fd, &metadata); err != nil {
		return nil, err
	}
	kind := metadata.Mode & unix.S_IFMT
	if kind == unix.S_IFLNK || fmt.Sprintf("%x", metadata.Dev) != volume || (!directory && metadata.Nlink != 1) {
		return nil, ErrBoundary
	}
	if (directory && kind != unix.S_IFDIR) || (!directory && kind != unix.S_IFREG) || entry.IsDir() != directory {
		return nil, fs.ErrNotExist
	}
	// Reopen the verified object by descriptor, without resolving the workspace name a second time.
	opened, err := unix.Open(fmt.Sprintf("/proc/self/fd/%d", fd), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var actual unix.Stat_t
	if err := unix.Fstat(opened, &actual); err != nil || actual.Dev != metadata.Dev || actual.Ino != metadata.Ino ||
		actual.Mode&unix.S_IFMT != kind || (!directory && actual.Nlink != 1) {
		unix.Close(opened)
		return nil, ErrChanged
	}
	return os.NewFile(uintptr(opened), filepath.Join(parent.Name(), entry.Name())), nil
}
