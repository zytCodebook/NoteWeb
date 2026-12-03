package fsroot

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestNTFSFoldSourcePolicy(t *testing.T) {
	system := make([]byte, ntfsTableSize)
	for i := 0; i < ntfsTableSize/2; i++ {
		binary.LittleEndian.PutUint16(system[i*2:], uint16(i))
	}
	wrong := bytes.Clone(system)
	wrong[2*'a'] = 'A'
	for _, tt := range []struct {
		name, filesystem string
		drive            uint32
		elevated         bool
		openErr          error
		data             []byte
		prefix           string
	}{
		{"direct", "NTFS", windows.DRIVE_FIXED, false, nil, system, "ntfs-upcase-sha256-"},
		{"permission fallback", "NTFS", windows.DRIVE_FIXED, false, &fs.PathError{Op: "open", Err: windows.ERROR_ACCESS_DENIED}, nil, "ntfs-rtlupcase-sha256-"},
		{"elevated denied", "NTFS", windows.DRIVE_FIXED, true, fs.ErrPermission, nil, ""},
		{"absent", "NTFS", windows.DRIVE_FIXED, false, fs.ErrNotExist, nil, ""},
		{"mismatch", "NTFS", windows.DRIVE_FIXED, false, nil, wrong, ""},
		{"short read", "NTFS", windows.DRIVE_FIXED, false, nil, system[:100], ""},
		{"remote", "NTFS", windows.DRIVE_REMOTE, false, fs.ErrPermission, nil, ""},
		{"unknown", "NTFS", windows.DRIVE_UNKNOWN, false, fs.ErrPermission, nil, ""},
		{"ReFS", "ReFS", windows.DRIVE_FIXED, false, fs.ErrPermission, nil, ""},
		{"exFAT", "exFAT", windows.DRIVE_FIXED, false, fs.ErrPermission, nil, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, err := confirmNTFSTable(tt.filesystem, tt.drive, func() (io.ReadCloser, error) {
				if tt.openErr != nil {
					return nil, tt.openErr
				}
				return io.NopCloser(bytes.NewReader(tt.data)), nil
			}, func() bool { return !tt.elevated }, func() ([]byte, error) { return system, nil })
			if tt.prefix == "" {
				if !errors.Is(err, ErrFoldUnconfirmed) {
					t.Fatalf("got %v, want ErrFoldUnconfirmed", err)
				}
			} else if err != nil || !strings.HasPrefix(c.Version().Fold, tt.prefix) {
				t.Fatalf("unexpected fold source: %+v %v", c.Version(), err)
			}
		})
	}
}

func TestNTFSDirectoryModeFailsClosed(t *testing.T) {
	if err := requireInsensitiveDirectory(0, nil); err != nil {
		t.Fatal(err)
	}
	for _, flags := range []uint32{1, 2, 0xffffffff} {
		if !errors.Is(requireInsensitiveDirectory(flags, nil), ErrFoldUnconfirmed) {
			t.Fatalf("nonzero case mode %#x was accepted", flags)
		}
	}
	if !errors.Is(requireInsensitiveDirectory(0, fs.ErrPermission), ErrFoldUnconfirmed) {
		t.Fatal("unreadable case mode was accepted")
	}
}

func TestNTFSNativeWorkspaceProfile(t *testing.T) {
	if !nonElevatedProcess() {
		t.Skip("requires a confirmed non-elevated Windows token")
	}
	reg, err := Resolve(t.TempDir())
	if err != nil {
		t.Skipf("requires a local NTFS fixture: %v", err)
	}
	c, err := reg.IndexProfile(t.Context())
	if err != nil {
		t.Skipf("native volume proof unavailable on this runner: %v", err)
	}
	t.Logf("non-elevated workspace: %s %s", c.Version().Profile, c.Version().Fold)
}

func TestNTFSCaseSensitiveChildRejectsIndex(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "sensitive")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	reg, err := Resolve(dir)
	if err != nil {
		t.Skipf("requires a local NTFS fixture: %v", err)
	}
	name, err := windows.UTF16PtrFromString(child)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES|windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Skipf("cannot acquire directory mode handle: %v", err)
	}
	defer windows.CloseHandle(handle)
	set := func(flags uint32) error {
		var status windows.IO_STATUS_BLOCK
		return windows.NtSetInformationFile(handle, &status, (*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags)), 71)
	}
	if err := set(1); err != nil {
		t.Skipf("runner cannot enable case sensitivity in the disposable directory: %v", err)
	}
	defer set(0)
	if err := reg.CheckIndexDirectories(context.Background()); !errors.Is(err, ErrFoldUnconfirmed) {
		t.Fatalf("reachable case-sensitive directory was not rejected: %v", err)
	}
	if _, err := reg.IndexProfile(t.Context()); !errors.Is(err, ErrFoldUnconfirmed) {
		t.Fatalf("workspace profile with case-sensitive child was not rejected: %v", err)
	}
}
