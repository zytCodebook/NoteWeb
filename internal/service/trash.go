package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"sort"
	"time"

	"devknowledge/internal/appdata"
	"devknowledge/internal/fsroot"
)

type TrashManifest struct {
	Version      int       `json:"schema_version"`
	WorkspaceID  string    `json:"workspace_id"`
	OperationID  string    `json:"operation_id"`
	OriginalPath string    `json:"original_rel_path"`
	PathKey      *string   `json:"original_path_key"`
	NotePK       *uint64   `json:"note_pk"`
	Hash         string    `json:"content_hash"`
	Size         int64     `json:"size_bytes"`
	DeletedAt    time.Time `json:"deleted_at"`
	DeletedBy    string    `json:"deleted_by"`
	PayloadName  string    `json:"payload_name"`
}

type TrashEntry struct {
	EntryID        string    `json:"entryId"`
	RelativePath   string    `json:"relativePath"`
	Revision       string    `json:"revision"`
	Size           int64     `json:"sizeBytes"`
	DeletedAt      time.Time `json:"deletedAt"`
	RestorePending bool      `json:"restorePending,omitempty"`
}

func validTrash(m TrashManifest) bool {
	return m.Version == 1 && validID(m.WorkspaceID) && validID(m.OperationID) &&
		editPath(m.OriginalPath) == nil && (m.PathKey == nil || validDigest(*m.PathKey)) &&
		validDigest(m.Hash) && m.Size >= 0 && m.Size <= fsroot.MaxMarkdownBytes && !m.DeletedAt.IsZero() &&
		m.DeletedBy == "local" && m.PayloadName == "payload"
}

func readTrashManifest(dir *os.Root) (TrashManifest, error) {
	raw, err := appdata.ReadTrashFile(dir, "manifest.json", 16<<10)
	if err != nil {
		return TrashManifest{}, err
	}
	var m TrashManifest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&m) != nil || d.Decode(new(any)) != io.EOF || !validTrash(m) {
		return TrashManifest{}, ErrTrashInvalid
	}
	return m, nil
}

func sameManifest(a, b TrashManifest) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return bytes.Equal(ab, bb)
}

func verifiedPayload(dir *os.Root, root fsroot.Registration, m TrashManifest, name string) ([]byte, error) {
	if err := root.CheckPrivatePayload(name); err != nil {
		return nil, err
	}
	raw, err := appdata.ReadTrashFile(dir, name, fsroot.MaxMarkdownBytes)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != m.Size || fsroot.Revision(raw) != m.Hash {
		return nil, ErrTrashInvalid
	}
	return raw, nil
}

func openTrashEvidence(dir *os.Root, r fsroot.Registration, workspace, entry string) (TrashManifest, []byte, error) {
	if err := r.CheckPrivatePayload("manifest.json"); err != nil {
		return TrashManifest{}, nil, err
	}
	m, err := readTrashManifest(dir)
	if err != nil {
		return m, nil, err
	}
	if m.WorkspaceID != workspace || m.OperationID != entry {
		return m, nil, ErrTrashInvalid
	}
	data, err := verifiedPayload(dir, r, m, "payload")
	return m, data, err
}

func (s *Workspaces) readTrashEvidence(workspace, entry string) (TrashManifest, []byte, error) {
	dir, err := s.data.OpenTrash(workspace, entry, false)
	if err != nil {
		return TrashManifest{}, nil, err
	}
	defer dir.Close()
	root, err := fsroot.Resolve(dir.Name())
	if err != nil {
		return TrashManifest{}, nil, err
	}
	return openTrashEvidence(dir, root, workspace, entry)
}

func (s *Workspaces) publishTrashManifest(dir *os.Root, m TrashManifest) error {
	if current, err := readTrashManifest(dir); err == nil {
		if sameManifest(current, m) {
			return nil
		}
		return ErrTrashInvalid
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ErrTrashInvalid
	}
	if err := dir.Remove("manifest.json.tmp"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fsroot.ErrDurability
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := appdata.WriteTrashTemp(dir, "manifest.json.tmp", raw, func() error { return s.stepMutation("manifest_written") }); err != nil {
		return errors.Join(fsroot.ErrDurability, err)
	}
	if err := s.stepMutation("manifest_temp"); err != nil {
		return err
	}
	if err := appdata.PublishTrashFile(dir, "manifest.json.tmp", "manifest.json"); err != nil {
		return fsroot.ErrDurability
	}
	return s.stepMutation("manifest_published")
}

func (s *Workspaces) copyTrashPayload(dir *os.Root, root fsroot.Registration, m TrashManifest, data []byte) error {
	if err := dir.Remove("payload.part"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fsroot.ErrDurability
	}
	if err := appdata.WriteTrashTemp(dir, "payload.part", data, func() error { return s.stepMutation("payload_written") }); err != nil {
		return errors.Join(fsroot.ErrDurability, err)
	}
	if err := s.stepMutation("payload_temp"); err != nil {
		return err
	}
	if _, err := verifiedPayload(dir, root, m, "payload.part"); err != nil {
		return errors.Join(fsroot.ErrDurability, err)
	}
	if err := s.stepMutation("payload_verified"); err != nil {
		return err
	}
	if err := appdata.PublishTrashFile(dir, "payload.part", "payload"); err != nil {
		return fsroot.ErrDurability
	}
	return s.stepMutation("payload_published")
}

func (s *Workspaces) applyDelete(r workspaceRecord, op savedOperation) error {
	m := *op.Trash
	source, sourceData, srcErr := r.Root.Snapshot(op.RelativePath)
	absent := errors.Is(srcErr, fs.ErrNotExist)
	if srcErr != nil && !absent {
		return srcErr
	}
	expected := fsroot.Snapshot{Revision: op.Before, Identity: op.BeforeIdentity}
	if !absent && op.state == fsApplied {
		return errMutationSuperseded
	}
	if !absent && source != expected {
		return &fsroot.RevisionConflict{Revision: source.Revision}
	}
	dir, err := s.data.OpenTrash(r.ID, m.OperationID, !absent)
	if err != nil {
		if absent {
			return ErrTrashInvalid
		}
		return errors.Join(fsroot.ErrDurability, err)
	}
	defer dir.Close()
	root, err := fsroot.Resolve(dir.Name())
	if err != nil {
		return errors.Join(fsroot.ErrDurability, err)
	}
	if err := s.stepMutation("entry_ready"); err != nil {
		return err
	}
	current, manifestErr := readTrashManifest(dir)
	if manifestErr == nil && !sameManifest(current, m) || manifestErr != nil && !errors.Is(manifestErr, fs.ErrNotExist) {
		return ErrTrashInvalid
	}
	_, payloadErr := verifiedPayload(dir, root, m, "payload")
	if payloadErr != nil && !errors.Is(payloadErr, fs.ErrNotExist) {
		return ErrTrashInvalid
	}
	if absent {
		if payloadErr != nil || manifestErr != nil {
			return ErrTrashInvalid
		}
		_, _, err := openTrashEvidence(dir, root, r.ID, m.OperationID)
		return err
	}
	if r.AccessMode != "read_write" {
		return ErrReadOnly
	}
	if err := s.checkEditPath(r.ID, op.RelativePath, op.Project); err != nil {
		return err
	}
	if errors.Is(payloadErr, fs.ErrNotExist) {
		// The same-volume attempt holds the exact source through the manifest
		// publication and move. An incompatible ACL requires a private copy.
		err := s.stepMutation("before_trash_move")
		if err == nil {
			err = r.Root.MoveMarkdownToTrash(op.RelativePath, expected, root, func() error {
				if err := s.publishTrashManifest(dir, m); err != nil {
					return err
				}
				return root.CheckPrivatePayload("manifest.json")
			})
		}
		if err == nil {
			if err := s.stepMutation("payload_moved"); err != nil {
				return err
			}
			_, _, err := openTrashEvidence(dir, root, r.ID, m.OperationID)
			return err
		}
		if !errors.Is(err, fsroot.ErrTrashCopyRequired) {
			return err
		}
		if err := s.copyTrashPayload(dir, root, m, sourceData); err != nil {
			return err
		}
	}
	if err := s.publishTrashManifest(dir, m); err != nil {
		return err
	}
	if _, _, err := openTrashEvidence(dir, root, r.ID, m.OperationID); err != nil {
		return err
	}
	if err := s.stepMutation("before_source_remove"); err != nil {
		return err
	}
	if err := r.Root.RemoveMarkdownAfterCopy(op.RelativePath, expected); err != nil {
		return err
	}
	now, _, err := r.Root.Snapshot(op.RelativePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return &fsroot.RevisionConflict{Revision: now.Revision, Recovery: true}
}

func (s *Workspaces) Trash(id string) ([]TrashEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, err := s.findLocked(id)
	if err != nil {
		return nil, err
	}
	ids, err := s.data.TrashEntries(id)
	if err != nil {
		return nil, err
	}
	entries := []TrashEntry{}
	restores, err := s.pendingRestores(id)
	if err != nil {
		return nil, err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	for _, entry := range ids {
		m, _, err := s.readTrashEvidence(id, entry)
		if err != nil {
			continue // Incomplete or quarantined evidence stays on disk.
		}
		op, err := s.readSave(journalName(entry))
		if (err != nil && !errors.Is(err, fs.ErrNotExist)) || (err == nil && op.state != fsApplied && op.state != indexApplied && op.state != completed && op.state != superseded) {
			continue
		}
		var restored bool
		if op, ok := restores[entry]; ok {
			snapshot, _, err := r.Root.Snapshot(m.OriginalPath)
			restored = err == nil && snapshot.Revision == m.Hash && s.isRestoreIdentity(op.ID, snapshot.Identity)
		}
		entries = append(entries, TrashEntry{entry, m.OriginalPath, m.Hash, m.Size, m.DeletedAt, restored})
	}
	return entries, nil
}

func (s *Workspaces) pendingRestores(workspace string) (map[string]savedOperation, error) {
	result := map[string]savedOperation{}
	names, err := s.data.EditorNames("editor-journal-")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		op, err := s.readSave(name)
		if err != nil {
			return nil, err
		}
		if op.Workspace == workspace && op.Kind == restoreOperation &&
			(op.state == fsApplied || op.state == indexApplied || op.state == completed) {
			result[op.Trash.OperationID] = op
		}
	}
	return result, nil
}

func (s *Workspaces) RestoreTrash(ctx context.Context, id, entry string) (MutationResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.editable(ctx, id)
	if err != nil {
		return MutationResult{}, err
	}
	if !validID(entry) {
		return MutationResult{}, fsroot.ErrPath
	}
	if !r.Root.WriteSupported() {
		return MutationResult{}, fsroot.ErrDurability
	}
	m, _, err := s.readTrashEvidence(id, entry)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			err = ErrTrashInvalid
		}
		return MutationResult{}, err
	}
	pending, err := s.readSave(journalName(entry))
	if err == nil && (pending.state == intent || pending.state == abandoned || pending.state == quarantined) {
		return MutationResult{}, ErrTrashInvalid
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return MutationResult{}, err
	}
	if err := s.checkMutationOverlap(id, m.OriginalPath); err != nil {
		return MutationResult{}, err
	}
	if occupied, err := r.Root.ObserveRestoreTarget(ctx, m.OriginalPath); err != nil {
		return MutationResult{}, err
	} else if occupied != nil {
		return MutationResult{}, &OccupiedRestore{CurrentHash: occupied.Revision, TrashHash: m.Hash}
	}
	op := saveOperation{ID: newWorkspaceID(time.Now()), Workspace: id, RelativePath: m.OriginalPath,
		Before: m.Hash, After: m.Hash, Kind: restoreOperation, Trash: &m}
	if err := s.recordSave(op, intent); err != nil {
		return MutationResult{}, err
	}
	if err := s.stepMutation("restore_intent"); err != nil {
		return MutationResult{}, err
	}
	return s.applyMutation(ctx, r, savedOperation{saveOperation: op, state: intent}, false)
}

func (s *Workspaces) applyRestore(ctx context.Context, r workspaceRecord, op savedOperation) ([]byte, error) {
	m, data, err := s.readTrashEvidence(r.ID, op.Trash.OperationID)
	if err != nil || !sameManifest(m, *op.Trash) {
		return nil, ErrTrashInvalid
	}
	occupied, err := r.Root.ObserveRestoreTarget(ctx, op.RelativePath)
	if err != nil {
		return nil, err
	}
	if occupied != nil {
		if occupied.Revision == m.Hash && s.isRestoreIdentity(op.ID, occupied.Identity) {
			return data, nil
		}
		return nil, &OccupiedRestore{CurrentHash: occupied.Revision, TrashHash: m.Hash}
	}
	if op.state != intent {
		return nil, &fsroot.RevisionConflict{}
	}
	if r.AccessMode != "read_write" {
		return nil, ErrReadOnly
	}
	if err := r.Root.RestoreMarkdown(op.RelativePath, data, func(id fsroot.Identity) error {
		raw, err := json.Marshal(id)
		if err != nil {
			return err
		}
		return s.data.PublishEditor(restoreIdentityName(op.ID), raw)
	}, func() error {
		return s.stepMutation("restore_pre_publish")
	}); err != nil {
		var conflict *fsroot.RevisionConflict
		if errors.As(err, &conflict) {
			occupied, _ := r.Root.ObserveRestoreTarget(ctx, op.RelativePath)
			if occupied != nil {
				conflict.Revision = occupied.Revision
			}
			return nil, &OccupiedRestore{CurrentHash: conflict.Revision, TrashHash: m.Hash}
		}
		return nil, err
	}
	return data, nil
}

func restoreIdentityName(id string) string { return "editor-restore-" + id + ".json" }

func (s *Workspaces) isRestoreIdentity(op string, actual fsroot.Identity) bool {
	var expected fsroot.Identity
	raw, err := s.data.ReadEditor(restoreIdentityName(op), 1024)
	return err == nil && json.Unmarshal(raw, &expected) == nil && expected == actual
}

func (s *Workspaces) retireRestoredEntry(r workspaceRecord, op savedOperation) error {
	if dir, err := s.data.OpenTrash(r.ID, op.Trash.OperationID, false); errors.Is(err, fs.ErrNotExist) {
		return s.data.RemoveEditor(restoreIdentityName(op.ID))
	} else if err != nil {
		return err
	} else {
		dir.Close()
	}
	target, _, err := r.Root.Snapshot(op.RelativePath)
	if err != nil || target.Revision != op.After || !s.isRestoreIdentity(op.ID, target.Identity) {
		return &fsroot.RevisionConflict{Revision: target.Revision, Recovery: true}
	}
	release, err := r.Root.GuardRestoredMarkdown(op.RelativePath, target)
	if err != nil {
		return err
	}
	defer release()
	if err := s.data.RetireTrash(r.ID, op.Trash.OperationID); err != nil {
		return err
	}
	return s.data.RemoveEditor(restoreIdentityName(op.ID))
}
