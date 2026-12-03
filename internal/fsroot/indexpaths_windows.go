package fsroot

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"unsafe"

	"devknowledge/internal/pathkey"
	"golang.org/x/sys/windows"
)

const ntfsTableSize = 2 * (1 << 16)

func probeIndexRoot(dir *os.File) (pathkey.Codec, error) {
	if err := confirmIndexDirectory(dir); err != nil {
		return pathkey.Codec{}, err
	}
	handle := windows.Handle(dir.Fd())
	var filesystem [32]uint16
	if err := windows.GetVolumeInformationByHandle(handle, nil, 0, nil, nil, nil, &filesystem[0], uint32(len(filesystem))); err != nil {
		return pathkey.Codec{}, ErrFoldUnconfirmed
	}
	var name [32768]uint16
	const volumeNameGUID = 1
	n, err := windows.GetFinalPathNameByHandle(handle, &name[0], uint32(len(name)), volumeNameGUID)
	if err != nil || n == 0 || n >= uint32(len(name)) {
		return pathkey.Codec{}, ErrFoldUnconfirmed
	}
	volume, _, ok := strings.Cut(windows.UTF16ToString(name[:n]), "}\\")
	if !ok || !strings.HasPrefix(volume, "\\\\?\\Volume{") {
		return pathkey.Codec{}, ErrFoldUnconfirmed
	}
	volume += "}\\"
	root, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return pathkey.Codec{}, ErrFoldUnconfirmed
	}
	return confirmNTFSTable(windows.UTF16ToString(filesystem[:]), windows.GetDriveType(root),
		func() (io.ReadCloser, error) { return os.Open(volume + "$UpCase") },
		nonElevatedProcess, systemUppercaseTable)
}

func confirmNTFSTable(filesystem string, drive uint32, open func() (io.ReadCloser, error),
	nonElevated func() bool, loadSystem func() ([]byte, error)) (pathkey.Codec, error) {
	if filesystem != "NTFS" || (drive != windows.DRIVE_FIXED && drive != windows.DRIVE_REMOVABLE &&
		drive != windows.DRIVE_CDROM && drive != windows.DRIVE_RAMDISK) {
		return pathkey.Codec{}, ErrFoldUnconfirmed
	}
	table, err := open()
	if err != nil {
		if !errors.Is(err, fs.ErrPermission) || !nonElevated() {
			return pathkey.Codec{}, ErrFoldUnconfirmed
		}
		system, err := loadSystem()
		if err != nil {
			return pathkey.Codec{}, ErrFoldUnconfirmed
		}
		return pathkey.NTFSSystem(system)
	}
	defer table.Close()
	data, err := io.ReadAll(io.LimitReader(table, ntfsTableSize+1))
	if err != nil || len(data) != ntfsTableSize {
		return pathkey.Codec{}, ErrFoldUnconfirmed
	}
	system, err := loadSystem()
	if err != nil || !bytes.Equal(data, system) {
		return pathkey.Codec{}, ErrFoldUnconfirmed
	}
	return pathkey.NTFS(data)
}

func nonElevatedProcess() bool {
	var elevation, length uint32
	err := windows.GetTokenInformation(windows.GetCurrentProcessToken(), windows.TokenElevation,
		(*byte)(unsafe.Pointer(&elevation)), uint32(unsafe.Sizeof(elevation)), &length)
	return err == nil && length == uint32(unsafe.Sizeof(elevation)) && elevation == 0
}

var systemUppercaseTable = sync.OnceValues(func() ([]byte, error) {
	uppercase := windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlUpcaseUnicodeChar")
	if uppercase.Find() != nil {
		return nil, ErrFoldUnconfirmed
	}
	data := make([]byte, ntfsTableSize)
	for unit := 0; unit < 1<<16; unit++ {
		value, _, _ := uppercase.Call(uintptr(unit))
		binary.LittleEndian.PutUint16(data[unit*2:], uint16(value))
	}
	return data, nil
})

func confirmIndexDirectory(dir *os.File) error {
	const fileCaseSensitiveInformation = 71
	var flags uint32
	var status windows.IO_STATUS_BLOCK
	err := windows.NtQueryInformationFile(windows.Handle(dir.Fd()), &status, (*byte)(unsafe.Pointer(&flags)),
		uint32(unsafe.Sizeof(flags)), fileCaseSensitiveInformation)
	return requireInsensitiveDirectory(flags, err)
}

func requireInsensitiveDirectory(flags uint32, err error) error {
	if err != nil || flags != 0 {
		return ErrFoldUnconfirmed
	}
	return nil
}
