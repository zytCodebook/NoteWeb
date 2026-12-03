package fsroot

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWorkspaceGuardedPublication(t *testing.T) {
	dir := t.TempDir()
	root, err := Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	const name = "Note.md"
	if err := root.PublishMarkdown(name, nil, []byte("original"), nil); err != nil {
		t.Fatal("create:", err)
	}
	before, _, err := root.Snapshot(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.PublishMarkdown(name, &before, []byte("saved"), nil); err != nil {
		t.Fatal("save:", err)
	}
	for _, remove := range []bool{false, true} {
		before, _, err = root.Snapshot(name)
		if err != nil {
			t.Fatal(err)
		}
		var conflict *RevisionConflict
		err = root.PublishMarkdown(name, &before, []byte("must not overwrite"), func() error {
			if remove {
				return os.Remove(filepath.Join(dir, name))
			}
			return os.WriteFile(filepath.Join(dir, name), []byte("external"), 0600)
		})
		if !errors.As(err, &conflict) {
			t.Fatalf("external edit was not rejected: %v", err)
		}
		current, data, err := root.Snapshot(name)
		if remove {
			if !errors.Is(err, os.ErrNotExist) || conflict.Revision != "" {
				t.Fatal("missing file was recreated")
			}
		} else if err != nil || string(data) != "external" || current.Revision != conflict.Revision {
			t.Fatal("external bytes or revision were lost")
		}
	}
}

func TestWindowsWriteGuardRejectsHeldWriterAndAlias(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "Note.md")
	if err := os.WriteFile(filename, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	var conflict *RevisionConflict
	if err := root.PublishMarkdown("note.md", nil, []byte("alias"), nil); !errors.As(err, &conflict) {
		t.Fatalf("case alias was not refused: %v", err)
	}
	before, _, err := root.Snapshot("Note.md")
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(filename)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if err := root.PublishMarkdown("Note.md", &before, []byte("replacement"), nil); !errors.Is(err, ErrDurability) {
		t.Fatalf("held writer was not refused: %v", err)
	}
	if bytes, err := os.ReadFile(filename); err != nil || string(bytes) != "original" {
		t.Fatal("held original was modified")
	}
}

func TestWindowsWriteGuardRejectsWritableMapping(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "Note.md")
	if err := os.WriteFile(filename, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, _, err := root.Snapshot("Note.md")
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(filename)
	if err != nil {
		t.Fatal(err)
	}
	file, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := windows.CreateFileMapping(file, nil, windows.PAGE_READWRITE, 0, 0, nil)
	windows.CloseHandle(file)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(mapping)
	view, err := windows.MapViewOfFile(mapping, windows.FILE_MAP_WRITE, 0, 0, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.UnmapViewOfFile(view)
	if err := root.PublishMarkdown("Note.md", &before, []byte("replacement"), nil); !errors.Is(err, ErrDurability) {
		t.Fatalf("writable mapping was not refused: %v", err)
	}
	if after, data, err := root.Snapshot("Note.md"); err != nil || after != before || string(data) != "original" {
		t.Fatal("mapped original was modified")
	}
}
