package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
)

const (
	FoldUnconfirmed  = "path_key_fold_unconfirmed"
	ProfileMismatch  = "path_key_profile_mismatch"
	IndexUnavailable = "path_key_index_unavailable"
)

type IndexMetadata struct {
	pathkey.Version
	Generation uint64
}

type IndexedPath struct {
	RelativePath string
	Hash         [32]byte
	Bytes        []byte
	identity     fsroot.Identity
	verifyAlias  func(string) bool
}

// Equal folded bytes from the system table cannot prove file identity.
func (r IndexedPath) CheckExisting(codec pathkey.Codec, existing string) error {
	if err := codec.CheckConflict(existing, r.Bytes); err != nil {
		return err
	}
	if codec.UsesNTFSSystemTable() && existing != r.RelativePath &&
		(r.verifyAlias == nil || !r.verifyAlias(existing)) {
		return pathkey.ErrCollision
	}
	return nil
}

func (r *IndexedPath) bindIdentity(root fsroot.Registration, identity fsroot.Identity, previous string) {
	r.identity = identity
	name := r.RelativePath
	r.verifyAlias = func(existing string) bool {
		current, err := root.MarkdownIdentity(name)
		if err != nil || current != identity {
			return false
		}
		other, err := root.MarkdownIdentity(existing)
		return err == nil && other == identity || existing == previous && errors.Is(err, fs.ErrNotExist)
	}
}

type PathIndex interface {
	Metadata(context.Context, string) (IndexMetadata, error)
	LookupPath(context.Context, string, IndexMetadata, [32]byte) (string, error)
	PutPath(context.Context, string, IndexMetadata, pathkey.Codec, IndexedPath) error
	RebuildPaths(context.Context, string, IndexMetadata, pathkey.Codec, []IndexedPath, func() error) (IndexMetadata, error)
}

type PathProbe func(context.Context, fsroot.Registration) (pathkey.Codec, []string, error)
type WorkspaceProfileProbe func(context.Context, fsroot.Registration) (pathkey.Codec, error)

func ProbeWorkspaceProfile(ctx context.Context, root fsroot.Registration) (pathkey.Codec, error) {
	return root.IndexProfile(ctx)
}

func WithWorkspaceProfileProbe(s *Workspaces, probe WorkspaceProfileProbe) *Workspaces {
	s.profileProbe = probe
	return s
}

func ProbeWorkspacePaths(ctx context.Context, root fsroot.Registration) (pathkey.Codec, []string, error) {
	var paths []string
	codec, err := root.VisitIndexPaths(ctx, func(name string) error {
		paths = append(paths, name)
		return nil
	})
	return codec, paths, err
}

func NewIndexedWorkspaces(base *Workspaces, index PathIndex, probe PathProbe) *Workspaces {
	base.index = index
	base.probe = probe
	return base
}

func (r workspaceRecord) metadata() IndexMetadata {
	return IndexMetadata{Version: pathkey.Version{Profile: r.PathKeyProfile, Fold: r.PathKeyFoldVersion}, Generation: r.PathKeyGeneration}
}

func (s *Workspaces) indexStatus(ctx context.Context, r workspaceRecord) (pathkey.Codec, IndexMetadata, string) {
	if s.probe == nil {
		return pathkey.Codec{}, IndexMetadata{}, FoldUnconfirmed
	}
	var codec pathkey.Codec
	var err error
	if s.profileProbe != nil {
		codec, err = s.profileProbe(ctx, r.Root)
	} else {
		codec, _, err = s.probe(ctx, r.Root)
	}
	if err != nil || codec.Version().Profile == "" {
		return pathkey.Codec{}, IndexMetadata{}, FoldUnconfirmed
	}
	if s.index == nil || s.health(ctx).RequireWritable() != nil {
		return codec, IndexMetadata{}, IndexUnavailable
	}
	local := r.metadata()
	if local.Version != codec.Version() || local.Generation == 0 {
		return codec, IndexMetadata{}, ProfileMismatch
	}
	db, err := s.index.Metadata(ctx, r.ID)
	if err != nil {
		return codec, IndexMetadata{}, IndexUnavailable
	}
	if db != local {
		return codec, IndexMetadata{}, ProfileMismatch
	}
	return codec, db, ""
}

func indexedPath(root fsroot.Registration, codec pathkey.Codec, name string) (IndexedPath, error) {
	identity, err := root.MarkdownIdentity(name)
	if err != nil {
		return IndexedPath{}, err
	}
	data, hash, err := codec.Key(name)
	result := IndexedPath{RelativePath: name, Hash: hash, Bytes: data}
	if codec.UsesNTFSSystemTable() {
		result.bindIdentity(root, identity, "")
	}
	return result, err
}

func (s *Workspaces) PathKey(ctx context.Context, id, name string, write bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if write {
		if err := s.health(ctx).RequireWritable(); err != nil {
			return "", err
		}
	}
	r, err := s.findLocked(id)
	if err != nil {
		return "", err
	}
	codec, metadata, reason := s.indexStatus(ctx, r)
	if reason != "" {
		return "", ErrPathKey
	}
	row, err := indexedPath(r.Root, codec, name)
	if err != nil {
		return "", err
	}
	if write {
		err = s.index.PutPath(ctx, id, metadata, codec, row)
	} else {
		var existing string
		existing, err = s.index.LookupPath(ctx, id, metadata, row.Hash)
		if err == nil {
			err = row.CheckExisting(codec, existing)
		}
	}
	return hex.EncodeToString(row.Hash[:]), err
}

func (s *Workspaces) RebuildPathIndex(ctx context.Context, id string) error {
	if s.derived != nil {
		_, err := s.Reindex(ctx, id)
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.health(ctx).RequireWritable(); err != nil {
		return err
	}
	state, err := s.load()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(state.Workspaces, func(r workspaceRecord) bool { return r.ID == id })
	if i < 0 {
		return ErrUnknownWorkspace
	}
	r := &state.Workspaces[i]
	if s.index == nil || s.probe == nil {
		return ErrPathKey
	}
	codec, paths, err := s.probe(ctx, r.Root)
	if err != nil || codec.Version().Profile == "" {
		return ErrPathKey
	}
	rows := make([]IndexedPath, 0, len(paths))
	seen := make(map[[32]byte]struct{}, len(paths))
	for _, path := range paths {
		row, err := indexedPath(r.Root, codec, path)
		if err != nil {
			return err
		}
		if _, exists := seen[row.Hash]; exists {
			return pathkey.ErrCollision
		}
		seen[row.Hash] = struct{}{}
		rows = append(rows, row)
	}
	verify := func() error {
		current, names, err := s.probe(ctx, r.Root)
		if err != nil || current.Version() != codec.Version() || !slices.Equal(names, paths) {
			return ErrPathKey
		}
		if codec.UsesNTFSSystemTable() {
			for _, row := range rows {
				identity, err := r.Root.MarkdownIdentity(row.RelativePath)
				if err != nil || identity != row.identity {
					return fsroot.ErrChanged
				}
			}
		}
		return nil
	}
	published, err := s.index.RebuildPaths(ctx, id, r.metadata(), codec, rows, verify)
	if err != nil {
		return err
	}
	if published.Version != codec.Version() || published.Generation <= r.PathKeyGeneration {
		return errors.New("invalid path index publication")
	}
	// A crash between these publications leaves a generation mismatch, so retry stays safe.
	r.PathKeyProfile, r.PathKeyFoldVersion, r.PathKeyGeneration = published.Profile, published.Fold, published.Generation
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.data.PublishCatalog(body)
}
