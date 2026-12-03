//go:build !windows && !linux

package fsroot

import (
	"io/fs"
	"os"
)

func identify(*os.File) (Identity, error)          { return Identity{}, ErrBoundary }
func checkRoot(*os.File) error                     { return ErrBoundary }
func preflightRoot(string) error                   { return ErrBoundary }
func confirmPath(*os.File, string, *os.File) error { return ErrBoundary }
func openChild(*os.File, fs.DirEntry, bool, string) (*os.File, error) {
	return nil, ErrBoundary
}
