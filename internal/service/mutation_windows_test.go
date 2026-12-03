package service

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"devknowledge/internal/appdata"
	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
)

func (m *saveTestIndex) ApplyMutation(_ context.Context, op, _ string, meta IndexMetadata, _ pathkey.Codec, old, next *IndexedPath, data []byte) error {
	m.attempts++
	if m.fail || meta != m.metadata || (old == nil && next == nil) || (next != nil && len(data) == 0) {
		return errors.New("injected mutation index failure")
	}
	if !m.markers[op] {
		m.applied++
		m.markers[op] = true
	}
	return nil
}

const fixtureNote = "# original\r\n"

func mutationFixture(t *testing.T, private, crossVolume bool) *saveFixture {
	t.Helper()
	base := t.TempDir()
	rootPath := filepath.Join(base, "notes")
	if crossVolume {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if filepath.VolumeName(cwd) == filepath.VolumeName(base) {
			t.Skip("temporary directory and checkout require separate volumes")
		}
		rootPath, err = os.MkdirTemp(cwd, ".p1-trash-volume-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			// MkdirTemp returned a unique, absolute direct child of the checkout package.
			if filepath.Dir(rootPath) == cwd {
				if err := os.RemoveAll(rootPath); err != nil {
					t.Error(err)
				}
			}
		})
	}
	if private {
		data, err := appdata.Open(rootPath)
		if err != nil {
			t.Fatal(err)
		}
		data.Close()
	} else if !crossVolume {
		if err := os.Mkdir(rootPath, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(rootPath, "Note.md"), []byte(fixtureNote), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := fsroot.Resolve(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := appdata.Open(filepath.Join(base, "private"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	f := &saveFixture{store: store, root: root, index: &saveTestIndex{markers: map[string]bool{}}, health: ClassifySchema(MigrationState{Applied: true, Version: 3}, 3)}
	f.ws = f.open(store)
	reg, err := f.ws.Register(t.Context(), RegistrationRequest{RootPath: rootPath, AccessMode: "read_write"})
	if err != nil {
		t.Fatal(err)
	}
	f.id = reg.ID
	if err := f.ws.RebuildPathIndex(t.Context(), f.id); err != nil {
		t.Fatal(err)
	}
	return f
}

func originalRequest() MutationRequest {
	return MutationRequest{RelativePath: "Note.md", ExpectedRevision: fsroot.Revision([]byte(fixtureNote))}
}

func (f *saveFixture) assertNote(t *testing.T, name, value string) {
	t.Helper()
	b, err := f.root.ReadMarkdown(name)
	if err != nil || string(b) != value {
		t.Fatalf("%s bytes = %q, %v", name, b, err)
	}
}

func (f *saveFixture) assertAbsent(t *testing.T, name string) {
	t.Helper()
	_, err := f.root.ReadMarkdown(name)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s is not absent: %v", name, err)
	}
}

var errMutationInterrupted = errors.New("test interruption")

func interruptMutation(f *saveFixture, at string) {
	f.ws.mutationStep = func(step string) error {
		if step == at {
			return errMutationInterrupted
		}
		return nil
	}
}

func replayMutationTwice(t *testing.T, f *saveFixture) {
	t.Helper()
	f.ws = f.open(f.store) // A fresh service retains only private durable state.
	for range 2 {
		if err := f.ws.ReplaySaves(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTrashPublicationReplayWindows(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		private, crossVolume bool
		steps                []string
	}{
		{"same-volume", true, false, []string{"intent", "entry_ready", "manifest_written", "manifest_temp", "manifest_published", "payload_moved", "filesystem_applied", "fs_applied", "index_committed", "index_applied", "completed"}},
		{"cross-volume", false, true, []string{"payload_written", "payload_temp", "payload_verified", "payload_published", "manifest_written", "manifest_temp", "manifest_published", "before_source_remove", "filesystem_applied"}},
	} {
		for _, step := range tc.steps {
			t.Run(tc.name+"/"+step, func(t *testing.T) {
				f := mutationFixture(t, tc.private, tc.crossVolume)
				interruptMutation(f, step)
				_, err := f.ws.MutateDocument(t.Context(), f.id, originalRequest(), false)
				if !errors.Is(err, errMutationInterrupted) {
					t.Fatalf("missed interruption at %s: %v", step, err)
				}
				_, sourceErr := f.root.ReadMarkdown("Note.md")
				if errors.Is(sourceErr, fs.ErrNotExist) {
					ids, err := f.store.TrashEntries(f.id)
					if err != nil || len(ids) != 1 {
						t.Fatalf("source missing without evidence: %v %v", ids, err)
					}
					if _, data, err := f.ws.readTrashEvidence(f.id, ids[0]); err != nil || string(data) != fixtureNote {
						t.Fatalf("evidence after %s: %q %v", step, data, err)
					}
				} else {
					f.assertNote(t, "Note.md", fixtureNote)
				}
				replayMutationTwice(t, f)
				f.assertAbsent(t, "Note.md")
				items, err := f.ws.Trash(f.id)
				if err != nil || len(items) != 1 || f.index.applied != 1 {
					t.Fatalf("post-replay trash: %+v, %v, applied=%d", items, err, f.index.applied)
				}
				_, data, err := f.ws.readTrashEvidence(f.id, items[0].EntryID)
				if err != nil || string(data) != fixtureNote {
					t.Fatalf("bad recovered payload: %q %v", data, err)
				}
			})
		}
	}
}

func TestRestorePublicationReplayWindows(t *testing.T) {
	for _, step := range []string{"restore_intent", "restore_pre_publish", "filesystem_applied", "fs_applied", "index_committed", "index_applied", "completed"} {
		t.Run(step, func(t *testing.T) {
			f := mutationFixture(t, true, false)
			item, err := f.ws.MutateDocument(t.Context(), f.id, originalRequest(), false)
			if err != nil {
				t.Fatal(err)
			}
			interruptMutation(f, step)
			_, err = f.ws.RestoreTrash(t.Context(), f.id, item.EntryID)
			if !errors.Is(err, errMutationInterrupted) {
				t.Fatalf("missed interruption: %v", err)
			}
			if _, payload, err := f.ws.readTrashEvidence(f.id, item.EntryID); err != nil || string(payload) != fixtureNote {
				t.Fatalf("recovery evidence missing: %q %v", payload, err)
			}
			replayMutationTwice(t, f)
			f.assertNote(t, "Note.md", fixtureNote)
			trash, err := f.ws.Trash(f.id)
			if err != nil || len(trash) != 0 || f.index.applied != 2 {
				t.Fatalf("restore replay: %+v %v, applied=%d", trash, err, f.index.applied)
			}
		})
	}
}

func TestTrashProtectsReplacementAndOccupiedRestoreWindows(t *testing.T) {
	for _, replay := range []bool{false, true} {
		t.Run(map[bool]string{false: "live", true: "replay"}[replay], func(t *testing.T) {
			f := mutationFixture(t, false, true)
			replace := func() {
				name := filepath.Join(f.root.Path, "Note.md")
				if err := os.Rename(name, filepath.Join(f.root.Path, "External backup.md")); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte("# New external object\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			f.ws.mutationStep = func(step string) error {
				if step != "before_source_remove" {
					return nil
				}
				if replay {
					return errMutationInterrupted
				}
				replace()
				return nil
			}
			_, err := f.ws.MutateDocument(t.Context(), f.id, originalRequest(), false)
			if replay {
				if !errors.Is(err, errMutationInterrupted) {
					t.Fatal(err)
				}
				f.ws = f.open(f.store)
				f.ws.mutationStep = func(step string) error {
					if step == "before_source_remove" {
						replace()
					}
					return nil
				}
				err = f.ws.ReplaySaves(t.Context())
			}
			var conflict *fsroot.RevisionConflict
			if !errors.As(err, &conflict) || conflict.Revision != fsroot.Revision([]byte("# New external object\n")) {
				t.Fatalf("expected current revision conflict: %v", err)
			}
			f.assertNote(t, "Note.md", "# New external object\n")
			f.assertNote(t, "External backup.md", fixtureNote)
			ids, _ := f.store.TrashEntries(f.id)
			if len(ids) != 1 {
				t.Fatal("published recovery copy lost")
			}
			if _, bytes, err := f.ws.readTrashEvidence(f.id, ids[0]); err != nil || string(bytes) != fixtureNote || f.index.applied != 0 {
				t.Fatalf("invalid preserved evidence: %q %v", bytes, err)
			}
		})
	}
	f := mutationFixture(t, true, false)
	result, err := f.ws.MutateDocument(t.Context(), f.id, originalRequest(), false)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(f.root.Path, "Note.md")
	other := []byte("# Occupied")
	if err := os.WriteFile(name, other, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = f.ws.RestoreTrash(t.Context(), f.id, result.EntryID)
	var occupied *OccupiedRestore
	if !errors.As(err, &occupied) || occupied.CurrentHash != fsroot.Revision(other) || occupied.TrashHash != originalRequest().ExpectedRevision {
		t.Fatalf("occupied restore should return both hashes: %v", err)
	}
	f.assertNote(t, "Note.md", string(other))
}
