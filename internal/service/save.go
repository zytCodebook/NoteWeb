package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"time"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

type NoteIndex interface {
	ApplyNote(context.Context, string, string, IndexMetadata, pathkey.Codec, IndexedPath, []byte) error
}

func NewEditorWorkspaces(workspaces *Workspaces, index NoteIndex) *Workspaces {
	workspaces.notes = index
	return workspaces
}

type DocumentWrite struct {
	RelativePath       string   `json:"relativePath"`
	SourceRelativePath string   `json:"sourceRelativePath,omitempty"`
	ProjectID          string   `json:"projectId,omitempty"`
	Markdown           *string  `json:"markdown,omitempty"`
	ExpectedRevision   string   `json:"expectedRevision,omitempty"`
	DraftVersion       *uint64  `json:"draftVersion,omitempty"`
	StagedImages       []string `json:"stagedImages,omitempty"`
}

type Document struct {
	WorkspaceID    string   `json:"workspaceId"`
	RelativePath   string   `json:"relativePath"`
	PathKey        *string  `json:"pathKey"`
	Markdown       string   `json:"markdown"`
	Revision       string   `json:"revision"`
	Capabilities   []string `json:"capabilities"`
	DraftAvailable bool     `json:"draftAvailable"`
	DraftVersion   uint64   `json:"draftVersion"`
	IndexState     string   `json:"indexState,omitempty"`
}

func (s *Workspaces) Document(ctx context.Context, id, name string) (Document, error) {
	return s.ScopedDocument(ctx, id, name, "")
}

func (s *Workspaces) ScopedDocument(ctx context.Context, id, name, project string) (Document, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.checkProject(id, project, name, false); err != nil {
		return Document{}, err
	}
	r, err := s.findLocked(id)
	if err != nil {
		return Document{}, err
	}
	snapshot, data, err := r.Root.Snapshot(name)
	if err != nil {
		return Document{}, err
	}
	draft, err := s.loadDraft(id, name)
	if err != nil && !errors.Is(err, ErrDraftState) {
		return Document{}, err
	}
	result := s.document(ctx, r, name, string(data), snapshot.Revision, draft)
	result.IndexState, _ = s.pendingSave(id, name)
	return result, nil
}

func (s *Workspaces) document(ctx context.Context, r workspaceRecord, name, source, revision string, draft DraftState) Document {
	return Document{WorkspaceID: r.ID, RelativePath: name, Markdown: source, Revision: revision,
		Capabilities: s.capabilities(ctx, r), DraftAvailable: draft.Draft != nil, DraftVersion: draft.DraftVersion}
}

func (s *Workspaces) WriteDocument(ctx context.Context, id string, req DocumentWrite, create bool) (Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.editable(ctx, id)
	if err != nil {
		return Document{}, err
	}
	if err := s.checkEditPath(id, req.RelativePath, req.ProjectID); err != nil {
		return Document{}, err
	}
	if err := s.checkMutationOverlap(id, req.RelativePath, req.SourceRelativePath); err != nil {
		return Document{}, err
	}
	var before *fsroot.Snapshot
	var beforeData []byte
	var source string
	var stages []string
	draftPath := req.RelativePath
	if req.SourceRelativePath != "" {
		draftPath = req.SourceRelativePath
	}
	if err := s.checkEditPath(id, draftPath, req.ProjectID); err != nil {
		return Document{}, err
	}
	draft, err := s.loadDraft(id, draftPath)
	if err != nil {
		return Document{}, err
	}
	if req.DraftVersion != nil && draft.DraftVersion != *req.DraftVersion {
		return Document{}, ErrDraftVersion
	}
	if create {
		if req.Markdown != nil || req.ExpectedRevision != "" || len(req.StagedImages) != 0 {
			return Document{}, fsroot.ErrPath
		}
		if req.SourceRelativePath != "" {
			if req.DraftVersion == nil || draft.Draft == nil || draftPath == req.RelativePath {
				return Document{}, ErrDraftVersion
			}
			source, stages = draft.Draft.Source, draft.Draft.StagedImages
		} else if req.DraftVersion != nil {
			return Document{}, fsroot.ErrPath
		}
		if observed, _, err := r.Root.Snapshot(req.RelativePath); err == nil {
			return Document{}, &fsroot.RevisionConflict{Revision: observed.Revision}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return Document{}, err
		}
	} else {
		if req.SourceRelativePath != "" || req.Markdown == nil || !validDigest(req.ExpectedRevision) {
			return Document{}, fsroot.ErrPath
		}
		observed, data, err := r.Root.Snapshot(req.RelativePath)
		if errors.Is(err, fs.ErrNotExist) {
			return Document{}, &fsroot.RevisionConflict{}
		}
		if err != nil {
			return Document{}, err
		}
		if observed.Revision != req.ExpectedRevision {
			return Document{}, &fsroot.RevisionConflict{Revision: observed.Revision}
		}
		before = &observed
		beforeData = data
		source, stages = *req.Markdown, req.StagedImages
	}
	if !validSource(source) {
		return Document{}, fsroot.ErrDocument
	}
	if !r.Root.WriteSupported() {
		return Document{}, fsroot.ErrDurability
	}
	attachments, err := s.loadAttachments(id, draftPath, stages)
	if err != nil {
		return Document{}, err
	}
	assets, err := s.planImages(r, draftPath, req.RelativePath, source, attachments)
	if err != nil {
		return Document{}, err
	}
	op := saveOperation{ID: newWorkspaceID(time.Now()), Workspace: id, Project: req.ProjectID, RelativePath: req.RelativePath, SourceRelativePath: req.SourceRelativePath,
		Before: strings.Repeat("0", 64), After: fsroot.Revision([]byte(source)), Assets: assets}
	if before != nil {
		op.Before, op.BeforeIdentity = before.Revision, before.Identity
	}
	if !create && (req.DraftVersion != nil || draft.Draft == nil) {
		op.DraftVersion = &draft.DraftVersion
	}
	if err := s.recordSave(op, intent); err != nil {
		return Document{}, err
	}
	if err := s.data.PublishEditor(spillName(op.ID), []byte(source)); err != nil {
		return Document{}, err
	}
	if before != nil {
		if err := s.data.PublishEditor(beforeSpillName(op.ID), beforeData); err != nil {
			return Document{}, err
		}
	}
	var releaseAssets func()
	defer func() {
		if releaseAssets != nil {
			releaseAssets()
		}
	}()
	commit := func() error {
		if err := s.checkEditPath(id, req.RelativePath, req.ProjectID); err != nil {
			return err
		}
		if err := s.health(ctx).RequireWritable(); err != nil {
			return err
		}
		for i, asset := range op.Assets {
			if err := s.publishAttachment(r, asset, attachments[i]); err != nil {
				return err
			}
		}
		var err error
		releaseAssets, err = s.guardAssets(r, op)
		if err != nil {
			return err
		}
		return s.verifyCopyImages(r, draftPath, req.RelativePath, source, op.Assets)
	}
	if err := r.Root.PublishMarkdownRecoverable(req.RelativePath, before, []byte(source), op.ID, commit); err != nil {
		// A missing or changed target never justifies restoring over the external file.
		var conflict *fsroot.RevisionConflict
		var guard *WriteRejection
		if errors.As(err, &conflict) && conflict.Recovery {
			_ = s.recordSave(op, quarantined)
		} else if errors.As(err, &conflict) || errors.As(err, &guard) || errors.Is(err, ErrCopyImages) || errors.Is(err, ErrAssetCollision) {
			if s.recordSave(op, abandoned) == nil {
				_ = s.cleanSave(op)
			}
		} else {
			_ = s.recordSave(op, quarantined)
		}
		return Document{}, err
	}
	resultDraft, _ := s.loadDraft(id, req.RelativePath)
	indexState := "pending_reindex"
	if err := s.recordSave(op, fsApplied); err == nil {
		if s.finishSave(ctx, r, op, []byte(source)) == nil {
			indexState = "current"
		}
		resultDraft, _ = s.loadDraft(id, req.RelativePath)
	}
	result := s.document(ctx, r, req.RelativePath, source, op.After, resultDraft)
	result.IndexState = indexState
	return result, nil
}

var ErrAssetCollision = errors.New("an existing asset occupies the publication name")

type saveAsset struct {
	Stage    string `json:"stageId"`
	Document string `json:"document"`
	Path     string `json:"path"`
	Hash     string `json:"hash"`
}

func imageDestinations(source string) []string {
	root := goldmark.DefaultParser().Parse(text.NewReader([]byte(source)))
	var images []string
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if image, ok := node.(*ast.Image); entering && ok {
			images = append(images, html.UnescapeString(string(image.Destination)))
		}
		return ast.WalkContinue, nil
	})
	return images
}

func imageReference(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", true
	}
	if u.Scheme != "" || u.Host != "" || strings.HasPrefix(raw, "//") {
		return "", false
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasPrefix(u.Path, "/") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return "", true
	}
	return u.Path, true
}

func resolveImage(note, ref string) string {
	if ref == "" || strings.Contains(ref, `\`) {
		return ""
	}
	joined := path.Join(path.Dir(note), ref)
	if fsroot.ValidateRelative(joined, false) != nil {
		return ""
	}
	return joined
}

func (s *Workspaces) planImages(r workspaceRecord, original, target, source string, items []attachment) ([]saveAsset, error) {
	used := map[string]bool{}
	for _, raw := range imageDestinations(source) {
		if ref, local := imageReference(raw); local {
			used[ref] = true
		}
	}
	var assets []saveAsset
	for _, item := range items {
		if !used[item.Reference] {
			return nil, fsroot.ErrImage
		}
		assets = append(assets, saveAsset{item.ID, original, path.Join(path.Dir(target), item.Reference), fsroot.Revision(item.data)})
	}
	if err := s.verifyCopyImages(r, original, target, source, assets); err != nil {
		return nil, err
	}
	return assets, nil
}

func (s *Workspaces) verifyCopyImages(r workspaceRecord, original, target, source string, assets []saveAsset) error {
	planned := map[string]bool{}
	for _, asset := range assets {
		planned[asset.Path] = true
	}
	for _, raw := range imageDestinations(source) {
		ref, local := imageReference(raw)
		if !local {
			continue
		}
		to := resolveImage(target, ref)
		if planned[to] {
			continue
		}
		if path.Dir(original) == path.Dir(target) && !strings.HasPrefix(ref, "assets/image-") {
			continue
		}
		from := resolveImage(original, ref)
		a, e1 := r.Root.ImageIdentity(from)
		b, e2 := r.Root.ImageIdentity(to)
		if e1 != nil || e2 != nil || a != b {
			return ErrCopyImages
		}
	}
	return nil
}

func receiptName(id, file string) string {
	return "editor-asset-" + id + "-" + fsroot.Revision([]byte(file)) + ".json"
}

func (s *Workspaces) publishAttachment(r workspaceRecord, asset saveAsset, img attachment) error {
	name := receiptName(r.ID, asset.Path)
	if current, _, err := r.Root.ReadImage(asset.Path); err == nil {
		id, idErr := r.Root.ImageIdentity(asset.Path)
		receipt, err := s.data.ReadEditor(name, 32<<10)
		var previous struct {
			Asset    saveAsset
			Identity fsroot.Identity
		}
		if idErr == nil && err == nil && json.Unmarshal(receipt, &previous) == nil && previous.Asset == asset && previous.Identity == id && bytes.Equal(current, img.data) {
			return nil
		}
		return ErrAssetCollision
	} else if errors.Is(err, fsroot.ErrImage) {
		return ErrAssetCollision
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	id, err := r.Root.PublishImage(asset.Path, img.data)
	if err != nil {
		return err
	}
	receipt, err := json.Marshal(struct {
		Asset    saveAsset
		Identity fsroot.Identity
	}{asset, id})
	if err != nil {
		return err
	}
	return s.data.PublishEditor(name, receipt)
}

func (s *Workspaces) guardAssets(r workspaceRecord, op saveOperation) (func(), error) {
	var guards []func()
	release := func() {
		for _, closeGuard := range guards {
			closeGuard()
		}
	}
	for _, asset := range op.Assets {
		guard, err := r.Root.GuardImage(asset.Path, asset.Hash)
		if err != nil {
			release()
			return nil, err
		}
		guards = append(guards, guard)
	}
	return release, nil
}
