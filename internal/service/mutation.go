package service

import (
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"path"
	"time"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
)

const (
	renameOperation  = "rename"
	deleteOperation  = "delete"
	restoreOperation = "restore"
)

var (
	ErrTrashInvalid       = errors.New("trash evidence is invalid")
	ErrMutationPending    = errors.New("another filesystem operation needs recovery")
	errMutationSuperseded = errors.New("newer workspace bytes supersede the pending index operation")
)

type OccupiedRestore struct {
	CurrentHash string
	TrashHash   string
}

func (*OccupiedRestore) Error() string { return "restore destination is occupied" }

type MutationRequest struct {
	RelativePath     string `json:"relativePath"`
	NewRelativePath  string `json:"newRelativePath,omitempty"`
	ExpectedRevision string `json:"expectedRevision"`
	ProjectID        string `json:"projectId,omitempty"`
}

type MutationResult struct {
	WorkspaceID  string  `json:"workspaceId"`
	RelativePath string  `json:"relativePath"`
	PathKey      *string `json:"pathKey"`
	Revision     string  `json:"revision"`
	EntryID      string  `json:"entryId,omitempty"`
	IndexState   string  `json:"indexState"`
}

type MutationIndex interface {
	ApplyMutation(context.Context, string, string, IndexMetadata, pathkey.Codec, *IndexedPath, *IndexedPath, []byte) error
}

func (s *Workspaces) stepMutation(name string) error {
	if s.mutationStep != nil {
		return s.mutationStep(name)
	}
	return nil
}

func validMutationRecord(op saveOperation) bool {
	if op.Kind == "" {
		return op.Trash == nil && op.NewRelativePath == ""
	}
	if op.Before != op.After || op.DraftVersion != nil || len(op.Assets) != 0 || op.SourceRelativePath != "" {
		return false
	}
	hasSource := op.BeforeIdentity.Volume != "" && op.BeforeIdentity.File != ""
	if op.Kind == renameOperation {
		return hasSource && op.Trash == nil && op.NewRelativePath != op.RelativePath && editPath(op.NewRelativePath) == nil
	}
	if op.NewRelativePath != "" || op.Trash == nil || !validTrash(*op.Trash) ||
		op.Trash.WorkspaceID != op.Workspace || op.Trash.OriginalPath != op.RelativePath || op.Trash.Hash != op.Before {
		return false
	}
	return op.Kind == restoreOperation && op.Trash.OperationID != op.ID && op.Project == "" ||
		op.Kind == deleteOperation && op.Trash.OperationID == op.ID && hasSource
}

func keyFor(codec pathkey.Codec, path string) (*IndexedPath, error) {
	key, hash, err := codec.Key(path)
	if err != nil {
		return nil, err
	}
	return &IndexedPath{RelativePath: path, Hash: hash, Bytes: key}, nil
}

func (s *Workspaces) MutateDocument(ctx context.Context, id string, req MutationRequest, rename bool) (MutationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.editable(ctx, id)
	if err != nil {
		return MutationResult{}, err
	}
	if !validDigest(req.ExpectedRevision) {
		return MutationResult{}, fsroot.ErrPath
	}
	if err := s.checkEditPath(id, req.RelativePath, req.ProjectID); err != nil {
		return MutationResult{}, err
	}
	if !r.Root.WriteSupported() {
		return MutationResult{}, fsroot.ErrDurability
	}
	if rename {
		if req.NewRelativePath == req.RelativePath {
			return MutationResult{}, fsroot.ErrPath
		}
		if err := s.checkEditPath(id, req.NewRelativePath, req.ProjectID); err != nil {
			return MutationResult{}, err
		}
	}
	observed, data, err := r.Root.Snapshot(req.RelativePath)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && observed.Revision != req.ExpectedRevision) {
		return MutationResult{}, &fsroot.RevisionConflict{Revision: observed.Revision}
	}
	if err != nil {
		return MutationResult{}, err
	}
	if err := s.checkMutationOverlap(id, req.RelativePath, req.NewRelativePath); err != nil {
		return MutationResult{}, err
	}
	if rename {
		if err := s.verifyCopyImages(r, req.RelativePath, req.NewRelativePath, string(data), nil); err != nil {
			return MutationResult{}, err
		}
		if err := s.checkRenameDrafts(id, req.RelativePath, req.NewRelativePath); err != nil {
			return MutationResult{}, err
		}
		if occupied, _, err := r.Root.Snapshot(req.NewRelativePath); err == nil {
			return MutationResult{}, &fsroot.RevisionConflict{Revision: occupied.Revision}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return MutationResult{}, err
		}
	}
	op := saveOperation{ID: newWorkspaceID(time.Now()), Workspace: id, Project: req.ProjectID, RelativePath: req.RelativePath,
		NewRelativePath: req.NewRelativePath, Before: observed.Revision, After: observed.Revision, BeforeIdentity: observed.Identity,
		Kind: renameOperation}
	if !rename {
		op.Kind = deleteOperation
		op.Trash = &TrashManifest{Version: 1, WorkspaceID: id, OperationID: op.ID, OriginalPath: req.RelativePath,
			Hash: observed.Revision, Size: int64(len(data)), DeletedAt: time.Now().UTC(), DeletedBy: "local", PayloadName: "payload"}
		if codec, _, reason := s.indexStatus(ctx, r); reason == "" {
			if key, err := keyFor(codec, req.RelativePath); err == nil {
				hash := hex.EncodeToString(key.Hash[:])
				op.Trash.PathKey = &hash
			}
		}
	}
	if err := s.recordSave(op, intent); err != nil {
		return MutationResult{}, err
	}
	if err := s.stepMutation("intent"); err != nil {
		return MutationResult{}, err
	}
	return s.applyMutation(ctx, r, savedOperation{saveOperation: op, state: intent}, false)
}

func (s *Workspaces) checkRenameDrafts(id, from, to string) error {
	for _, name := range []string{from, to} {
		draft, err := s.loadDraft(id, name)
		if err != nil {
			return err
		}
		if draft.Draft != nil {
			return ErrDraftState
		}
	}
	return nil
}

// checkMutationOverlap prevents pending operations from sharing an actionable
// source or target. Filesystem-applied operations can be replayed independently.
func (s *Workspaces) checkMutationOverlap(id string, paths ...string) error {
	names, err := s.data.EditorNames("editor-journal-")
	if err != nil {
		return err
	}
	for _, name := range names {
		pending, err := s.readSave(name)
		if err != nil {
			return err
		}
		if pending.Workspace != id || pending.state != intent {
			continue
		}
		for _, path := range paths {
			if path != "" && (path == pending.RelativePath || path == pending.NewRelativePath) {
				return ErrMutationPending
			}
		}
	}
	return nil
}

func (s *Workspaces) applyMutation(ctx context.Context, r workspaceRecord, current savedOperation, replay bool) (MutationResult, error) {
	op := current.saveOperation
	name := op.RelativePath
	if op.Kind == renameOperation {
		name = op.NewRelativePath
	}
	result := MutationResult{WorkspaceID: r.ID, RelativePath: name, Revision: op.After, IndexState: "pending_reindex"}
	if op.Trash != nil {
		result.EntryID = op.Trash.OperationID
	}
	if current.state == completed || current.state == indexApplied {
		return result, s.completeMutation(r, current)
	}
	if current.state == abandoned || current.state == quarantined || current.state == superseded {
		return result, nil
	}
	if err := s.health(ctx).RequireWritable(); err != nil {
		return result, err
	}
	var data []byte
	var err error
	switch op.Kind {
	case renameOperation:
		data, err = s.applyRename(r, current)
	case deleteOperation:
		err = s.applyDelete(r, current)
	case restoreOperation:
		data, err = s.applyRestore(ctx, r, current)
	}
	if err != nil {
		if errors.Is(err, errMutationSuperseded) {
			if recordErr := s.recordSave(op, superseded); recordErr != nil {
				return result, recordErr
			}
			if op.Kind == renameOperation {
				return result, s.data.RemoveEditor(journalName(op.ID))
			}
			return result, nil
		}
		var conflict *fsroot.RevisionConflict
		var occupied *OccupiedRestore
		switch {
		case current.state == intent && op.Kind == deleteOperation && errors.As(err, &conflict) && conflict.Revision != "":
			err = errors.Join(err, s.recordSave(op, abandoned))
		case errors.As(err, &conflict), errors.As(err, &occupied), errors.Is(err, ErrTrashInvalid):
			err = errors.Join(err, s.recordSave(op, quarantined))
		}
		return result, err
	}
	if current.state == intent {
		if err := s.stepMutation("filesystem_applied"); err != nil {
			return result, err
		}
		if err := s.recordSave(op, fsApplied); err != nil {
			return result, err
		}
		current.state = fsApplied
	}
	if err := s.stepMutation("fs_applied"); err != nil {
		return result, err
	}
	if op.Kind == renameOperation {
		s.rekeyReading(op)
	}
	result.PathKey, err = s.indexMutation(ctx, r, op, data)
	if err != nil {
		if s.derived != nil {
			s.publishFreshness(r.ID, "pending")
		}
		if replay {
			return result, err
		}
		return result, nil
	}
	if err := s.stepMutation("index_committed"); err != nil {
		return result, err
	}
	if err := s.recordSave(op, indexApplied); err != nil {
		return result, err
	}
	current.state = indexApplied
	result.IndexState = "indexed"
	return result, s.completeMutation(r, current)
}

func (s *Workspaces) applyRename(r workspaceRecord, op savedOperation) ([]byte, error) {
	source, data, srcErr := r.Root.Snapshot(op.RelativePath)
	target, targetData, dstErr := r.Root.Snapshot(op.NewRelativePath)
	expected := fsroot.Snapshot{Revision: op.Before, Identity: op.BeforeIdentity}
	if errors.Is(srcErr, fs.ErrNotExist) && dstErr == nil && target == expected {
		return targetData, nil
	}
	if op.state == fsApplied && srcErr == nil && dstErr == nil && target == expected {
		return nil, errMutationSuperseded
	}
	if (srcErr != nil && !errors.Is(srcErr, fs.ErrNotExist)) || (dstErr != nil && !errors.Is(dstErr, fs.ErrNotExist)) {
		return nil, errors.Join(srcErr, dstErr)
	}
	if op.state != intent || srcErr != nil || source != expected {
		return nil, &fsroot.RevisionConflict{Revision: source.Revision}
	}
	if dstErr == nil {
		return nil, &fsroot.RevisionConflict{Revision: target.Revision}
	}
	if r.AccessMode != "read_write" {
		return nil, ErrReadOnly
	}
	for _, name := range []string{op.RelativePath, op.NewRelativePath} {
		if err := s.checkEditPath(r.ID, name, op.Project); err != nil {
			return nil, err
		}
	}
	if err := s.checkRenameDrafts(r.ID, op.RelativePath, op.NewRelativePath); err != nil {
		return nil, err
	}
	if err := s.stepMutation("before_rename"); err != nil {
		return nil, err
	}
	releaseImages, err := s.guardRenameImages(r, op.RelativePath, op.NewRelativePath, string(data))
	if err != nil {
		return nil, err
	}
	defer releaseImages()
	if err := r.Root.RenameMarkdown(op.RelativePath, op.NewRelativePath, expected); err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Workspaces) guardRenameImages(r workspaceRecord, from, to, markdown string) (func(), error) {
	var release []func()
	closeAll := func() {
		for _, close := range release {
			close()
		}
	}
	if path.Dir(from) == path.Dir(to) {
		return closeAll, nil
	}
	if err := s.verifyCopyImages(r, from, to, markdown, nil); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, link := range imageDestinations(markdown) {
		ref, local := imageReference(link)
		if !local {
			continue
		}
		name := resolveImage(from, ref)
		if seen[name] {
			continue
		}
		seen[name] = true
		image, _, err := r.Root.ReadImage(name)
		if err != nil {
			closeAll()
			return nil, ErrCopyImages
		}
		guard, err := r.Root.GuardImage(name, fsroot.Revision(image))
		if err != nil {
			closeAll()
			return nil, err
		}
		release = append(release, guard)
	}
	if err := s.verifyCopyImages(r, from, to, markdown, nil); err != nil {
		closeAll()
		return nil, err
	}
	return closeAll, nil
}

func (s *Workspaces) indexMutation(ctx context.Context, r workspaceRecord, op saveOperation, data []byte) (*string, error) {
	repository, ok := s.notes.(MutationIndex)
	codec, meta, reason := s.indexStatus(ctx, r)
	if !ok || reason != "" {
		return nil, ErrPathKey
	}
	var old, next *IndexedPath
	var err error
	if op.Kind != restoreOperation {
		old, err = keyFor(codec, op.RelativePath)
		if err != nil {
			return nil, err
		}
	}
	switch op.Kind {
	case renameOperation:
		next, err = keyFor(codec, op.NewRelativePath)
	case restoreOperation:
		next, err = keyFor(codec, op.RelativePath)
	}
	if err != nil {
		return nil, err
	}
	if codec.UsesNTFSSystemTable() && next != nil {
		if op.Kind == renameOperation {
			next.bindIdentity(r.Root, op.BeforeIdentity, op.RelativePath)
		} else {
			identity, err := r.Root.MarkdownIdentity(next.RelativePath)
			if err != nil {
				return nil, err
			}
			next.bindIdentity(r.Root, identity, "")
		}
	}
	if err := repository.ApplyMutation(ctx, op.ID, r.ID, meta, codec, old, next, data); err != nil {
		return nil, err
	}
	if next == nil {
		return nil, nil
	}
	hash := hex.EncodeToString(next.Hash[:])
	return &hash, nil
}

func (s *Workspaces) completeMutation(r workspaceRecord, op savedOperation) error {
	if op.state == indexApplied {
		if err := s.stepMutation("index_applied"); err != nil {
			return err
		}
		if err := s.recordSave(op.saveOperation, completed); err != nil {
			return err
		}
	}
	if err := s.stepMutation("completed"); err != nil {
		return err
	}
	if op.Kind == restoreOperation {
		if err := s.retireRestoredEntry(r, op); err != nil {
			return err
		}
	}
	return s.data.RemoveEditor(journalName(op.ID))
}
