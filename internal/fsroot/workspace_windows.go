package fsroot

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const recallAttributes = windows.FILE_ATTRIBUTE_OFFLINE |
	windows.FILE_ATTRIBUTE_RECALL_ON_OPEN | windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
const blockedAttributes = windows.FILE_ATTRIBUTE_REPARSE_POINT | recallAttributes

func preflightRoot(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrPath
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil {
		return err
	}
	if attrs&blockedAttributes != 0 {
		return ErrBoundary
	}
	return nil
}

// The traversal retains its ancestor handles without delete sharing until verification finishes.
func confirmPath(*os.File, string, *os.File) error { return nil }

func identify(file *os.File) (Identity, error) {
	var id struct {
		Volume uint64
		File   [16]byte
	}
	err := windows.GetFileInformationByHandleEx(windows.Handle(file.Fd()), windows.FileIdInfo,
		(*byte)(unsafe.Pointer(&id)), uint32(unsafe.Sizeof(id)))
	return Identity{Volume: fmt.Sprintf("%016x", id.Volume), File: fmt.Sprintf("%x", id.File)}, err
}

func checkRoot(file *os.File) error {
	handle := windows.Handle(file.Fd())
	var filesystem [32]uint16
	var flags uint32
	volumeErr := windows.GetVolumeInformationByHandle(handle, nil, 0, nil, nil, &flags, &filesystem[0], uint32(len(filesystem)))
	const required = windows.FILE_SUPPORTS_OBJECT_IDS | windows.FILE_SUPPORTS_OPEN_BY_FILE_ID
	// A network mapping has no local volume GUID path.
	var path [32768]uint16
	const volumeNameGUID = 1
	n, err := windows.GetFinalPathNameByHandle(handle, &path[0], uint32(len(path)), volumeNameGUID)
	if err != nil || n == 0 || n >= uint32(len(path)) {
		// SMB providers can expose stable file IDs without a local volume GUID.
		// Admit only verifiable remote handles here; the editor treats them as read-only.
		n, err = windows.GetFinalPathNameByHandle(handle, &path[0], uint32(len(path)), 0)
		if err != nil || n == 0 || n >= uint32(len(path)) {
			return ErrBoundary
		}
		final := windows.UTF16ToString(path[:n])
		if !strings.HasPrefix(strings.ToUpper(final), `\\?\UNC\`) && !(Registration{Path: strings.TrimPrefix(final, `\\?\`)}).platformNetwork() {
			return ErrBoundary
		}
	} else if volumeErr != nil || flags&required != required || windows.UTF16ToString(filesystem[:]) != "NTFS" {
		return ErrBoundary
	}
	return checkAttributes(file, true)
}

func checkAttributes(file *os.File, directory bool) error {
	var data [2]uint32
	if err := windows.GetFileInformationByHandleEx(windows.Handle(file.Fd()), windows.FileAttributeTagInfo,
		(*byte)(unsafe.Pointer(&data)), uint32(unsafe.Sizeof(data))); err != nil {
		return err
	}
	if data[0]&(blockedAttributes|windows.FILE_ATTRIBUTE_DEVICE) != 0 {
		return ErrBoundary
	}
	if directory != (data[0]&windows.FILE_ATTRIBUTE_DIRECTORY != 0) {
		return fs.ErrNotExist
	}
	if !directory {
		var info windows.ByHandleFileInformation
		if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
			return err
		}
		if info.NumberOfLinks != 1 {
			return ErrBoundary
		}
	}
	return nil
}

func openChild(parent *os.File, entry fs.DirEntry, directory bool, volume string) (*os.File, error) {
	info, err := entry.Info()
	if err != nil {
		return nil, err
	}
	listed, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || listed.FileAttributes&recallAttributes != 0 {
		return nil, ErrBoundary
	}
	if listed.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return nil, inspectReparse(parent, entry.Name(), info)
	}
	if directory != info.IsDir() || (!directory && !info.Mode().IsRegular()) {
		return nil, fs.ErrNotExist
	}
	metadata, err := openRelativeWindows(parent, entry.Name(), windows.FILE_READ_ATTRIBUTES, windows.OBJ_DONT_REPARSE)
	if err != nil {
		return nil, err
	}
	defer metadata.Close()
	if err := checkAttributes(metadata, directory); err != nil {
		return nil, err
	}
	expected, err := identify(metadata)
	observed, statErr := metadata.Stat()
	if err != nil || statErr != nil || expected.Volume != volume || !os.SameFile(info, observed) {
		return nil, ErrChanged
	}
	file, err := openRelativeWindows(parent, entry.Name(), windows.FILE_GENERIC_READ, windows.OBJ_DONT_REPARSE)
	if err != nil {
		return nil, err
	}
	actual, err := identify(file)
	if err != nil || actual != expected {
		file.Close()
		return nil, ErrChanged
	}
	if err := checkAttributes(file, directory); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func openRelativeWindows(parent *os.File, entry string, access, attributes uint32) (*os.File, error) {
	name, err := windows.NewNTUnicodeString(entry)
	if err != nil {
		return nil, ErrPath
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(parent.Fd()), ObjectName: name, Attributes: attributes,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	// Type-neutral options work for both directories and files. Check the type on the handle.
	const options = windows.FILE_SYNCHRONOUS_IO_NONALERT | windows.FILE_OPEN_REPARSE_POINT | windows.FILE_OPEN_NO_RECALL
	// Withhold delete sharing while this handle participates in validation.
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle, access|windows.SYNCHRONIZE, &attrs, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.FILE_OPEN, options, 0, 0)
	if err == windows.STATUS_REPARSE_POINT_ENCOUNTERED {
		return nil, ErrBoundary
	}
	if code, ok := err.(windows.NTStatus); ok {
		err = code.Errno()
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), entry), nil
}

func inspectReparse(parent *os.File, name string, listed fs.FileInfo) error {
	// The final component is opened as the reparse object itself with recall disabled.
	file, err := openRelativeWindows(parent, name, windows.FILE_READ_ATTRIBUTES, 0)
	if err != nil {
		return ErrBoundary
	}
	defer file.Close()
	observed, err := file.Stat()
	if err != nil || !os.SameFile(listed, observed) {
		return ErrChanged
	}
	var attributes [2]uint32
	handle := windows.Handle(file.Fd())
	if windows.GetFileInformationByHandleEx(handle, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&attributes)), uint32(unsafe.Sizeof(attributes))) != nil ||
		attributes[0]&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || attributes[0]&recallAttributes != 0 {
		return ErrBoundary
	}
	var data [16 << 10]byte
	var size uint32
	if windows.DeviceIoControl(handle, windows.FSCTL_GET_REPARSE_POINT, nil, 0, &data[0], uint32(len(data)), &size, nil) != nil || size > uint32(len(data)) {
		return ErrBoundary
	}
	target := readReparseTarget(data[:size], attributes[1])
	if target == "" {
		return ErrBoundary
	}
	return &reparseTarget{target: target, directory: attributes[0]&windows.FILE_ATTRIBUTE_DIRECTORY != 0}
}

func readReparseTarget(data []byte, tag uint32) string {
	if len(data) < 16 || binary.LittleEndian.Uint32(data) != tag || int(binary.LittleEndian.Uint16(data[4:]))+8 != len(data) {
		return ""
	}
	start := 16
	switch tag {
	case windows.IO_REPARSE_TAG_MOUNT_POINT:
	case windows.IO_REPARSE_TAG_SYMLINK:
		if len(data) < 20 || binary.LittleEndian.Uint32(data[16:]) != 1 {
			return ""
		}
		start = 20
	default:
		return ""
	}
	offset := int(binary.LittleEndian.Uint16(data[8:]))
	length := int(binary.LittleEndian.Uint16(data[10:]))
	if offset%2 != 0 || length%2 != 0 || start+offset+length > len(data) {
		return ""
	}
	units := make([]uint16, length/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[start+offset+i*2:])
		if units[i] == 0 {
			return ""
		}
	}
	target := windows.UTF16ToString(units)
	if tag == windows.IO_REPARSE_TAG_MOUNT_POINT {
		target, _ = strings.CutPrefix(target, `\??\`)
		if len(filepath.VolumeName(target)) != 2 || !filepath.IsAbs(target) {
			return ""
		}
	} else if filepath.IsAbs(target) {
		return ""
	}
	return target
}
