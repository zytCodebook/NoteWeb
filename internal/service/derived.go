package service

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/notemeta"
	"devknowledge/internal/pathkey"
)

type IndexedNote struct {
	IndexedPath
	ContentHash string
	Size        int64
	Mtime       int64
	Note        notemeta.Note
}

type DerivedIndex interface {
	ProjectionReady(context.Context, string, IndexMetadata) (bool, error)
	RebuildNotes(context.Context, string, IndexMetadata, pathkey.Codec, []IndexedNote, func() error) (IndexMetadata, error)
	ReconcileNotes(context.Context, string, IndexMetadata, pathkey.Codec, []IndexedNote, func() error) (int, error)
	SearchPage(context.Context, []SearchScope, SearchQuery, SearchKey, int) ([]SearchCandidate, error)
}

type Diagnostic struct {
	Path string `json:"relativePath"`
	Code string `json:"code"`
}

type ReindexResult struct {
	Workspace   string       `json:"workspaceId"`
	Generation  uint64       `json:"generation,omitempty"`
	Notes       int          `json:"notes"`
	State       string       `json:"state"`
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

func NewDerivedWorkspaces(s *Workspaces, index DerivedIndex) *Workspaces {
	s.derived = index
	s.freshness = make(map[string]string)
	return s
}

func (s *Workspaces) freshnessState(id string) string {
	s.freshMu.RLock()
	defer s.freshMu.RUnlock()
	return s.freshness[id]
}

func (s *Workspaces) publishFreshness(id, state string) {
	s.freshMu.Lock()
	defer s.freshMu.Unlock()
	s.freshness[id] = state
}

func (s *Workspaces) markAllPending() {
	s.freshMu.Lock()
	defer s.freshMu.Unlock()
	for id := range s.freshness {
		s.freshness[id] = "pending"
	}
}

func (s *Workspaces) scanNotes(ctx context.Context, r workspaceRecord, codec pathkey.Codec, paths []string, excluded map[string]bool) ([]IndexedNote, []Diagnostic, error) {
	rows := make([]IndexedNote, 0, len(paths))
	var diagnostics []Diagnostic
	seen := map[[32]byte]bool{}
	declared := map[string]string{}
	for _, name := range paths {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if excluded[name] {
			diagnostics = append(diagnostics, Diagnostic{name, "journal_quarantined"})
			continue
		}
		snapshot, body, mtime, err := r.Root.IndexSnapshot(name)
		if errors.Is(err, fsroot.ErrDocument) {
			diagnostics = append(diagnostics, Diagnostic{name, "document_unsupported"})
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		key, hash, err := codec.Key(name)
		if err != nil {
			return nil, nil, err
		}
		if seen[hash] {
			return nil, nil, pathkey.ErrCollision
		}
		seen[hash] = true
		meta := notemeta.Parse(name, body)
		for _, code := range meta.Diagnostics {
			diagnostics = append(diagnostics, Diagnostic{name, code})
		}
		if meta.ID != nil {
			if _, ok := declared[*meta.ID]; ok {
				diagnostics = append(diagnostics, Diagnostic{name, "duplicate_note_id"})
			}
			declared[*meta.ID] = name
		}
		row := IndexedPath{RelativePath: name, Hash: hash, Bytes: key}
		if codec.UsesNTFSSystemTable() {
			row.bindIdentity(r.Root, snapshot.Identity, "")
		}
		rows = append(rows, IndexedNote{IndexedPath: row, ContentHash: snapshot.Revision, Size: int64(len(body)), Mtime: mtime, Note: meta})
	}
	return rows, diagnostics, nil
}

func (s *Workspaces) syncNoteIndex(ctx context.Context, state *catalog, i int, force bool) (ReindexResult, error) {
	r := &state.Workspaces[i]
	result := ReindexResult{Workspace: r.ID, State: "pending"}
	if s.derived == nil || s.index == nil || s.probe == nil {
		return result, ErrPathKey
	}
	if err := s.health(ctx).RequireWritable(); err != nil {
		return result, err
	}
	if !r.Root.Available() {
		return result, fsroot.ErrUnavailable
	}
	codec, names, err := s.probe(ctx, r.Root)
	if err != nil || codec.Version().Profile == "" {
		return result, ErrPathKey
	}
	db, err := s.index.Metadata(ctx, r.ID)
	if err != nil {
		return result, err
	}
	local := r.metadata()
	rebuild := force || (local == (IndexMetadata{}) && db == (IndexMetadata{}))
	if !rebuild {
		if db != local || local.Generation == 0 || local.Version != codec.Version() {
			return result, ErrPathKey
		}
		ready, err := s.derived.ProjectionReady(ctx, r.ID, local)
		if err != nil {
			return result, err
		}
		rebuild = !ready
	}
	excluded, err := s.quarantinedPaths(r.ID)
	if err != nil {
		return result, err
	}
	rows, diagnostics, err := s.scanNotes(ctx, *r, codec, names, excluded)
	if err != nil {
		return result, err
	}
	result.Diagnostics, result.Notes = diagnostics, len(rows)
	verify := func() error {
		current, latest, err := s.probe(ctx, r.Root)
		if err != nil || current.Version() != codec.Version() || !samePaths(names, latest) {
			return fsroot.ErrChanged
		}
		for _, row := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			snapshot, _, mtime, err := r.Root.IndexSnapshot(row.RelativePath)
			if err != nil || snapshot.Revision != row.ContentHash || mtime != row.Mtime ||
				(codec.UsesNTFSSystemTable() && snapshot.Identity != row.identity) {
				return fsroot.ErrChanged
			}
		}
		return nil
	}
	if rebuild {
		next, err := s.derived.RebuildNotes(ctx, r.ID, local, codec, rows, verify)
		if err != nil {
			return result, err
		}
		if next.Version != codec.Version() || next.Generation <= max(local.Generation, db.Generation) {
			return result, ErrPathKey
		}
		r.PathKeyProfile, r.PathKeyFoldVersion, r.PathKeyGeneration = next.Profile, next.Fold, next.Generation
		body, err := json.Marshal(state)
		if err != nil {
			return result, err
		}
		if err := s.data.PublishCatalog(body); err != nil {
			return result, err
		}
		local = next
	} else {
		renames, err := s.derived.ReconcileNotes(ctx, r.ID, local, codec, rows, verify)
		if err != nil {
			return result, err
		}
		if renames > 0 {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{Code: "external_rename_associated"})
		}
	}
	result.State, result.Generation = "current", local.Generation
	return result, nil
}

func samePaths(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// Reindex is called under process writer exclusion. Each selected workspace is
// independently atomic in MySQL, with catalog generation publication after commit.
func (s *Workspaces) Reindex(ctx context.Context, id string) ([]ReindexResult, error) {
	if err := s.health(ctx).RequireWritable(); err != nil {
		return nil, err
	}
	if err := s.replayBeforeReindex(ctx, id); err != nil {
		return nil, err
	}
	return s.reconcile(ctx, id, true)
}

func (s *Workspaces) reconcile(ctx context.Context, id string, force bool) ([]ReindexResult, error) {
	healthErr := s.health(ctx).RequireWritable()
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load()
	if err != nil {
		return nil, err
	}
	var results []ReindexResult
	var failures error
	for i := range state.Workspaces {
		r := &state.Workspaces[i]
		if id != "" && r.ID != id {
			continue
		}
		if healthErr != nil {
			s.publishFreshness(r.ID, "pending")
			results = append(results, ReindexResult{Workspace: r.ID, State: "pending", Diagnostics: []Diagnostic{{Code: reconcileReason(healthErr)}}})
			continue
		}
		result, err := s.syncNoteIndex(ctx, &state, i, force)
		// Reload the persisted catalog after any failure, including a failure
		// between DB commit and local publication, before rebuilding another workspace.
		if err != nil {
			failures = errors.Join(failures, err)
			persisted, loadErr := s.load()
			if loadErr != nil {
				return results, errors.Join(failures, loadErr)
			}
			state = persisted
			result.Diagnostics = append(result.Diagnostics, Diagnostic{Code: reconcileReason(err)})
		}
		s.publishFreshness(result.Workspace, result.State)
		results = append(results, result)
	}
	if id != "" && len(results) == 0 {
		return nil, ErrUnknownWorkspace
	}
	if healthErr != nil {
		return results, healthErr
	}
	return results, failures
}

func reconcileReason(err error) string {
	var rejected *WriteRejection
	if errors.As(err, &rejected) {
		return rejected.Code
	}
	switch {
	case errors.Is(err, ErrPathKey):
		return "path_key_unavailable"
	case errors.Is(err, fsroot.ErrUnavailable):
		return "workspace_unavailable"
	case errors.Is(err, fsroot.ErrChanged):
		return "workspace_changed_during_scan"
	case errors.Is(err, pathkey.ErrCollision):
		return "path_key_collision"
	default:
		return "reconciliation_failed"
	}
}
