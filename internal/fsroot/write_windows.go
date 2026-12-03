package fsroot

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (r Registration) platformWritable() bool { return r.Available() }

func (r Registration) platformNetwork() bool {
	volume, err := windows.UTF16PtrFromString(filepath.VolumeName(r.Path) + `\`)
	return err == nil && windows.GetDriveType(volume) == windows.DRIVE_REMOTE
}

func nativeRelative(parent *os.File, name string, access, sharing, disposition, kind uint32) (*os.File, error) {
	ntName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, ErrPath
	}
	attrs := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(parent.Fd()), ObjectName: ntName, Attributes: windows.OBJ_DONT_REPARSE}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	options := kind | windows.FILE_SYNCHRONOUS_IO_NONALERT
	if disposition != windows.FILE_CREATE {
		options |= windows.FILE_OPEN_REPARSE_POINT | windows.FILE_OPEN_NO_RECALL
	}
	// An exclusive create cannot open an existing entry. In particular, a
	// directory create does not accept the options for opening an existing file.
	err = windows.NtCreateFile(&handle, access|windows.SYNCHRONIZE, &attrs, &status, nil, 0,
		sharing, disposition, options, 0, 0)
	if err == windows.STATUS_REPARSE_POINT_ENCOUNTERED {
		return nil, ErrReparse
	}
	if status, ok := err.(windows.NTStatus); ok {
		err = status.Errno()
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), name), nil
}

func renameUnused(file, parent *os.File, name string) error {
	type renameInfo struct {
		flags  uint32
		root   windows.Handle
		length uint32
		name   [1]uint16
	}
	units, err := windows.UTF16FromString(name)
	if err != nil {
		return err
	}
	var layout renameInfo
	size := int(unsafe.Offsetof(layout.name)) + len(units)*2
	if size < int(unsafe.Sizeof(layout)) {
		size = int(unsafe.Sizeof(layout))
	}
	buf := make([]byte, size)
	info := (*renameInfo)(unsafe.Pointer(&buf[0]))
	info.root, info.length = windows.Handle(parent.Fd()), uint32((len(units)-1)*2)
	copy(unsafe.Slice(&info.name[0], len(units)), units)
	var status windows.IO_STATUS_BLOCK
	err = windows.NtSetInformationFile(windows.Handle(file.Fd()), &status, &buf[0], uint32(len(buf)), windows.FileRenameInformation)
	if code, ok := err.(windows.NTStatus); ok {
		return code.Errno()
	}
	return err
}

func deleteHeld(file *os.File) {
	remove := byte(1)
	// Only remove the guarded file object. Never clean up by reopening its pathname.
	_ = windows.SetFileInformationByHandle(windows.Handle(file.Fd()), windows.FileDispositionInfo, &remove, 1)
}

func workspaceTempName(suffix string) string {
	var id [16]byte
	rand.Read(id[:])
	return ".devknowledge-" + hex.EncodeToString(id[:]) + suffix
}

func (r Registration) publishWorkspace(name string, before *Snapshot, data []byte, operation string, commit func() error, asset *Identity, prepared func(Identity) error) error {
	root, dir, err := openRoot(r.Path)
	if err != nil {
		return ErrUnavailable
	}
	defer root.Close()
	defer dir.Close()
	rootPath, err := windows.UTF16PtrFromString(`\\?\` + r.Path)
	if err != nil {
		return ErrPath
	}
	guard, err := windows.CreateFile(rootPath, windows.FILE_GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_OPEN_NO_RECALL, 0)
	if err != nil {
		return ErrDurability
	}
	dir = os.NewFile(uintptr(guard), ".")
	defer dir.Close()
	identity, err := identify(dir)
	if err != nil || identity != r.Identity || checkRoot(dir) != nil {
		return ErrUnavailable
	}
	segments := strings.Split(name, "/")
	for i, segment := range segments[:len(segments)-1] {
		child, err := lookupChild(dir, segment, true, identity.Volume)
		if errors.Is(err, fs.ErrNotExist) && asset != nil && i == len(segments)-2 && segment == "assets" {
			child, err = nativeRelative(dir, segment, windows.FILE_GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
				windows.FILE_CREATE, windows.FILE_DIRECTORY_FILE)
		}
		if err != nil {
			var reparse *reparseTarget
			if errors.As(err, &reparse) {
				if r.containsReparseTarget(strings.Join(segments[:i], "/"), reparse) {
					return ErrReparse
				}
				return ErrBoundary
			}
			return err
		}
		defer child.Close()
		if err := checkAttributes(child, true); err != nil {
			return err
		}
		dir = child
	}
	base := path.Base(name)
	tmp, err := nativeRelative(dir, workspaceTempName(".tmp"), windows.FILE_GENERIC_WRITE|windows.FILE_GENERIC_READ|windows.DELETE,
		windows.FILE_SHARE_READ, windows.FILE_CREATE, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return fmt.Errorf("%w: stage: %v", ErrDurability, err)
	}
	defer tmp.Close()
	installed := false
	defer func() {
		if !installed {
			deleteHeld(tmp)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("%w: write stage: %v", ErrDurability, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("%w: flush stage: %v", ErrDurability, err)
	}
	if prepared != nil {
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			return ErrDurability
		}
		verified, _, err := readSnapshot(tmp)
		if err != nil || verified.Revision != Revision(data) {
			return ErrDurability
		}
		if err := prepared(verified.Identity); err != nil {
			return err
		}
	}
	if commit != nil {
		if err := commit(); err != nil {
			return err
		}
	}
	if before == nil {
		if asset != nil {
			*asset, err = identify(tmp)
			if err != nil {
				return ErrDurability
			}
		}
		if err := renameUnused(tmp, dir, base); err != nil {
			if errors.Is(err, fs.ErrExist) || errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
				current, _, _ := r.Snapshot(name)
				return &RevisionConflict{Revision: current.Revision}
			}
			return fmt.Errorf("%w: publish unused name: %v", ErrDurability, err)
		}
		installed = true
		return nil
	}
	// Snapshot lookup is exact-name and no-follow. The second open acquires the
	// write/delete exclusion and must refer to the original file object.
	if err := r.checkTarget(name, before); err != nil {
		return err
	}
	old, err := nativeRelative(dir, base, windows.FILE_GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ,
		windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
	if errors.Is(err, fs.ErrNotExist) {
		return &RevisionConflict{}
	}
	if err != nil {
		return fmt.Errorf("%w: acquire target guard: %v", ErrDurability, err)
	}
	defer old.Close()
	if err := checkAttributes(old, false); err != nil {
		return err
	}
	observed, _, err := readSnapshot(old)
	if err != nil || observed != *before {
		return &RevisionConflict{Revision: observed.Revision}
	}
	if err := verifyReplacementMetadata(old, tmp); err != nil {
		return err
	}
	// Classic rename by handle keeps the old object protected and preserves it
	// under a recovery name. Both renames are no-replace, even if a different
	// process claims the canonical name between them.
	recovery := workspaceTempName(".recover")
	if operation != "" {
		recovery = ".devknowledge-" + operation + ".recover"
	}
	if err := renameUnused(old, dir, recovery); err != nil {
		return fmt.Errorf("%w: preserve guarded target: %v", ErrDurability, err)
	}
	if err := verifyReplacementMetadata(old, tmp); err != nil {
		if renameUnused(old, dir, base) != nil {
			return &RevisionConflict{Recovery: true}
		}
		return err
	}
	if err := renameUnused(tmp, dir, base); err != nil {
		if renameUnused(old, dir, base) != nil {
			current, _, _ := r.Snapshot(name)
			return &RevisionConflict{Revision: current.Revision, Recovery: true}
		}
		return fmt.Errorf("%w: publish replacement: %v", ErrDurability, err)
	}
	installed = true
	deleteHeld(old)
	return nil
}

func (r Registration) GuardImage(name, hash string) (func(), error) {
	exact, err := r.open(name, false)
	if err != nil {
		return nil, err
	}
	defer exact.Close()
	pathName, err := windows.UTF16PtrFromString(`\\?\` + filepath.Join(r.Path, filepath.FromSlash(name)))
	if err != nil {
		return nil, ErrPath
	}
	handle, err := windows.CreateFile(pathName, windows.FILE_GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_OPEN_NO_RECALL, 0)
	if err != nil {
		return nil, ErrDurability
	}
	guard := os.NewFile(uintptr(handle), name)
	id, idErr := identify(exact)
	actual, actualErr := identify(guard)
	if idErr != nil || actualErr != nil || id != actual || checkAttributes(guard, false) != nil {
		guard.Close()
		return nil, ErrDurability
	}
	data, err := io.ReadAll(io.LimitReader(guard, MaxImageBytes+1))
	if err != nil || len(data) > MaxImageBytes || Revision(data) != hash {
		guard.Close()
		return nil, ErrChanged
	}
	return func() { guard.Close() }, nil
}

func verifyReplacementMetadata(old, next *os.File) error {
	oldHandle, newHandle := windows.Handle(old.Fd()), windows.Handle(next.Fd())
	var info windows.ByHandleFileInformation
	const normal = windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_NORMAL
	if windows.GetFileInformationByHandle(oldHandle, &info) != nil || info.FileAttributes&^normal != 0 {
		return fmt.Errorf("%w: target attributes", ErrDurability)
	}
	var streams [512]uint64
	if err := windows.GetFileInformationByHandleEx(oldHandle, windows.FileStreamInfo, (*byte)(unsafe.Pointer(&streams[0])), uint32(unsafe.Sizeof(streams))); err != nil && !errors.Is(err, windows.ERROR_HANDLE_EOF) {
		return fmt.Errorf("%w: scan target streams: %v", ErrDurability, err)
	}
	if *(*uint32)(unsafe.Pointer(&streams[0])) != 0 {
		return fmt.Errorf("%w: target has additional streams", ErrDurability)
	}
	const security = windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION
	oldACL, err := windows.GetSecurityInfo(oldHandle, windows.SE_FILE_OBJECT, security)
	if err != nil {
		return fmt.Errorf("%w: target security descriptor: %v", ErrDurability, err)
	}
	newACL, err := windows.GetSecurityInfo(newHandle, windows.SE_FILE_OBJECT, security)
	if err != nil || oldACL.String() != newACL.String() {
		return fmt.Errorf("%w: replacement security descriptor: %v", ErrDurability, err)
	}
	if err := windows.SetFileTime(newHandle, &info.CreationTime, nil, nil); err != nil {
		return fmt.Errorf("%w: retain creation time: %v", ErrDurability, err)
	}
	if err := next.Sync(); err != nil {
		return fmt.Errorf("%w: flush replacement: %v", ErrDurability, err)
	}
	return nil
}
