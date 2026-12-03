package appdata

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateStorePublicationAndRecovery(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "app-data")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if store != nil {
			store.Close()
		}
	})
	checkPrivate(t, path, true)
	checkPrivate(t, filepath.Join(path, "writer.lock"), false)
	for _, record := range []struct {
		name    string
		read    func() ([]byte, error)
		publish func([]byte) error
	}{
		{catalog, store.ReadCatalog, store.PublishCatalog},
		{readingState, store.ReadReadingState, store.PublishReadingState},
	} {
		t.Run(record.name, func(t *testing.T) {
			old := []byte(`{"formatVersion":1}`)
			next := []byte("{\"formatVersion\":1}\n")
			checkRead := func(want []byte) {
				t.Helper()
				got, err := record.read()
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("active record = %q, %v, want %q", got, err, want)
				}
			}
			staging := filepath.Join(path, record.name+"-interrupted.tmp")
			if err := os.WriteFile(staging, []byte("{partial"), 0600); err != nil {
				t.Fatal(err)
			}
			checkRead(nil)
			if err := record.publish(old); err != nil {
				t.Fatal(err)
			}
			backup := filepath.Join(path, record.name+".bak")
			// An obstructed backup publication must leave the active record intact.
			if err := os.Mkdir(backup, 0700); err != nil {
				t.Fatal(err)
			}
			if err := record.publish(next); err == nil {
				t.Fatal("publication succeeded with an obstructed backup")
			}
			checkRead(old)
			if err := os.Remove(backup); err != nil {
				t.Fatal(err)
			}
			if err := record.publish(next); err != nil {
				t.Fatal(err)
			}
			checkRead(next)
			if err := record.publish(nil); err == nil {
				t.Fatal("empty record replaced a valid record")
			}
			checkRead(next)
			got, err := os.ReadFile(backup)
			if err != nil || !bytes.Equal(got, old) {
				t.Fatalf("backup = %q, %v, want %q", got, err, old)
			}
			checkPrivate(t, backup, false)
			checkPrivate(t, filepath.Join(path, record.name), false)
			if tmp, err := filepath.Glob(filepath.Join(path, record.name+"*.tmp")); err != nil || len(tmp) != 1 || tmp[0] != staging {
				t.Fatalf("unexpected staging files: %v, %v", tmp, err)
			}
		})
	}
	store.Close()
	store = nil
	for _, name := range []string{catalog, readingState} {
		// Restore while quiesced. os.Remove and rename work with the same ACL/mode.
		target := filepath.Join(path, name)
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(target+".bak", target); err != nil {
			t.Fatal(err)
		}
	}
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, read := range []func() ([]byte, error){store.ReadCatalog, store.ReadReadingState} {
		got, err := read()
		if err != nil || string(got) != `{"formatVersion":1}` {
			t.Fatalf("restored record = %q, %v", got, err)
		}
	}
}

func TestStoreRejectsNonPrivateDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing")
	makeNonPrivate(t, path)
	if store, err := Open(path); err == nil {
		store.Close()
		t.Fatal("opened non-private application data")
	}
	if _, err := os.Stat(filepath.Join(path, "writer.lock")); !os.IsNotExist(err) {
		t.Fatalf("lock artifact exists in rejected directory: %v", err)
	}
}
