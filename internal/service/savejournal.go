package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io/fs"
	"sort"
	"strings"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
)

type saveState string

const (
	intent       saveState = "INTENT"
	fsApplied    saveState = "FS_APPLIED"
	indexApplied saveState = "INDEX_APPLIED"
	completed    saveState = "COMPLETED"
	abandoned    saveState = "ABANDONED"
	quarantined  saveState = "QUARANTINED"
	superseded   saveState = "SUPERSEDED"
)

var errSaveJournal = errors.New("save journal cannot be validated")

type saveOperation struct {
	ID                 string          `json:"operation_id"`
	Workspace          string          `json:"workspace_id"`
	Project            string          `json:"project_id,omitempty"`
	RelativePath       string          `json:"rel_path"`
	SourceRelativePath string          `json:"copy_source,omitempty"`
	Before             string          `json:"before_hash"`
	After              string          `json:"after_hash"`
	BeforeIdentity     fsroot.Identity `json:"before_identity"`
	Assets             []saveAsset     `json:"assets,omitempty"`
	DraftVersion       *uint64         `json:"draft_version,omitempty"`
	Kind               string          `json:"kind,omitempty"`
	NewRelativePath    string          `json:"new_rel_path,omitempty"`
	Trash              *TrashManifest  `json:"trash,omitempty"`
}

type saveTransition struct {
	Sequence  int            `json:"seq"`
	State     saveState      `json:"state"`
	Operation *saveOperation `json:"operation,omitempty"`
}

type saveLine struct {
	Body json.RawMessage `json:"record"`
	CRC  uint32          `json:"crc32"`
}

type savedOperation struct {
	saveOperation
	state    saveState
	sequence int
	bytes    []byte
}

func journalName(id string) string     { return "editor-journal-" + id + ".jsonl" }
func spillName(id string) string       { return "editor-spill-" + id + ".after" }
func beforeSpillName(id string) string { return "editor-spill-" + id + ".before" }

func validTransition(from, to saveState) bool {
	switch from {
	case "":
		return to == intent
	case intent:
		return to == fsApplied || to == abandoned || to == quarantined
	case fsApplied:
		return to == indexApplied || to == quarantined || to == superseded
	case indexApplied:
		return to == completed || to == quarantined
	}
	return false
}

func (s *Workspaces) readSave(name string) (savedOperation, error) {
	data, err := s.data.ReadEditor(name, 512<<10)
	if err != nil {
		return savedOperation{}, err
	}
	if len(data) == 0 || data[len(data)-1] != '\n' {
		return savedOperation{}, errSaveJournal
	}
	result := savedOperation{bytes: data}
	for _, line := range bytes.Split(data[:len(data)-1], []byte{'\n'}) {
		var record saveLine
		var next saveTransition
		if json.Unmarshal(line, &record) != nil || crc32.ChecksumIEEE(record.Body) != record.CRC || json.Unmarshal(record.Body, &next) != nil ||
			next.Sequence != result.sequence+1 || !validTransition(result.state, next.State) {
			return savedOperation{}, errSaveJournal
		}
		if next.Sequence == 1 {
			if next.Operation == nil {
				return savedOperation{}, errSaveJournal
			}
			result.saveOperation = *next.Operation
		} else if next.Operation != nil {
			return savedOperation{}, errSaveJournal
		}
		result.sequence, result.state = next.Sequence, next.State
	}
	if !validID(result.ID) || journalName(result.ID) != name || !validID(result.Workspace) || (result.Project != "" && !validID(result.Project)) || editPath(result.RelativePath) != nil ||
		!validDigest(result.Before) || !validDigest(result.After) {
		return savedOperation{}, errSaveJournal
	}
	if result.SourceRelativePath != "" && editPath(result.SourceRelativePath) != nil {
		return savedOperation{}, errSaveJournal
	}
	if !validMutationRecord(result.saveOperation) {
		return savedOperation{}, errSaveJournal
	}
	for _, asset := range result.Assets {
		if !validID(asset.Stage) || editPath(asset.Document) != nil || fsroot.ValidateRelative(asset.Path, false) != nil || !validDigest(asset.Hash) {
			return savedOperation{}, errSaveJournal
		}
	}
	return result, nil
}

func (s *Workspaces) recordSave(op saveOperation, state saveState) error {
	name := journalName(op.ID)
	current, err := s.readSave(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !validTransition(current.state, state) {
		return errSaveJournal
	}
	next := saveTransition{Sequence: current.sequence + 1, State: state}
	if state == intent {
		next.Operation = &op
	}
	body, err := json.Marshal(next)
	if err != nil {
		return err
	}
	line, err := json.Marshal(saveLine{body, crc32.ChecksumIEEE(body)})
	if err != nil {
		return err
	}
	return s.data.PublishEditor(name, append(append(current.bytes, line...), '\n'))
}

func (s *Workspaces) pendingSave(id, name string) (string, error) {
	names, err := s.data.EditorNames("editor-journal-")
	if err != nil {
		return "", err
	}
	var state string
	for _, file := range names {
		op, err := s.readSave(file)
		if err != nil {
			return "", err
		}
		if op.Workspace != id || (op.RelativePath != name && op.NewRelativePath != name) {
			continue
		}
		if op.state == quarantined {
			return "recovery_required", nil
		}
		if op.state == intent || op.state == fsApplied || op.state == indexApplied {
			state = "pending_reindex"
		}
	}
	return state, nil
}

func (s *Workspaces) finishSave(ctx context.Context, r workspaceRecord, op saveOperation, data []byte) error {
	current, _, err := r.Root.Snapshot(op.RelativePath)
	if err != nil || current.Revision != op.After {
		return &fsroot.RevisionConflict{Revision: current.Revision}
	}
	if op.DraftVersion != nil {
		draft, err := s.loadDraft(r.ID, op.RelativePath)
		if err != nil {
			return err
		}
		if draft.DraftVersion == *op.DraftVersion {
			if _, err := s.advanceDraft(r.ID, op.RelativePath, draft, nil); err != nil {
				return err
			}
		}
	}
	if err := s.verifyPublishedAssets(r, op); err != nil {
		return err
	}
	if err := s.health(ctx).RequireWritable(); err != nil {
		return err
	}
	if s.notes == nil {
		return ErrPathKey
	}
	codec, metadata, reason := s.indexStatus(ctx, r)
	if reason != "" {
		return ErrPathKey
	}
	key, hash, err := codec.Key(op.RelativePath)
	if err != nil {
		return err
	}
	row := IndexedPath{RelativePath: op.RelativePath, Hash: hash, Bytes: key}
	if codec.UsesNTFSSystemTable() {
		row.bindIdentity(r.Root, current.Identity, "")
	}
	if err := s.notes.ApplyNote(ctx, op.ID, r.ID, metadata, codec, row, data); err != nil {
		return err
	}
	if err := s.recordSave(op, indexApplied); err != nil {
		return err
	}
	return s.completeSave(op)
}

func (s *Workspaces) completeSave(op saveOperation) error {
	if err := s.recordSave(op, completed); err != nil {
		return err
	}
	return s.cleanSave(op)
}

func (s *Workspaces) cleanSave(op saveOperation) error {
	if err := s.data.RemoveEditor(spillName(op.ID)); err != nil {
		return err
	}
	if err := s.data.RemoveEditor(beforeSpillName(op.ID)); err != nil {
		return err
	}
	return s.data.RemoveEditor(journalName(op.ID))
}

func (s *Workspaces) verifyPublishedAssets(r workspaceRecord, op saveOperation) error {
	for _, asset := range op.Assets {
		data, _, err := r.Root.ReadImage(asset.Path)
		if err != nil || fsroot.Revision(data) != asset.Hash {
			return ErrAssetCollision
		}
	}
	return nil
}

// ReplaySaves is safe to invoke on startup, on recovery or periodically. An
// FS_APPLIED record never causes a second workspace file write.
func (s *Workspaces) ReplaySaves(ctx context.Context) error {
	if err := s.health(ctx).RequireWritable(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := s.data.EditorNames("editor-journal-")
	if err != nil {
		return err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	var result error
	for _, name := range names {
		if ctx.Err() != nil {
			return errors.Join(result, ctx.Err())
		}
		op, err := s.readSave(name)
		if err == nil {
			err = s.replaySave(ctx, op)
		}
		result = errors.Join(result, err)
	}
	return result
}

func (s *Workspaces) replayBeforeReindex(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := s.data.EditorNames("editor-journal-")
	if err != nil {
		return err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		op, err := s.readSave(name)
		if err != nil {
			return err
		}
		if id != "" && op.Workspace != id {
			continue
		}
		if err := s.replaySave(ctx, op); err != nil {
			// A filesystem-applied operation can wait for the new index generation.
			if current, readErr := s.readSave(name); readErr == nil && current.state == fsApplied &&
				(errors.Is(err, ErrPathKey) || errors.Is(err, pathkey.ErrCollision)) {
				continue
			}
			return err
		}
	}
	return nil
}

func (s *Workspaces) quarantinedPaths(id string) (map[string]bool, error) {
	names, err := s.data.EditorNames("editor-journal-")
	if err != nil {
		return nil, err
	}
	paths := map[string]bool{}
	for _, name := range names {
		op, err := s.readSave(name)
		if err != nil {
			return nil, err
		}
		if op.Workspace == id && op.state == quarantined {
			paths[op.RelativePath] = true
			if op.NewRelativePath != "" {
				paths[op.NewRelativePath] = true
			}
		}
	}
	return paths, nil
}

func (s *Workspaces) replaySave(ctx context.Context, op savedOperation) error {
	if op.Kind != "" {
		if op.state == abandoned || op.state == quarantined || op.state == superseded {
			return nil
		}
		r, err := s.findLocked(op.Workspace)
		if err != nil {
			return err
		}
		_, err = s.applyMutation(ctx, r, op, true)
		return err
	}
	switch op.state {
	case completed, abandoned:
		return s.cleanSave(op.saveOperation)
	case quarantined:
		return nil
	}
	r, err := s.findLocked(op.Workspace)
	if err != nil {
		return err
	}
	current, data, err := r.Root.Snapshot(op.RelativePath)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	if current.Revision != op.After {
		absentBefore := op.Before == strings.Repeat("0", 64)
		if op.state != intent || missing != absentBefore || (!missing && (current.Revision != op.Before || current.Identity != op.BeforeIdentity)) {
			return s.recordSave(op.saveOperation, quarantined)
		}
		if r.AccessMode != "read_write" || r.Root.Network() {
			return ErrReadOnly
		}
		data, err = s.data.ReadEditor(spillName(op.ID), fsroot.MaxMarkdownBytes)
		if err != nil || fsroot.Revision(data) != op.After {
			if err := s.recordSave(op.saveOperation, abandoned); err != nil {
				return err
			}
			return s.cleanSave(op.saveOperation)
		}
		var before *fsroot.Snapshot
		if !missing {
			before = &current
		}
		var releaseAssets func()
		defer func() {
			if releaseAssets != nil {
				releaseAssets()
			}
		}()
		commit := func() error {
			if err := s.checkEditPath(op.Workspace, op.RelativePath, op.Project); err != nil {
				return err
			}
			if op.SourceRelativePath != "" {
				if err := s.checkEditPath(op.Workspace, op.SourceRelativePath, op.Project); err != nil {
					return err
				}
			}
			if err := s.health(ctx).RequireWritable(); err != nil {
				return err
			}
			original := op.RelativePath
			if op.SourceRelativePath != "" {
				original = op.SourceRelativePath
			}
			if err := s.verifyCopyImages(r, original, op.RelativePath, string(data), op.Assets); err != nil {
				return err
			}
			for _, asset := range op.Assets {
				item, err := s.loadAttachment(op.Workspace, asset.Document, asset.Stage)
				if err != nil || fsroot.Revision(item.data) != asset.Hash {
					return ErrAssetCollision
				}
				if err := s.publishAttachment(r, asset, item); err != nil {
					return err
				}
			}
			var err error
			releaseAssets, err = s.guardAssets(r, op.saveOperation)
			return err
		}
		if err := r.Root.PublishMarkdownRecoverable(op.RelativePath, before, data, op.ID, commit); err != nil {
			return err
		}
	}
	if op.state == indexApplied {
		return s.completeSave(op.saveOperation)
	}
	if op.state == intent {
		if err := s.recordSave(op.saveOperation, fsApplied); err != nil {
			return err
		}
	}
	return s.finishSave(ctx, r, op.saveOperation, data)
}
