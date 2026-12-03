package fsroot

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func privatePayload(file *os.File) bool {
	sd, err := windows.GetSecurityInfo(windows.Handle(file.Fd()), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil || dacl.AceCount == 0 {
		return false
	}
	var currentUser bool
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) != nil || ace == nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return false
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if sid.Equals(user.User.Sid) {
			currentUser = true
		} else if !sid.IsWellKnown(windows.WinLocalSystemSid) {
			return false
		}
	}
	return currentUser
}

func pinMutationParent(r Registration, name string) (*os.File, func(), error) {
	root, exact, err := openRoot(r.Path)
	if err != nil {
		return nil, nil, ErrUnavailable
	}
	defer root.Close()
	defer exact.Close()
	base, err := windows.UTF16PtrFromString("\\\\?\\" + r.Path)
	if err != nil {
		return nil, nil, ErrPath
	}
	handle, err := windows.CreateFile(base, windows.FILE_GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_OPEN_NO_RECALL, 0)
	if err != nil {
		return nil, nil, ErrDurability
	}
	parent := os.NewFile(uintptr(handle), ".")
	pins := []*os.File{parent}
	release := func() {
		for i := len(pins) - 1; i >= 0; i-- {
			pins[i].Close()
		}
	}
	id, err := identify(parent)
	if err != nil || id != r.Identity || checkRoot(parent) != nil {
		release()
		return nil, nil, ErrUnavailable
	}
	parts := strings.Split(name, "/")
	for _, segment := range parts[:len(parts)-1] {
		child, err := lookupChild(parent, segment, true, id.Volume)
		if err != nil {
			release()
			if errors.Is(err, fs.ErrNotExist) {
				return nil, nil, err
			}
			return nil, nil, ErrDurability
		}
		pins = append(pins, child)
		parent = child
	}
	return parent, release, nil
}

func (r Registration) mutateSource(name string, expected Snapshot, target Registration, to string, trash bool, before func() error) error {
	if !IsMarkdown(name) || ValidateRelative(name, false) != nil || (to != "" && ValidateRelative(to, false) != nil) {
		return ErrPath
	}
	if !r.WriteSupported() {
		return ErrDurability
	}
	if err := r.checkMutationSource(name, expected); err != nil {
		return err
	}
	parent, release, err := pinMutationParent(r, name)
	if err != nil {
		return err
	}
	defer release()

	var dest *os.File
	if to != "" {
		if trash && r.Identity.Volume != target.Identity.Volume {
			return ErrTrashCopyRequired
		}
		var closeDest func()
		dest, closeDest, err = pinMutationParent(target, to)
		if err != nil {
			return err
		}
		defer closeDest()
	}
	access := uint32(windows.FILE_GENERIC_READ | windows.DELETE)
	if trash {
		access |= windows.FILE_WRITE_DATA // Required for the pre-move FlushFileBuffers.
	}
	file, err := nativeRelative(parent, path.Base(name), access, windows.FILE_SHARE_READ, windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrReparse) {
		return &RevisionConflict{}
	}
	if trash && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return ErrTrashCopyRequired
	}
	if err != nil {
		return fmt.Errorf("%w: source guard: %v", ErrDurability, err)
	}
	defer file.Close()
	if checkAttributes(file, false) != nil {
		return &RevisionConflict{}
	}
	actual, _, err := readSnapshot(file)
	if err != nil || actual != expected {
		return &RevisionConflict{Revision: actual.Revision}
	}
	names, err := parent.Readdirnames(-1)
	if err != nil {
		return ErrDurability
	}
	exact := false
	for _, entry := range names {
		exact = exact || entry == path.Base(name)
	}
	if !exact {
		return &RevisionConflict{}
	}
	if trash {
		if !privatePayload(file) {
			return ErrTrashCopyRequired
		}
		if !mainStreamOnly(file) {
			return ErrDurability
		}
		if err := file.Sync(); err != nil {
			return ErrDurability
		}
		if err := before(); err != nil {
			return err
		}
	}
	if dest != nil {
		err := renameUnused(file, dest, path.Base(to))
		switch {
		case errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) && trash:
			return ErrTrashCopyRequired
		case errors.Is(err, fs.ErrExist), errors.Is(err, windows.ERROR_ALREADY_EXISTS), errors.Is(err, windows.ERROR_FILE_EXISTS):
			current, _, _ := target.Snapshot(to)
			return &RevisionConflict{Revision: current.Revision}
		case err != nil:
			return fmt.Errorf("%w: guarded move: %v", ErrDurability, err)
		}
		return nil
	}
	// A copied Markdown payload cannot represent alternate data streams.
	if !mainStreamOnly(file) {
		return ErrDurability
	}
	flags := uint32(windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_POSIX_SEMANTICS)
	if err := windows.SetFileInformationByHandle(windows.Handle(file.Fd()), windows.FileDispositionInfoEx,
		(*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags))); err != nil {
		return fmt.Errorf("%w: guarded disposition: %v", ErrDurability, err)
	}
	return nil
}

func mainStreamOnly(file *os.File) bool {
	var stream [512]uint64
	err := windows.GetFileInformationByHandleEx(windows.Handle(file.Fd()), windows.FileStreamInfo,
		(*byte)(unsafe.Pointer(&stream[0])), uint32(unsafe.Sizeof(stream)))
	return err == nil && uint32(stream[0]) == 0
}

func (r Registration) guardRestoredMarkdown(name string, expected Snapshot) (func(), error) {
	if err := r.checkMutationSource(name, expected); err != nil {
		return nil, err
	}
	parent, release, err := pinMutationParent(r, name)
	if err != nil {
		return nil, err
	}
	file, err := nativeRelative(parent, path.Base(name), windows.FILE_GENERIC_READ, windows.FILE_SHARE_READ,
		windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		release()
		return nil, ErrDurability
	}
	closeAll := func() { file.Close(); release() }
	if checkAttributes(file, false) != nil {
		closeAll()
		return nil, ErrDurability
	}
	actual, _, err := readSnapshot(file)
	if err != nil || actual != expected {
		closeAll()
		return nil, &RevisionConflict{Revision: actual.Revision, Recovery: true}
	}
	return closeAll, nil
}
