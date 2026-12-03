package appdata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestFailedFinalReplacementPreservesCatalog(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "app-data"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const previous = `{"formatVersion":1}`
	if err := store.PublishCatalog([]byte(previous)); err != nil {
		t.Fatal(err)
	}
	target, err := windows.UTF16PtrFromString(filepath.Join(store.Path(), catalog))
	if err != nil {
		t.Fatal(err)
	}
	// A handle that denies delete sharing blocks the final rename, after backup publication.
	handle, err := windows.CreateFile(target, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if err := store.PublishCatalog([]byte(previous + "\n")); err == nil {
		t.Fatal("replacement succeeded despite a handle denying delete sharing")
	}
	for _, name := range []string{catalog, catalog + ".bak"} {
		got, err := store.readRecord(name)
		if err != nil || string(got) != previous {
			t.Fatalf("%s lost the old bytes: %q, %v", name, got, err)
		}
	}
}

func checkPrivate(t *testing.T, path string, directory bool) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	sddl := sd.String()
	flags := "ID"
	if directory {
		flags = "OICI"
		if !strings.HasPrefix(sddl, "D:P") {
			t.Fatal("private directory inherits permissions from its parent")
		}
	}
	ace := "(A;" + flags + ";FA;;;"
	if strings.Count(sddl, "(") != 2 || !strings.Contains(sddl, ace+"SY)") || !strings.Contains(sddl, ace+user.User.Sid.String()+")") {
		t.Fatal("private DACL does not restrict full access to the current account and SYSTEM")
	}
}

func makeNonPrivate(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
}
