package fsroot

import "golang.org/x/sys/unix"

func (r Registration) platformNetwork() bool {
	var info unix.Statfs_t
	if unix.Statfs(r.Path, &info) != nil {
		return false
	}
	switch uint32(info.Type) {
	case unix.NFS_SUPER_MAGIC, unix.CIFS_SUPER_MAGIC, unix.SMB2_SUPER_MAGIC, unix.CODA_SUPER_MAGIC, unix.AFS_SUPER_MAGIC, unix.V9FS_MAGIC:
		return true
	}
	return false
}
