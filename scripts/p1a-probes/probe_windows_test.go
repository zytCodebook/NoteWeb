//go:build p1aprobes

package probes

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"
	"unsafe"

	"devknowledge/internal/fsroot"

	"golang.org/x/sys/windows"
)

func probeSystemFold(t *testing.T, a, b string, fsEqual bool) {
	t.Helper()
	left, err := windows.UTF16PtrFromString(a)
	require(t, err)
	right, err := windows.UTF16PtrFromString(b)
	require(t, err)
	compare := windows.NewLazySystemDLL("kernel32.dll").NewProc("CompareStringOrdinal")
	result, _, err := compare.Call(uintptr(unsafe.Pointer(left)), ^uintptr(0), uintptr(unsafe.Pointer(right)), ^uintptr(0), 1)
	if result == 0 {
		t.Fatalf("CompareStringOrdinal: %v", err)
	}
	if (result == 2) != fsEqual {
		t.Errorf("CompareStringOrdinal equality=%t; volume equality=%t", result == 2, fsEqual)
	}
}

func windowsUpperTable(t *testing.T) []byte {
	t.Helper()
	upcase := windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlUpcaseUnicodeChar")
	require(t, upcase.Find())
	encoded := make([]byte, 2*(1<<16))
	for index := 0; index < len(encoded)/2; index++ {
		value, _, _ := upcase.Call(uintptr(index))
		binary.LittleEndian.PutUint16(encoded[index*2:], uint16(value))
	}
	return encoded
}

func TestWindowsUpperTableCandidate(t *testing.T) {
	encoded := windowsUpperTable(t)
	uppercase := func(unit rune) uint16 {
		return binary.LittleEndian.Uint16(encoded[int(unit)*2:])
	}
	t.Logf("Windows system uppercase table SHA-256 %x", sha256.Sum256(encoded))
	root := t.TempDir()
	checked := 0
	for value := rune(0); value < rune(len(encoded)/2); value++ {
		mapped := uppercase(value)
		// Also check mappings present only in Go's Unicode data.
		for _, other := range []rune{rune(mapped), unicode.ToUpper(value)} {
			if value == other || other > 0xffff || !validCaseFixture(value) || !validCaseFixture(other) {
				continue
			}
			original := filepath.Join(root, fmt.Sprintf("%04x-%c.md", value, value))
			lookup := filepath.Join(root, fmt.Sprintf("%04x-%c.md", value, other))
			require(t, os.WriteFile(original, []byte("fixture"), 0600))
			info, err := os.Stat(original)
			require(t, err)
			alias, err := os.Stat(lookup)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			volumeEqual := err == nil && os.SameFile(info, alias)
			tableEqual := mapped == uppercase(other)
			if volumeEqual != tableEqual {
				t.Errorf("U+%04X and U+%04X: system table equality=%t; NTFS equality=%t", value, other, tableEqual, volumeEqual)
			}
			checked++
			if mapped == uint16(unicode.ToUpper(value)) {
				break
			}
		}
	}
	t.Logf("compared %d BMP case pairs", checked)
}

// This opt-in probe compares equivalence classes, including characters left
// unchanged by both the Windows and Go candidate tables. It creates files only
// in a disposable directory on the volume selected by TEMP.
func TestWindowsNTFSBMPConformance(t *testing.T) {
	if os.Getenv("DK_P1A_PROBE_NTFS_BMP") != "1" {
		t.Skip("set DK_P1A_PROBE_NTFS_BMP=1 to run the full BMP fixture")
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("run with a non-elevated token")
	}
	dir := t.TempDir()
	volume, _, sensitive := probeDirectoryIdentity(t, dir)
	if sensitive {
		t.Fatal("fixture directory must be case-insensitive")
	}
	t.Logf("volume GUID path SHA-256 %x", sha256.Sum256([]byte(strings.ToLower(volume))))
	start := time.Now()
	encoded := windowsUpperTable(t)
	seen := make(map[uint16]rune)
	fixturePath := func(unit rune) string {
		// The common prefix makes the component too long to be an 8.3 alias.
		return filepath.Join(dir, "DK-BMP-identity-"+string(unit)+"-probe.md")
	}
	created, aliases := 0, 0
	for unit := rune(0); unit <= 0xffff; unit++ {
		if !validCaseFixture(unit) {
			continue
		}
		folded := binary.LittleEndian.Uint16(encoded[int(unit)*2:])
		previous, seenClass := seen[folded]
		path := fixturePath(unit)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			require(t, file.Close())
			if seenClass {
				t.Fatalf("candidate merged U+%04X with distinct entry U+%04X", unit, previous)
			}
			seen[folded] = unit
			created++
			continue
		}
		if !errors.Is(err, fs.ErrExist) {
			t.Fatalf("create U+%04X: %v", unit, err)
		}
		if !seenClass {
			t.Fatalf("candidate missed an existing NTFS equivalence for U+%04X", unit)
		}
		actual, err := os.Stat(path)
		require(t, err)
		expected, err := os.Stat(fixturePath(previous))
		require(t, err)
		if !os.SameFile(actual, expected) {
			t.Fatalf("U+%04X resolved to a different entry from candidate U+%04X", unit, previous)
		}
		aliases++
	}
	t.Logf("%d BMP characters: %d distinct entries, %d verified aliases in %s", created+aliases, created, aliases, time.Since(start).Round(time.Millisecond))
}

func TestWindowsReadEnumeratedSpelling(t *testing.T) {
	dir := t.TempDir()
	fixtures := map[string]string{
		"Note.md": "note",
		"ᲀ.md":    "first Cyrillic name",
		"В.md":    "second Cyrillic name",
		"𐐨.md":    "first supplementary-plane name",
		"𐐀.md":    "second supplementary-plane name",
	}
	for name, body := range fixtures {
		file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		require(t, err)
		_, writeErr := file.WriteString(body)
		require(t, file.Close())
		require(t, writeErr)
	}
	root, err := os.OpenRoot(dir)
	require(t, err)
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	require(t, err)
	if len(entries) != len(fixtures) {
		t.Fatalf("expected %d fixture entries, got %d", len(fixtures), len(entries))
	}
	for _, entry := range entries {
		want, known := fixtures[entry.Name()]
		if !known {
			t.Fatalf("directory returned unexpected spelling %q", entry.Name())
		}
		info, err := entry.Info()
		require(t, err)
		if !info.Mode().IsRegular() {
			t.Fatalf("fixture %q is not a regular file", entry.Name())
		}
		body, err := root.ReadFile(entry.Name())
		require(t, err)
		if string(body) != want {
			t.Fatalf("enumerated name %q opened a different entry", entry.Name())
		}
	}
	t.Log("rooted reads distinguished all enumerated entries without using a fold table")
}

func TestWindowsRegisteredRootVolumeBinding(t *testing.T) {
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("run this probe with a non-elevated token")
	}
	rootPath := t.TempDir()
	nested := filepath.Join(rootPath, "nested")
	require(t, os.Mkdir(nested, 0700))
	rootVolume, rootID, rootCaseSensitive := probeDirectoryIdentity(t, rootPath)
	nestedVolume, nestedID, nestedCaseSensitive := probeDirectoryIdentity(t, nested)
	if rootVolume != nestedVolume || rootID.VolumeSerialNumber != nestedID.VolumeSerialNumber || rootID.FileID == nestedID.FileID {
		t.Fatal("fixture directories did not report distinct identities on the same volume")
	}
	t.Logf("volume GUID path SHA-256 %x", sha256.Sum256([]byte(strings.ToLower(rootVolume))))
	t.Logf("non-elevated NTFS handle queries succeeded: same volume, different directory IDs; case-sensitive flags root=%t nested=%t", rootCaseSensitive, nestedCaseSensitive)
	if rootCaseSensitive || nestedCaseSensitive {
		t.Fatal("fixture requires case-insensitive directories")
	}
	t.Run("case-sensitive-child", func(t *testing.T) {
		child := filepath.Join(rootPath, "case-sensitive")
		require(t, makePrivateDir(child))
		name, err := windows.UTF16PtrFromString(child)
		require(t, err)
		const fileDeleteChild = 0x40
		// On a directory FILE_WRITE_DATA and FILE_APPEND_DATA allow creating files and subdirectories.
		access := uint32(windows.FILE_WRITE_ATTRIBUTES | windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | fileDeleteChild)
		h, err := windows.CreateFile(name, access,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if errors.Is(err, fs.ErrPermission) {
			t.Skipf("cannot open the disposable child with the access needed to set case sensitivity: %v", err)
		}
		require(t, err)
		defer windows.CloseHandle(h)
		var status windows.IO_STATUS_BLOCK
		flags := uint32(caseSensitiveDirectory)
		err = windows.NtSetInformationFile(h, &status, (*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags)), fileCaseSensitiveInformation)
		if errors.Is(err, windows.STATUS_ACCESS_DENIED) || errors.Is(err, windows.STATUS_NOT_SUPPORTED) {
			t.Skipf("cannot enable case sensitivity on the disposable child: %v", err)
		}
		require(t, err)
		volume, _, sensitive := probeDirectoryIdentity(t, child)
		if volume != rootVolume || !sensitive {
			t.Fatal("the child did not report its case-sensitive mode on the same NTFS volume")
		}
		t.Log("case-sensitive child reported a different case mode from its parent on the same volume")
	})

	candidate := windowsUpperTable(t)
	metadata, err := os.Open(rootVolume + `$UpCase`)
	if errors.Is(err, fs.ErrPermission) {
		registration, resolveErr := fsroot.Resolve(rootPath)
		require(t, resolveErr)
		if _, probeErr := registration.VisitIndexPaths(t.Context(), nil); !errors.Is(probeErr, fsroot.ErrFoldUnconfirmed) {
			t.Fatalf("application probe should fail closed: %v", probeErr)
		}
		t.Log("runtime fold unconfirmed: ordinary read of the handle-bound NTFS $UpCase was denied")
		return
	}
	require(t, err)
	defer metadata.Close()
	actual, err := io.ReadAll(io.LimitReader(metadata, int64(len(candidate)+1)))
	require(t, err)
	if !bytes.Equal(actual, candidate) {
		t.Log("runtime fold mismatch: the volume's table differs from the candidate")
		return
	}
	t.Log("runtime fold matched: the volume's full table equals the system candidate")
}

type probeFileID struct {
	VolumeSerialNumber uint64
	FileID             [16]byte
}

const (
	fileCaseSensitiveInformation = 71
	caseSensitiveDirectory       = 1
)

func probeDirectoryIdentity(t *testing.T, path string) (string, probeFileID, bool) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	require(t, err)
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	require(t, err)
	defer windows.CloseHandle(h)

	var fsName [32]uint16
	require(t, windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, nil, &fsName[0], uint32(len(fsName))))
	if windows.UTF16ToString(fsName[:]) != "NTFS" {
		t.Fatal("fixture is not on NTFS")
	}
	var finalPath [32768]uint16
	const volumeNameGUID = 1
	n, err := windows.GetFinalPathNameByHandle(h, &finalPath[0], uint32(len(finalPath)), volumeNameGUID)
	require(t, err)
	if n >= uint32(len(finalPath)) {
		t.Fatal("final path exceeded the Win32 buffer")
	}
	final := windows.UTF16ToString(finalPath[:n])
	volume, _, ok := strings.Cut(final, `}\`)
	if !ok || !strings.HasPrefix(volume, `\\?\Volume{`) {
		t.Fatal("directory handle did not resolve to a volume GUID path")
	}
	var id probeFileID
	require(t, windows.GetFileInformationByHandleEx(h, windows.FileIdInfo, (*byte)(unsafe.Pointer(&id)), uint32(unsafe.Sizeof(id))))
	var status windows.IO_STATUS_BLOCK
	var flags uint32
	require(t, windows.NtQueryInformationFile(h, &status, (*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags)), fileCaseSensitiveInformation))
	return volume + `}\`, id, flags&caseSensitiveDirectory != 0
}

func validCaseFixture(value rune) bool {
	return value > 31 && (value < 0xd800 || value > 0xdfff) && !strings.ContainsRune(`<>:"/\|?*`, value)
}

func probeBoundary(t *testing.T, root *os.Root, rootPath, sibling string) {
	t.Helper()
	api := workspaceGateway(t, rootPath)
	t.Run("junction", func(t *testing.T) {
		junction := filepath.Join(rootPath, "junction")
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			`New-Item -ItemType Junction -Path $env:DK_PROBE_JUNCTION -Target $env:DK_PROBE_TARGET -ErrorAction Stop | Out-Null`)
		cmd.Env = append(os.Environ(), "DK_PROBE_JUNCTION="+junction, "DK_PROBE_TARGET="+sibling)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("junction setup: %v\n%s", err, out)
		}
		attrs, tag, err := attributesAndTag(junction)
		require(t, err)
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || tag != 0xa0000003 {
			t.Fatalf("expected junction attrs and tag, got %#x %#x", attrs, tag)
		}
		if _, err := root.ReadFile("junction/outside.md"); err == nil {
			t.Fatal("out-of-root junction opened")
		}
		api("/document?relativePath=junction%2Foutside.md", 400, "E_PATH_OUTSIDE_ROOT")
		api("/tree?directory=junction", 400, "E_PATH_OUTSIDE_ROOT")
		inside := filepath.Join(rootPath, "junction-inside")
		cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			`New-Item -ItemType Junction -Path $env:DK_PROBE_JUNCTION -Target $env:DK_PROBE_TARGET -ErrorAction Stop | Out-Null`)
		cmd.Env = append(os.Environ(), "DK_PROBE_JUNCTION="+inside, "DK_PROBE_TARGET="+filepath.Join(rootPath, "nested"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("in-root junction setup: %v\n%s", err, out)
		}
		api("/document?relativePath=junction-inside%2Finside.md", 400, "E_PATH_REPARSE")
		api("/tree?directory=junction-inside", 400, "E_PATH_REPARSE")
		api("/document?relativePath=nested%2Finside.md", 200, "")
		if bytes.Contains(api("/tree", 200, ""), []byte("junction")) {
			t.Fatal("tree exposed a junction")
		}
		t.Logf("junction was identifiable before traversal, tag %#x", tag)
	})
	t.Run("short-name", func(t *testing.T) {
		name := "Long filename for alias check.md"
		long := filepath.Join(rootPath, name)
		require(t, os.WriteFile(long, []byte("fixture"), 0600))
		longPtr, err := windows.UTF16PtrFromString(long)
		require(t, err)
		buffer := make([]uint16, 1024)
		n, err := windows.GetShortPathName(longPtr, &buffer[0], uint32(len(buffer)))
		require(t, err)
		if n >= uint32(len(buffer)) {
			t.Fatal("short name exceeds buffer")
		}
		alias := filepath.Base(windows.UTF16ToString(buffer[:n]))
		if strings.EqualFold(name, alias) {
			t.Skip("fixture volume did not generate an 8.3 alias")
		}
		target, err := root.Stat(alias)
		require(t, err)
		original, err := root.Stat(name)
		require(t, err)
		if !os.SameFile(target, original) {
			t.Fatal("8.3 alias did not resolve to fixture identity")
		}
		entries, err := os.ReadDir(rootPath)
		require(t, err)
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), alias) {
				t.Fatal("alias matched an enumerated name")
			}
		}
		api("/document?relativePath="+url.QueryEscape(alias), 404, "E_NOT_FOUND")
		api("/document?relativePath="+url.QueryEscape(name), 200, "")
		t.Log("alias resolves through the OS but is absent from enumeration")
	})
	t.Run("cloud-placeholder", func(t *testing.T) {
		syncRoot := t.TempDir()
		dir := filepath.Join(syncRoot, "ordinary-directory")
		require(t, os.Mkdir(dir, 0700))
		api := workspaceGateway(t, dir)
		const name = "offline.md"
		makeCloudPlaceholder(t, syncRoot, dir, name)
		path := filepath.Join(dir, name)
		before, tag, err := attributesAndTag(path)
		require(t, err)
		if residentPlaceholderBytes(t, path) != 0 {
			t.Fatal("placeholder fixture already has resident data")
		}
		ordinary, err := os.OpenRoot(dir)
		require(t, err)
		defer ordinary.Close()
		listed, err := ordinary.FS().Open(".")
		require(t, err)
		defer listed.Close()
		dirReader, ok := listed.(fs.ReadDirFile)
		if !ok {
			t.Fatal("expected rooted directory enumeration")
		}
		entries, err := dirReader.ReadDir(-1)
		require(t, err)
		if len(entries) != 1 || entries[0].Name() != name {
			t.Fatal("placeholder fixture was not listed")
		}
		listedInfo, err := entries[0].Info()
		require(t, err)
		info, err := ordinary.Lstat(name)
		require(t, err)
		const unsupported = windows.FILE_ATTRIBUTE_REPARSE_POINT | windows.FILE_ATTRIBUTE_OFFLINE |
			windows.FILE_ATTRIBUTE_RECALL_ON_OPEN | windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
		for _, candidate := range []fs.FileInfo{listedInfo, info} {
			data, ok := candidate.Sys().(*syscall.Win32FileAttributeData)
			if !ok || data.FileAttributes&unsupported == 0 {
				t.Fatal("rooted metadata did not supply an attribute that can keep the placeholder inaccessible")
			}
			t.Logf("rooted metadata exposed attrs %#x", data.FileAttributes)
		}
		if bytes.Contains(api("/tree", 200, ""), []byte("offline.md")) {
			t.Fatal("tree exposed the offline placeholder")
		}
		api("/document?relativePath=offline.md", 400, "E_PATH_OUTSIDE_ROOT")
		attrs, afterTag, err := attributesAndTag(path)
		require(t, err)
		if attrs != before || afterTag != tag || residentPlaceholderBytes(t, path) != 0 {
			t.Fatal("placeholder state changed during rooted metadata checks")
		}
		t.Logf("native attrs %#x tag %#x; CfGetPlaceholderInfo reported zero bytes resident before and after", attrs, tag)
	})
}

func attributesAndTag(path string) (uint32, uint32, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, 0, err
	}
	defer windows.CloseHandle(h)
	var info [2]uint32
	err = windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&info[0])), uint32(unsafe.Sizeof(info)))
	return info[0], info[1], err
}

func openLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, &windows.Overlapped{})
	if err != nil {
		f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			err = errors.New("busy")
		}
		return nil, err
	}
	return f, nil
}

func makePrivateDir(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	dacl := fmt.Sprintf("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;%s)", user.User.Sid.String())
	sd, err := windows.SecurityDescriptorFromString(dacl)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs := windows.SecurityAttributes{SecurityDescriptor: sd}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	return windows.CreateDirectory(p, &attrs)
}

func verifyPrivate(t *testing.T, path string, dir bool) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	require(t, err)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	require(t, err)
	sddl := sd.String()
	if strings.Count(sddl, "(") != 2 || !strings.Contains(sddl, ";;;SY)") || !strings.Contains(sddl, ";;;"+user.User.Sid.String()+")") {
		t.Fatal("unexpected DACL principals")
	}
	if dir && !strings.HasPrefix(sddl, "D:P") {
		t.Fatal("private directory DACL must be protected from parent inheritance")
	}
}

func replaceCatalog(stage, destination string) error {
	from, err := windows.UTF16PtrFromString(stage)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
