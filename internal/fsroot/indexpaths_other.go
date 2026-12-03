//go:build !linux && !windows

package fsroot

import (
	"devknowledge/internal/pathkey"
	"os"
)

func probeIndexRoot(*os.File) (pathkey.Codec, error) { return pathkey.Codec{}, ErrFoldUnconfirmed }
func confirmIndexDirectory(*os.File) error           { return ErrFoldUnconfirmed }
