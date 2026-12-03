package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"devknowledge/internal/appdata"
	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
)

type saveTestIndex struct {
	metadata          IndexMetadata
	fail              bool
	attempts, applied int
	markers           map[string]bool
}

func (m *saveTestIndex) Metadata(context.Context, string) (IndexMetadata, error) {
	return m.metadata, nil
}
func (m *saveTestIndex) LookupPath(context.Context, string, IndexMetadata, [32]byte) (string, error) {
	return "", errors.New("unexpected lookup")
}
func (m *saveTestIndex) PutPath(context.Context, string, IndexMetadata, pathkey.Codec, IndexedPath) error {
	return errors.New("unexpected path write")
}
func (m *saveTestIndex) RebuildPaths(_ context.Context, _ string, _ IndexMetadata, codec pathkey.Codec, _ []IndexedPath, verify func() error) (IndexMetadata, error) {
	if err := verify(); err != nil {
		return IndexMetadata{}, err
	}
	m.metadata = IndexMetadata{Version: codec.Version(), Generation: m.metadata.Generation + 1}
	return m.metadata, nil
}
func (m *saveTestIndex) ApplyNote(_ context.Context, op, _ string, metadata IndexMetadata, _ pathkey.Codec, row IndexedPath, data []byte) error {
	m.attempts++
	if m.fail || metadata != m.metadata || row.RelativePath == "" || len(row.Bytes) == 0 || len(data) == 0 {
		return errors.New("injected index error")
	}
	if !m.markers[op] {
		m.applied++
		m.markers[op] = true
	}
	return nil
}

type saveFixture struct {
	store  *appdata.Store
	ws     *Workspaces
	index  *saveTestIndex
	root   fsroot.Registration
	id     string
	health Health
}

func testSaveFixture(t *testing.T) *saveFixture {
	t.Helper()
	base := t.TempDir()
	rootPath := filepath.Join(base, "notes")
	if err := os.Mkdir(rootPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "Note.md"), []byte("# original\r\n"), 0600); err != nil {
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
	item, err := f.ws.Register(t.Context(), RegistrationRequest{RootPath: rootPath, AccessMode: "read_write"})
	if err != nil {
		t.Fatal(err)
	}
	f.id = item.ID
	return f
}

func (f *saveFixture) open(store *appdata.Store) *Workspaces {
	workspace := NewWorkspaces(store, func(context.Context) Health { return f.health })
	return NewEditorWorkspaces(NewIndexedWorkspaces(workspace, f.index, func(context.Context, fsroot.Registration) (pathkey.Codec, []string, error) {
		return pathkey.ByteExact(), []string{"Note.md"}, nil
	}), f.index)
}

func TestIndexFailureLeavesFSApplied(t *testing.T) {
	f := testSaveFixture(t)
	ctx := t.Context()
	if err := f.ws.RebuildPathIndex(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	note, err := f.ws.Document(ctx, f.id, "Note.md")
	if err != nil {
		t.Fatal(err)
	}
	const updated = "# saved despite index failure\r\n"
	markdown := updated
	zero := uint64(0)
	draft, err := f.ws.UpdateDraft(ctx, f.id, DraftUpdate{RelativePath: "Note.md", ExpectedDraftVersion: &zero, Draft: Draft{Source: updated, BaseRevision: note.Revision}}, false)
	if err != nil {
		t.Fatal(err)
	}
	f.index.fail = true
	result, err := f.ws.WriteDocument(ctx, f.id, DocumentWrite{RelativePath: "Note.md", ExpectedRevision: note.Revision, Markdown: &markdown, DraftVersion: &draft.DraftVersion}, false)
	if err != nil || result.IndexState != "pending_reindex" || result.DraftAvailable || result.DraftVersion != 2 {
		t.Fatalf("save: %+v %v", result, err)
	}
	files, err := f.store.EditorNames("editor-journal-")
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one durable operation: %v", err)
	}
	op, err := f.ws.readSave(files[0])
	if err != nil || op.state != fsApplied || f.index.applied != 0 || f.index.attempts != 1 {
		t.Fatalf("expected unapplied transaction and FS_APPLIED: %v", err)
	}
	if spill, err := f.store.ReadEditor(spillName(op.ID), fsroot.MaxMarkdownBytes); err != nil || string(spill) != updated {
		t.Fatal("after-content spill missing")
	}
	before, body, err := f.root.Snapshot("Note.md")
	if err != nil || string(body) != updated {
		t.Fatal("canonical file changed after index failure")
	}
	f.health = DatabaseDown()
	if err := f.ws.ReplaySaves(ctx); err == nil || f.index.attempts != 1 {
		t.Fatal("degraded replay attempted mutation")
	}
	f.health = ClassifySchema(MigrationState{Applied: true, Version: 3}, 3)
	f.index.fail = false
	f.ws = f.open(f.store) // Reconstruct the application service from the persisted journal.
	if err := f.ws.ReplaySaves(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.ws.ReplaySaves(ctx); err != nil {
		t.Fatal(err)
	}
	after, body, err := f.root.Snapshot("Note.md")
	if err != nil || after != before || string(body) != updated || f.index.applied != 1 || f.index.attempts != 2 {
		t.Fatalf("replay did not converge without rewriting: %v", err)
	}
	files, err = f.store.EditorNames("editor-journal-")
	if err != nil || len(files) != 0 {
		t.Fatal("completed operation was not cleaned")
	}
}

func TestStagedAssetsAndCopyConflict(t *testing.T) {
	f := testSaveFixture(t)
	ctx := t.Context()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	stage, err := f.ws.StageImage(ctx, f.id, "Note.md", "", "png", encoded.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.root.Path, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.root.Path, "other"), 0700); err != nil {
		t.Fatal(err)
	}
	asset := filepath.Join(f.root.Path, filepath.FromSlash(stage.Reference))
	if err := os.WriteFile(asset, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	original, _, err := f.root.Snapshot("Note.md")
	if err != nil {
		t.Fatal(err)
	}
	text := "![test](" + stage.Reference + ")\n"
	zero := uint64(0)
	draft, err := f.ws.UpdateDraft(ctx, f.id, DraftUpdate{RelativePath: "Note.md", ExpectedDraftVersion: &zero, Draft: Draft{Source: text, BaseRevision: original.Revision, StagedImages: []string{stage.ID}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	req := DocumentWrite{RelativePath: "Note.md", Markdown: &text, ExpectedRevision: original.Revision, DraftVersion: &draft.DraftVersion, StagedImages: []string{stage.ID}}
	if _, err := f.ws.WriteDocument(ctx, f.id, req, false); !errors.Is(err, ErrAssetCollision) {
		t.Fatalf("preexisting same-byte image was adopted: %v", err)
	}
	if got, _, err := f.root.Snapshot("Note.md"); err != nil || got != original {
		t.Fatal("asset collision changed Markdown")
	}
	if got, err := os.ReadFile(asset); err != nil || !bytes.Equal(got, encoded.Bytes()) {
		t.Fatal("asset collision changed occupied bytes")
	}
	if err := os.Remove(asset); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Dir(asset)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ws.WriteDocument(ctx, f.id, req, false); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(asset); err != nil || !bytes.Equal(got, encoded.Bytes()) {
		t.Fatal("staged image not published")
	}
	updated, _, err := f.root.Snapshot("Note.md")
	if err != nil {
		t.Fatal(err)
	}
	current, err := f.ws.Draft(f.id, "Note.md", "")
	if err != nil || current.Draft != nil {
		t.Fatal("saved draft survived")
	}
	draft, err = f.ws.UpdateDraft(ctx, f.id, DraftUpdate{RelativePath: "Note.md", ExpectedDraftVersion: &current.DraftVersion, Draft: Draft{Source: text, BaseRevision: updated.Revision}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ws.WriteDocument(ctx, f.id, DocumentWrite{RelativePath: "other/Copy.md", SourceRelativePath: "Note.md", DraftVersion: &draft.DraftVersion}, true); !errors.Is(err, ErrCopyImages) {
		t.Fatalf("copy did not reject changed image identity: %v", err)
	}
	if _, _, err := f.root.Snapshot("other/Copy.md"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed copy left a document")
	}
	if got, _, err := f.root.Snapshot("Note.md"); err != nil || got != updated {
		t.Fatal("copy changed source Markdown")
	}
	if got, err := f.ws.Draft(f.id, "Note.md", ""); err != nil || got.DraftVersion != draft.DraftVersion || got.Draft == nil {
		t.Fatal("failed copy changed draft")
	}
	if copy, err := f.ws.WriteDocument(ctx, f.id, DocumentWrite{RelativePath: "Copy.md", SourceRelativePath: "Note.md", DraftVersion: &draft.DraftVersion}, true); err != nil || copy.Markdown != text {
		t.Fatalf("same-directory copy did not preserve image references: %v", err)
	}
	if got, err := f.ws.Draft(f.id, "Note.md", ""); err != nil || got.DraftVersion != draft.DraftVersion || got.Draft == nil {
		t.Fatal("successful copy retired the source draft")
	}
}

func TestReplayQuarantinesExternalEdit(t *testing.T) {
	f := testSaveFixture(t)
	ctx := t.Context()
	before, _, err := f.root.Snapshot("Note.md")
	if err != nil {
		t.Fatal(err)
	}
	saved := "# pending"
	if result, err := f.ws.WriteDocument(ctx, f.id, DocumentWrite{RelativePath: "Note.md", Markdown: &saved, ExpectedRevision: before.Revision}, false); err != nil || result.IndexState != "pending_reindex" {
		t.Fatalf("save result: %+v %v", result, err)
	}
	external := []byte("external content after FS_APPLIED")
	if err := os.WriteFile(filepath.Join(f.root.Path, "Note.md"), external, 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.ws.ReplaySaves(ctx); err != nil {
		t.Fatal(err)
	}
	if result, err := f.ws.Document(ctx, f.id, "Note.md"); err != nil || result.Markdown != string(external) || result.IndexState != "recovery_required" {
		t.Fatalf("external content was not preserved: %+v %v", result, err)
	}
	if f.index.attempts != 0 {
		t.Fatal("ambiguous operation reached the index")
	}
}
