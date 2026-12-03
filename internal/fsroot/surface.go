// Package fsroot reserves the workspace I/O boundary for Phase 1.
package fsroot

import (
	"io/fs"
	"os"
	"time"
)

// Assert the approved API floor without adding workspace access to Gate B.
var (
	_ func(string) (*os.Root, error) = os.OpenRoot
	_ rootSurface                    = (*os.Root)(nil)
)

type rootSurface interface {
	Open(string) (*os.File, error)
	Create(string) (*os.File, error)
	OpenFile(string, int, os.FileMode) (*os.File, error)
	Stat(string) (os.FileInfo, error)
	Lstat(string) (os.FileInfo, error)
	Mkdir(string, os.FileMode) error
	Remove(string) error
	OpenRoot(string) (*os.Root, error)
	Name() string
	Close() error
	FS() fs.FS
	Rename(string, string) error
	MkdirAll(string, os.FileMode) error
	RemoveAll(string) error
	ReadFile(string) ([]byte, error)
	WriteFile(string, []byte, os.FileMode) error
	Readlink(string) (string, error)
	Link(string, string) error
	Symlink(string, string) error
	Chmod(string, os.FileMode) error
	Chown(string, int, int) error
	Chtimes(string, time.Time, time.Time) error
	Lchown(string, int, int) error
}
