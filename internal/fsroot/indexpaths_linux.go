package fsroot

import (
	"os"

	"devknowledge/internal/pathkey"
	"golang.org/x/sys/unix"
)

func probeIndexRoot(dir *os.File) (pathkey.Codec, error) {
	return pathkey.ByteExact(), confirmIndexDirectory(dir)
}

func confirmIndexDirectory(dir *os.File) error {
	var fs unix.Statfs_t
	fd := int(dir.Fd())
	const extSuperMagic = 0xef53
	const caseFoldFlag = 0x40000000
	if unix.Fstatfs(fd, &fs) != nil || fs.Type != extSuperMagic {
		return ErrFoldUnconfirmed
	}
	flags, err := unix.IoctlGetInt(fd, unix.FS_IOC_GETFLAGS)
	if err != nil || flags&caseFoldFlag != 0 {
		return ErrFoldUnconfirmed
	}
	return nil
}
