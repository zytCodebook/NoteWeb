package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"devknowledge/internal/fsroot"
)

func TestTrashUnverifiedGuardPreservesSourceAndPublishedCopyWindows(t *testing.T) {
	f := mutationFixture(t, false, true)
	var writer *os.File
	f.ws.mutationStep = func(step string) error {
		if step != "before_source_remove" {
			return nil
		}
		var err error
		writer, err = os.OpenFile(filepath.Join(f.root.Path, "Note.md"), os.O_WRONLY, 0)
		return err
	}
	_, err := f.ws.MutateDocument(t.Context(), f.id, originalRequest(), false)
	if writer != nil {
		writer.Close()
	}
	if !errors.Is(err, fsroot.ErrDurability) || writer == nil {
		t.Fatalf("unverified source guard must refuse removal: %v", err)
	}
	f.assertNote(t, "Note.md", fixtureNote)
	ids, err := f.store.TrashEntries(f.id)
	if err != nil || len(ids) != 1 {
		t.Fatalf("published copy lost: %v %v", ids, err)
	}
	_, evidence, err := f.ws.readTrashEvidence(f.id, ids[0])
	if err != nil || string(evidence) != fixtureNote {
		t.Fatalf("wrong recovery copy: %q %v", evidence, err)
	}
	replayMutationTwice(t, f)
	f.assertAbsent(t, "Note.md")
}

func TestRestoreReplayRejectsExternalSameBytesWindows(t *testing.T) {
	f := mutationFixture(t, true, false)
	deleted, err := f.ws.MutateDocument(t.Context(), f.id, originalRequest(), false)
	if err != nil {
		t.Fatal(err)
	}
	interruptMutation(f, "restore_pre_publish")
	if _, err := f.ws.RestoreTrash(t.Context(), f.id, deleted.EntryID); !errors.Is(err, errMutationInterrupted) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.root.Path, "Note.md"), []byte(fixtureNote), 0600); err != nil {
		t.Fatal(err)
	}
	f.ws = f.open(f.store)
	var occupied *OccupiedRestore
	if err := f.ws.ReplaySaves(t.Context()); !errors.As(err, &occupied) || occupied.CurrentHash != occupied.TrashHash {
		t.Fatalf("restored bytes must have the prepared identity: %v", err)
	}
	f.assertNote(t, "Note.md", fixtureNote)
	if _, data, err := f.ws.readTrashEvidence(f.id, deleted.EntryID); err != nil || string(data) != fixtureNote {
		t.Fatalf("replay retired the last verified trash copy: %q %v", data, err)
	}
}
