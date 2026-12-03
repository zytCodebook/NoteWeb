package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"devknowledge/internal/fsroot"
)

var (
	ErrReadOnly     = errors.New("workspace is read-only")
	ErrDraftVersion = errors.New("draft version changed")
	ErrDraftState   = errors.New("draft state is unavailable")
	ErrCopyImages   = errors.New("copy would change local image identity")
	ErrEditScope    = errors.New("project scope is unavailable")
)

type WorkspacePatch struct {
	DisplayName *string `json:"displayName"`
	AccessMode  *string `json:"accessMode"`
}

func (s *Workspaces) Patch(ctx context.Context, id string, patch WorkspacePatch) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.health(ctx).RequireWritable(); err != nil {
		return Workspace{}, err
	}
	state, err := s.load()
	if err != nil {
		return Workspace{}, err
	}
	if patch.DisplayName == nil && patch.AccessMode == nil {
		return Workspace{}, ErrInvalidWorkspace
	}
	for i := range state.Workspaces {
		r := &state.Workspaces[i]
		if r.ID != id {
			continue
		}
		if patch.DisplayName != nil {
			name := strings.TrimSpace(*patch.DisplayName)
			if !validName(name) {
				return Workspace{}, ErrInvalidWorkspace
			}
			r.DisplayName = name
		}
		if patch.AccessMode != nil {
			if !validMode(*patch.AccessMode) {
				return Workspace{}, ErrInvalidWorkspace
			}
			r.AccessMode = *patch.AccessMode
		}
		if r.Root.Network() {
			r.AccessMode = "read_only"
		}
		body, err := json.Marshal(state)
		if err != nil {
			return Workspace{}, err
		}
		if err := s.data.PublishCatalog(body); err != nil {
			return Workspace{}, err
		}
		return s.workspaceSummary(ctx, *r), nil
	}
	return Workspace{}, ErrUnknownWorkspace
}

func (s *Workspaces) workspaceSummary(ctx context.Context, r workspaceRecord) Workspace {
	item := r.Workspace
	if r.Root.Network() {
		item.AccessMode = "read_only"
	}
	if !r.Root.Available() {
		item.State = "unavailable"
	} else {
		_, _, item.PathKeyReason = s.indexStatus(ctx, r)
	}
	item.Capabilities = s.capabilities(ctx, r)
	return item
}

func (s *Workspaces) capabilities(ctx context.Context, r workspaceRecord) []string {
	if r.AccessMode != "read_write" || r.Root.Network() || s.health(ctx).RequireWritable() != nil {
		return []string{"read"}
	}
	if !r.Root.WriteSupported() {
		return []string{"read", "draft", "stage_image"}
	}
	return []string{"read", "draft", "stage_image", "save", "create", "save_as_copy", "rename", "delete", "restore"}
}

func (s *Workspaces) editable(ctx context.Context, id string) (workspaceRecord, error) {
	if err := s.health(ctx).RequireWritable(); err != nil {
		return workspaceRecord{}, err
	}
	r, err := s.findLocked(id)
	if err != nil {
		return workspaceRecord{}, err
	}
	if r.AccessMode != "read_write" || r.Root.Network() {
		return workspaceRecord{}, ErrReadOnly
	}
	if !r.Root.Available() {
		return workspaceRecord{}, fsroot.ErrUnavailable
	}
	return r, nil
}

func (s *Workspaces) CheckEdit(ctx context.Context, id string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, err := s.editable(ctx, id)
	return err
}

func (s *Workspaces) CheckPreview(id, name, project string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkEditPath(id, name, project); err != nil {
		return err
	}
	_, err := s.findLocked(id)
	return err
}

type Draft struct {
	Source       string   `json:"source"`
	BaseRevision string   `json:"baseRevision"`
	StagedImages []string `json:"stagedImages"`
}

type DraftState struct {
	FormatVersion int    `json:"formatVersion"`
	DraftVersion  uint64 `json:"draftVersion"`
	Draft         *Draft `json:"draft"`
}

type DraftUpdate struct {
	RelativePath         string  `json:"relativePath"`
	ProjectID            string  `json:"projectId,omitempty"`
	ExpectedDraftVersion *uint64 `json:"expectedDraftVersion"`
	Draft
}

func editPath(name string) error {
	if fsroot.ValidateRelative(name, false) != nil || !fsroot.IsMarkdown(name) {
		return fsroot.ErrPath
	}
	return nil
}

func draftName(id, name string) string {
	return "editor-draft-" + id + "-" + fsroot.Revision([]byte(name)) + ".json"
}

func (s *Workspaces) loadDraft(id, name string) (DraftState, error) {
	body, err := s.data.ReadEditor(draftName(id, name), 16<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return DraftState{FormatVersion: 1}, nil
	}
	var state DraftState
	if err != nil || json.Unmarshal(body, &state) != nil || state.FormatVersion != 1 || state.DraftVersion == 0 {
		return DraftState{}, ErrDraftState
	}
	return state, nil
}

func (s *Workspaces) advanceDraft(id, name string, state DraftState, next *Draft) (DraftState, error) {
	if state.DraftVersion >= math.MaxUint64 {
		return DraftState{}, ErrDraftVersion
	}
	state.DraftVersion++
	state.Draft = next
	body, err := json.Marshal(state)
	if err != nil {
		return DraftState{}, err
	}
	return state, s.data.PublishEditor(draftName(id, name), body)
}

func (s *Workspaces) Draft(id, name, project string) (DraftState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkEditPath(id, name, project); err != nil {
		return DraftState{}, err
	}
	if _, err := s.findLocked(id); err != nil {
		return DraftState{}, err
	}
	return s.loadDraft(id, name)
}

func (s *Workspaces) UpdateDraft(ctx context.Context, id string, req DraftUpdate, discard bool) (DraftState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.editable(ctx, id); err != nil {
		return DraftState{}, err
	}
	if err := s.checkEditPath(id, req.RelativePath, req.ProjectID); err != nil {
		return DraftState{}, err
	}
	state, err := s.loadDraft(id, req.RelativePath)
	if err != nil {
		return DraftState{}, err
	}
	if req.ExpectedDraftVersion == nil || state.DraftVersion != *req.ExpectedDraftVersion {
		return DraftState{}, ErrDraftVersion
	}
	if discard {
		return s.advanceDraft(id, req.RelativePath, state, nil)
	}
	if !validSource(req.Source) || !validDigest(req.BaseRevision) {
		return DraftState{}, fsroot.ErrDocument
	}
	if _, err := s.loadAttachments(id, req.RelativePath, req.StagedImages); err != nil {
		return DraftState{}, err
	}
	return s.advanceDraft(id, req.RelativePath, state, &req.Draft)
}

func validSource(source string) bool {
	return len(source) <= fsroot.MaxMarkdownBytes && utf8.ValidString(source)
}

func validDigest(value string) bool {
	return len(value) == 64 && !strings.ContainsFunc(value, func(r rune) bool { return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') })
}

type Stage struct {
	ID        string `json:"stageId"`
	Reference string `json:"relativePath"`
}

type attachment struct {
	Stage
	Document string `json:"document"`
	Format   string `json:"format"`
	data     []byte
}

func stageName(workspace, stage string) string {
	return "editor-stage-" + workspace + "-" + stage + ".bin"
}

func stagedReference(id, format string) string {
	if format == "jpeg" {
		format = "jpg"
	}
	return "assets/image-" + strings.ToLower(id) + "." + format
}

func (s *Workspaces) StageImage(ctx context.Context, id, name, project, format string, data []byte) (Stage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.editable(ctx, id); err != nil {
		return Stage{}, err
	}
	if err := s.checkEditPath(id, name, project); err != nil {
		return Stage{}, err
	}
	if err := fsroot.ValidateRaster(data, format); err != nil {
		return Stage{}, err
	}
	stage := newWorkspaceID(time.Now())
	item := attachment{Stage: Stage{stage, stagedReference(stage, format)}, Document: name, Format: format}
	body, err := json.Marshal(item)
	if err != nil {
		return Stage{}, err
	}
	body = append(append(body, '\n'), data...)
	return item.Stage, s.data.PublishEditor(stageName(id, stage), body)
}

func (s *Workspaces) loadAttachment(workspace, name, stage string) (attachment, error) {
	if !validID(stage) {
		return attachment{}, fsroot.ErrPath
	}
	data, err := s.data.ReadEditor(stageName(workspace, stage), fsroot.MaxImageBytes+8<<10)
	if err != nil {
		return attachment{}, err
	}
	meta, body, ok := bytes.Cut(data, []byte{'\n'})
	var item attachment
	if !ok || json.Unmarshal(meta, &item) != nil || item.ID != stage || item.Document != name ||
		item.Reference != stagedReference(stage, item.Format) || fsroot.ValidateRaster(body, item.Format) != nil {
		return attachment{}, fsroot.ErrImage
	}
	item.data = body
	return item, nil
}

func (s *Workspaces) loadAttachments(id, name string, stages []string) ([]attachment, error) {
	if len(stages) > 16 {
		return nil, fsroot.ErrImage
	}
	seen := make(map[string]bool)
	items := make([]attachment, 0, len(stages))
	total := 0
	for _, stage := range stages {
		if seen[stage] {
			return nil, fsroot.ErrImage
		}
		item, err := s.loadAttachment(id, name, stage)
		if err != nil {
			return nil, err
		}
		seen[stage] = true
		total += len(item.data)
		if total > 40<<20 {
			return nil, fsroot.ErrImage
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *Workspaces) StagedImage(id, name, project, stage string) ([]byte, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkEditPath(id, name, project); err != nil {
		return nil, "", err
	}
	r, err := s.findLocked(id)
	if err != nil {
		return nil, "", err
	}
	if !r.Root.Available() {
		return nil, "", fsroot.ErrUnavailable
	}
	item, err := s.loadAttachment(id, name, stage)
	if err != nil {
		return nil, "", err
	}
	return item.data, "image/" + item.Format, nil
}
