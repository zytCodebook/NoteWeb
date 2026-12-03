package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"devknowledge/internal/fsroot"
)

var (
	ErrUnknownProject  = errors.New("project is not registered")
	ErrInvalidProject  = errors.New("invalid project metadata")
	ErrProjectRevision = errors.New("project or rules revision changed")
)

var shortcutKeys = map[string]bool{"readme": true, "prd": true, "architecture": true, "adrs": true, "agents": true,
	"roadmap": true, "tasks": true, "tests": true, "acceptance": true}

type ProjectBinding struct {
	WorkspaceID string  `json:"workspaceId"`
	Directory   *string `json:"directory"`
}

func (b ProjectBinding) directory() string {
	if b.Directory == nil {
		return ""
	}
	return *b.Directory
}

type Shortcut struct {
	RelativePath string `json:"relativePath"`
	Valid        bool   `json:"valid"`
}

type Project struct {
	ID          string              `json:"projectId"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Phase       string              `json:"phase"`
	Binding     *ProjectBinding     `json:"binding"`
	Shortcuts   map[string]Shortcut `json:"shortcuts"`
	Revision    uint64              `json:"revision"`
}

type projectRecord struct {
	Project
	Identity *fsroot.Identity `json:"bindingIdentity,omitempty"`
	Rules    RuleSource       `json:"projectRules"`
}

type ProjectPatch struct {
	Name             *string `json:"name"`
	Description      *string `json:"description"`
	Phase            *string `json:"phase"`
	ExpectedRevision *uint64 `json:"expectedRevision,omitempty"`
}

type BindingUpdate struct {
	ProjectBinding
	ExpectedRevision *uint64 `json:"expectedRevision"`
}

type ShortcutsUpdate struct {
	Shortcuts        map[string]*string `json:"shortcuts"`
	ExpectedRevision *uint64            `json:"expectedRevision"`
}

func validProjectFields(p Project) bool {
	return validName(p.Name) && len(p.Description) <= 8192 && utf8.ValidString(p.Description) && !strings.ContainsRune(p.Description, 0) &&
		len(p.Phase) <= 128 && utf8.ValidString(p.Phase) && !strings.ContainsFunc(p.Phase, unicode.IsControl)
}

func validProjectCatalog(state catalog) bool {
	if state.GlobalRules != nil && !validRuleSource(*state.GlobalRules) {
		return false
	}
	ids := map[string]bool{}
	for _, p := range state.Projects {
		if ids[p.ID] || !validID(p.ID) || p.Revision == 0 || !validProjectFields(p.Project) || !validRuleSource(p.Rules) {
			return false
		}
		ids[p.ID] = true
		if p.Binding == nil {
			if p.Identity != nil {
				return false
			}
		} else if p.Identity == nil || p.Identity.Volume == "" || p.Identity.File == "" || !validID(p.Binding.WorkspaceID) || !validBindingDirectory(p.Binding.Directory) {
			return false
		}
		for key, shortcut := range p.Shortcuts {
			if !shortcutKeys[key] || editPath(shortcut.RelativePath) != nil || (shortcut.Valid && p.Binding == nil) {
				return false
			}
		}
	}
	return true
}

func validBindingDirectory(directory *string) bool {
	return directory == nil || fsroot.ValidateRelative(*directory, false) == nil
}

func (c *catalog) project(id string) (*projectRecord, error) {
	for i := range c.Projects {
		if c.Projects[i].ID == id {
			return &c.Projects[i], nil
		}
	}
	return nil, ErrUnknownProject
}

func (c *catalog) workspace(id string) (workspaceRecord, error) {
	for _, r := range c.Workspaces {
		if r.ID == id {
			return r, nil
		}
	}
	return workspaceRecord{}, ErrUnknownWorkspace
}

func (s *Workspaces) publishCatalog(state catalog) error {
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.data.PublishCatalog(body)
}

func checkRevision(expected *uint64, current uint64) error {
	if expected == nil || *expected != current || current >= math.MaxUint64 {
		return ErrProjectRevision
	}
	return nil
}

func patchProject(p *Project, patch ProjectPatch) error {
	if patch.Name != nil {
		p.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Description != nil {
		p.Description = *patch.Description
	}
	if patch.Phase != nil {
		p.Phase = strings.TrimSpace(*patch.Phase)
	}
	if !validProjectFields(*p) {
		return ErrInvalidProject
	}
	return nil
}

func (s *Workspaces) ListProjects() ([]Project, error) {
	state, err := s.load()
	if err != nil {
		return nil, err
	}
	projects := make([]Project, 0, len(state.Projects))
	for i := range state.Projects {
		projects = append(projects, projectSummary(&state, &state.Projects[i]))
	}
	return projects, nil
}

func (s *Workspaces) Project(id string) (Project, error) {
	state, err := s.load()
	if err != nil {
		return Project{}, err
	}
	p, err := state.project(id)
	if err != nil {
		return Project{}, err
	}
	return projectSummary(&state, p), nil
}

func projectSummary(state *catalog, p *projectRecord) Project {
	result := p.Project
	result.Shortcuts = make(map[string]Shortcut, len(p.Shortcuts))
	workspace, err := state.boundWorkspace(p)
	for key, shortcut := range p.Shortcuts {
		if shortcut.Valid && err == nil {
			_, identityErr := workspace.Root.MarkdownIdentity(shortcut.RelativePath)
			shortcut.Valid = identityErr == nil && inProject(p.Binding.directory(), shortcut.RelativePath, false)
		} else {
			shortcut.Valid = false
		}
		result.Shortcuts[key] = shortcut
	}
	return result
}

func (s *Workspaces) CreateProject(ctx context.Context, patch ProjectPatch) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.health(ctx).RequireWritable(); err != nil {
		return Project{}, err
	}
	state, err := s.load()
	if err != nil {
		return Project{}, err
	}
	project := Project{ID: newWorkspaceID(time.Now()), Revision: 1, Shortcuts: map[string]Shortcut{}}
	if patch.ExpectedRevision != nil {
		return Project{}, ErrInvalidProject
	}
	if err := patchProject(&project, patch); err != nil {
		return Project{}, err
	}
	state.Projects = append(state.Projects, projectRecord{Project: project})
	return project, s.publishCatalog(state)
}

func (s *Workspaces) updateProject(ctx context.Context, id string, expected *uint64, change func(*catalog, *projectRecord) error) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.health(ctx).RequireWritable(); err != nil {
		return Project{}, err
	}
	state, err := s.load()
	if err != nil {
		return Project{}, err
	}
	p, err := state.project(id)
	if err != nil {
		return Project{}, err
	}
	if err := checkRevision(expected, p.Revision); err != nil {
		return Project{}, err
	}
	if err := change(&state, p); err != nil {
		return Project{}, err
	}
	p.Revision++
	if err := s.publishCatalog(state); err != nil {
		return Project{}, err
	}
	return projectSummary(&state, p), nil
}

func (s *Workspaces) PatchProject(ctx context.Context, id string, patch ProjectPatch) (Project, error) {
	return s.updateProject(ctx, id, patch.ExpectedRevision, func(_ *catalog, p *projectRecord) error { return patchProject(&p.Project, patch) })
}

func (s *Workspaces) BindProject(ctx context.Context, id string, req BindingUpdate) (Project, error) {
	return s.updateProject(ctx, id, req.ExpectedRevision, func(state *catalog, p *projectRecord) error {
		if !validBindingDirectory(req.Directory) {
			return ErrEditScope
		}
		old := p.Binding
		_, oldBindingErr := state.boundWorkspace(p)
		p.Binding, p.Identity = nil, nil
		var workspace workspaceRecord
		if req.WorkspaceID != "" {
			var err error
			workspace, err = state.workspace(req.WorkspaceID)
			if err != nil {
				return err
			}
			identity, err := workspace.Root.DirectoryIdentity(req.directory())
			if err != nil {
				return ErrEditScope
			}
			p.Binding, p.Identity = &req.ProjectBinding, &identity
		} else if req.Directory != nil {
			return ErrEditScope
		}
		for key, shortcut := range p.Shortcuts {
			if oldBindingErr != nil || p.Binding == nil || old.WorkspaceID != req.WorkspaceID || !inProject(req.directory(), shortcut.RelativePath, false) {
				shortcut.Valid = false
			} else if _, err := workspace.Root.MarkdownIdentity(shortcut.RelativePath); err != nil {
				shortcut.Valid = false
			}
			p.Shortcuts[key] = shortcut
		}
		return nil
	})
}

func (s *Workspaces) UpdateShortcuts(ctx context.Context, id string, req ShortcutsUpdate) (Project, error) {
	return s.updateProject(ctx, id, req.ExpectedRevision, func(state *catalog, p *projectRecord) error {
		workspace, err := state.boundWorkspace(p)
		if err != nil {
			return err
		}
		if req.Shortcuts == nil {
			return ErrInvalidProject
		}
		if p.Shortcuts == nil {
			p.Shortcuts = map[string]Shortcut{}
		}
		for key, name := range req.Shortcuts {
			if !shortcutKeys[key] {
				return ErrInvalidProject
			}
			if name == nil {
				delete(p.Shortcuts, key)
				continue
			}
			if editPath(*name) != nil || !inProject(p.Binding.directory(), *name, false) {
				return ErrEditScope
			}
			if _, err := workspace.Root.MarkdownIdentity(*name); err != nil {
				return err
			}
			p.Shortcuts[key] = Shortcut{*name, true}
		}
		return nil
	})
}

func inProject(dir, name string, allowDirectory bool) bool {
	return dir == "" || (allowDirectory && dir == name) || strings.HasPrefix(name, dir+"/")
}

func (state *catalog) boundWorkspace(p *projectRecord) (workspaceRecord, error) {
	if p.Binding == nil || p.Identity == nil {
		return workspaceRecord{}, ErrEditScope
	}
	workspace, err := state.workspace(p.Binding.WorkspaceID)
	if err != nil {
		return workspaceRecord{}, ErrEditScope
	}
	identity, err := workspace.Root.DirectoryIdentity(p.Binding.directory())
	if err != nil || identity != *p.Identity {
		return workspaceRecord{}, ErrEditScope
	}
	return workspace, nil
}

func (s *Workspaces) ResolveProjectSearch(_ context.Context, id string) (ProjectSearchScope, error) {
	state, err := s.load()
	if err != nil {
		return ProjectSearchScope{}, err
	}
	p, err := state.project(id)
	if err != nil {
		return ProjectSearchScope{}, err
	}
	if _, err := state.boundWorkspace(p); err != nil {
		return ProjectSearchScope{}, err
	}
	return ProjectSearchScope{Workspace: p.Binding.WorkspaceID, Directory: p.Binding.directory()}, nil
}

func (s *Workspaces) checkProject(id, project, name string, directory bool) (string, error) {
	if project == "" {
		return name, nil
	}
	state, err := s.load()
	if err != nil {
		return "", err
	}
	p, err := state.project(project)
	if err != nil || p.Binding == nil || p.Binding.WorkspaceID != id {
		return "", ErrEditScope
	}
	if _, err := state.boundWorkspace(p); err != nil {
		return "", err
	}
	if directory && name == "" {
		name = p.Binding.directory()
	}
	if fsroot.ValidateRelative(name, directory) != nil || !inProject(p.Binding.directory(), name, directory) {
		return "", ErrEditScope
	}
	return name, nil
}

func (s *Workspaces) checkEditPath(id, name, project string) error {
	if err := editPath(name); err != nil {
		return err
	}
	_, err := s.checkProject(id, project, name, false)
	return err
}
