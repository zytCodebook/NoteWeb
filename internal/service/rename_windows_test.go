package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"devknowledge/internal/fsroot"
)

func TestRenameWindows(t *testing.T) {
	for _, step := range []string{"", "before_rename", "filesystem_applied", "fs_applied", "index_committed"} {
		t.Run(step, func(t *testing.T) {
			f := mutationFixture(t, false, false)
			req := originalRequest()
			req.NewRelativePath = "note.md" // Same object on a case-insensitive NTFS directory.
			before, _, err := f.root.Snapshot(req.RelativePath)
			if err != nil {
				t.Fatal(err)
			}
			if step != "" {
				interruptMutation(f, step)
			}
			_, err = f.ws.MutateDocument(t.Context(), f.id, req, true)
			if step == "" && err != nil || step != "" && !errors.Is(err, errMutationInterrupted) {
				t.Fatalf("case-only rename/interrupt: %v", err)
			}
			replayMutationTwice(t, f)
			f.assertAbsent(t, req.RelativePath)
			after, _, err := f.root.Snapshot(req.NewRelativePath)
			if err != nil || after != before || f.index.applied != 1 {
				t.Fatalf("rename changed file identity/revision or applied twice: %+v %v", after, err)
			}
		})
	}
}

func TestRenameRefusesCrossDirectoryImageChangeAndConflicts(t *testing.T) {
	f := mutationFixture(t, false, false)
	ctx := t.Context()
	const source = "# With image\n\n![local](pixel.png)\n"
	if err := os.WriteFile(filepath.Join(f.root.Path, "Note.md"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.root.Path, "Dir"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.root.Path, "pixel.png"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	zero := uint64(0)
	rev := fsroot.Revision([]byte(source))
	draft, err := f.ws.UpdateDraft(ctx, f.id, DraftUpdate{RelativePath: "Note.md", ExpectedDraftVersion: &zero,
		Draft: Draft{Source: source + "draft", BaseRevision: rev}}, false)
	if err != nil {
		t.Fatal(err)
	}
	req := MutationRequest{RelativePath: "Note.md", NewRelativePath: "Dir/Renamed.md", ExpectedRevision: rev}
	if _, err := f.ws.MutateDocument(ctx, f.id, req, true); !errors.Is(err, ErrCopyImages) {
		t.Fatalf("wanted relative image conflict: %v", err)
	}
	f.assertNote(t, "Note.md", source)
	f.assertAbsent(t, req.NewRelativePath)
	still, err := f.ws.Draft(f.id, "Note.md", "")
	if err != nil || still.Draft == nil || still.DraftVersion != draft.DraftVersion || still.Draft.Source != source+"draft" {
		t.Fatalf("draft did not survive: %+v %v", still, err)
	}
	req.ExpectedRevision = originalRequest().ExpectedRevision
	var conflict *fsroot.RevisionConflict
	if _, err := f.ws.MutateDocument(ctx, f.id, req, true); !errors.As(err, &conflict) || conflict.Revision != rev {
		t.Fatalf("stale rename did not return current revision: %v", err)
	}
}

func TestTrashRestoreWhileIndexPendingWindows(t *testing.T) {
	f := mutationFixture(t, false, true)
	f.index.fail = true
	deleted, err := f.ws.MutateDocument(t.Context(), f.id, originalRequest(), false)
	if err != nil || deleted.IndexState != "pending_reindex" {
		t.Fatalf("delete should retain pending journal: %+v %v", deleted, err)
	}
	restored, err := f.ws.RestoreTrash(t.Context(), f.id, deleted.EntryID)
	if err != nil || restored.IndexState != "pending_reindex" {
		t.Fatalf("restore should remain possible: %+v %v", restored, err)
	}
	f.index.fail = false
	replayMutationTwice(t, f)
	f.assertNote(t, "Note.md", fixtureNote)
	paths, err := f.ws.quarantinedPaths(f.id)
	if err != nil || len(paths) != 0 || f.index.applied != 1 {
		t.Fatalf("old delete altered restored state: %+v, applied=%d, %v", paths, f.index.applied, err)
	}
}
