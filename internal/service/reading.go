package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"devknowledge/internal/fsroot"
)

const maxRecents = 30

var (
	ErrReadingState = errors.New("recent reading state is unavailable")
	ErrPathKey      = errors.New("canonical path keys are unavailable")
)

type ReadingPosition struct {
	HeadingID     string `json:"headingId"`
	ScrollOffset  int    `json:"scrollOffset"`
	HeadingOffset int    `json:"headingOffset"`
}

// ReadingReference identifies an exact-name reader location. A canonical key is optional
// in the request contract and cannot be used until its volume profile is verified.
type ReadingReference struct {
	WorkspaceID  string  `json:"workspaceId"`
	RelativePath string  `json:"relativePath"`
	PathKey      *string `json:"pathKey"`
	ProjectID    string  `json:"projectId,omitempty"`
}

type ReadingUpdate struct {
	ReadingReference
	Position *ReadingPosition `json:"position"`
}

type RecentDocument struct {
	ReadingReference
	WorkspaceName string          `json:"workspaceName"`
	ProjectName   string          `json:"projectName,omitempty"`
	Available     bool            `json:"available"`
	Position      ReadingPosition `json:"position"`
	OpenedAt      time.Time       `json:"openedAt"`
}

type readingRecord struct {
	WorkspaceID  string          `json:"workspaceId"`
	RelativePath string          `json:"relativePath"`
	File         fsroot.Identity `json:"fileIdentity"`
	Position     ReadingPosition `json:"position"`
	OpenedAt     time.Time       `json:"openedAt"`
	ProjectID    string          `json:"projectId,omitempty"`
}

type savedReading struct {
	Version int             `json:"formatVersion"`
	Recents []readingRecord `json:"recents"`
}

func (s *Workspaces) loadReading() (savedReading, error) {
	data, err := s.data.ReadReadingState()
	if err != nil {
		return savedReading{}, ErrReadingState
	}
	if data == nil {
		return savedReading{Version: 1}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state savedReading
	if decoder.Decode(&state) != nil || decoder.Decode(new(any)) != io.EOF || state.Version != 1 || len(state.Recents) > maxRecents {
		return savedReading{}, ErrReadingState
	}
	for _, record := range state.Recents {
		if !validID(record.WorkspaceID) || (record.ProjectID != "" && !validID(record.ProjectID)) || fsroot.ValidateRelative(record.RelativePath, false) != nil ||
			!fsroot.IsMarkdown(record.RelativePath) || record.File.Volume == "" || record.File.File == "" ||
			record.OpenedAt.IsZero() || !validPosition(record.Position) {
			return savedReading{}, ErrReadingState
		}
	}
	return state, nil
}

func (s *Workspaces) Recents() ([]RecentDocument, error) {
	s.mu.RLock()
	state, err := s.loadReading()
	if err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	registered, err := s.load()
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	lookup := make(map[string]workspaceRecord, len(registered.Workspaces))
	for _, record := range registered.Workspaces {
		lookup[record.ID] = record
	}
	result := make([]RecentDocument, 0, len(state.Recents))
	for _, record := range state.Recents {
		workspace, exists := lookup[record.WorkspaceID]
		available := false
		if exists {
			id, err := workspace.Root.MarkdownIdentity(record.RelativePath)
			available = err == nil && id == record.File
		}
		projectID, projectName := "", ""
		if p, err := registered.project(record.ProjectID); err == nil && p.Binding != nil && p.Binding.WorkspaceID == record.WorkspaceID && inProject(p.Binding.directory(), record.RelativePath, false) {
			if _, err := registered.boundWorkspace(p); err == nil {
				projectID, projectName = p.ID, p.Name
			}
		}
		result = append(result, RecentDocument{
			ReadingReference: ReadingReference{WorkspaceID: record.WorkspaceID, RelativePath: record.RelativePath, ProjectID: projectID},
			ProjectName:      projectName,
			WorkspaceName:    workspace.DisplayName, Available: available, Position: record.Position, OpenedAt: record.OpenedAt,
		})
	}
	return result, nil
}

func (s *Workspaces) UpdateReading(ctx context.Context, request ReadingUpdate, opened bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.health(ctx).RequireWritable(); err != nil {
		return err
	}
	if err := s.checkEditPath(request.WorkspaceID, request.RelativePath, request.ProjectID); err != nil {
		return err
	}
	if request.PathKey != nil {
		workspace, err := s.findLocked(request.WorkspaceID)
		if err != nil {
			return err
		}
		codec, metadata, reason := s.indexStatus(ctx, workspace)
		if reason != "" {
			return ErrPathKey
		}
		row, err := indexedPath(workspace.Root, codec, request.RelativePath)
		if err != nil || fmt.Sprintf("%x", row.Hash) != *request.PathKey {
			return ErrPathKey
		}
		existing, err := s.index.LookupPath(ctx, workspace.ID, metadata, row.Hash)
		if err != nil {
			return ErrPathKey
		}
		if err := codec.CheckConflict(existing, row.Bytes); err != nil {
			return err
		}
	}
	return s.updateReadingLocked(request, opened)
}

func (s *Workspaces) updateReadingLocked(request ReadingUpdate, opened bool) error {
	if opened == (request.Position != nil) || (request.Position != nil && !validPosition(*request.Position)) {
		return fsroot.ErrPath
	}
	workspace, err := s.findLocked(request.WorkspaceID)
	if err != nil {
		return err
	}
	id, err := workspace.Root.MarkdownIdentity(request.RelativePath)
	if err != nil {
		return err
	}
	state, err := s.loadReading()
	if err != nil {
		return err
	}
	index := -1
	record := readingRecord{WorkspaceID: request.WorkspaceID, RelativePath: request.RelativePath, File: id}
	for i, previous := range state.Recents {
		if previous.WorkspaceID == request.WorkspaceID && previous.RelativePath == request.RelativePath {
			index = i
			if id == previous.File {
				record = previous
			}
			break
		}
	}
	if opened {
		record.ProjectID = request.ProjectID
		record.OpenedAt = time.Now().UTC()
		if index >= 0 {
			state.Recents = append(state.Recents[:index], state.Recents[index+1:]...)
		}
		state.Recents = append([]readingRecord{record}, state.Recents...)
		if len(state.Recents) > maxRecents {
			state.Recents = state.Recents[:maxRecents]
		}
	} else {
		if index < 0 || record.OpenedAt.IsZero() {
			return fsroot.ErrChanged
		}
		record.Position = *request.Position
		state.Recents[index] = record
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.data.PublishReadingState(data)
}

func validPosition(position ReadingPosition) bool {
	return len(position.HeadingID) <= 1024 && !strings.ContainsFunc(position.HeadingID, unicode.IsControl) &&
		position.ScrollOffset >= 0 && position.ScrollOffset <= 1<<30 &&
		position.HeadingOffset >= -(1<<30) && position.HeadingOffset <= 1<<30
}

// rekeyReading preserves the position of the exact file object after a rename.
// An unreadable reading record is left intact.
func (s *Workspaces) rekeyReading(op saveOperation) {
	state, err := s.loadReading()
	if err != nil {
		return
	}
	found := false
	for i := range state.Recents {
		item := &state.Recents[i]
		if item.WorkspaceID == op.Workspace && item.RelativePath == op.RelativePath && item.File == op.BeforeIdentity {
			item.RelativePath = op.NewRelativePath
			found = true
		}
	}
	if !found {
		return
	}
	filtered := state.Recents[:0]
	for _, item := range state.Recents {
		if item.WorkspaceID == op.Workspace && item.RelativePath == op.NewRelativePath && item.File != op.BeforeIdentity {
			continue
		}
		filtered = append(filtered, item)
	}
	state.Recents = filtered
	data, err := json.Marshal(state)
	if err == nil {
		_ = s.data.PublishReadingState(data)
	}
}
