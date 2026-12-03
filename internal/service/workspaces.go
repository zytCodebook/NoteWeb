package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"devknowledge/internal/appdata"
	"devknowledge/internal/fsroot"
)

var (
	ErrUnknownWorkspace = errors.New("workspace is not registered")
	ErrWorkspaceOverlap = errors.New("workspace overlaps an existing registration")
	ErrInvalidWorkspace = errors.New("invalid workspace registration")
	ErrCatalog          = errors.New("workspace catalog is invalid or unsupported")
)

type Workspace struct {
	ID            string   `json:"workspaceId"`
	DisplayName   string   `json:"displayName"`
	AccessMode    string   `json:"accessMode"`
	State         string   `json:"state"`
	Capabilities  []string `json:"capabilities"`
	PathKeyReason string   `json:"pathKeyReason,omitempty"`
}

type RegistrationRequest struct {
	RootPath    string `json:"rootPath"`
	DisplayName string `json:"displayName"`
	AccessMode  string `json:"accessMode"`
}

type workspaceRecord struct {
	Workspace
	Root               fsroot.Registration `json:"root"`
	CreatedAt          time.Time           `json:"createdAt"`
	PathKeyProfile     string              `json:"pathKeyProfile,omitempty"`
	PathKeyFoldVersion string              `json:"pathKeyFoldVersion,omitempty"`
	PathKeyGeneration  uint64              `json:"pathKeyGeneration,omitempty"`
}

type catalog struct {
	Version     int               `json:"formatVersion"`
	Workspaces  []workspaceRecord `json:"workspaces"`
	Projects    []projectRecord   `json:"projects,omitempty"`
	GlobalRules *RuleSource       `json:"globalRules,omitempty"`
}

type Workspaces struct {
	missingGitForTest bool
	data              *appdata.Store
	health            func(context.Context) Health
	mu                sync.RWMutex
	index             PathIndex
	probe             PathProbe
	notes             NoteIndex
	derived           DerivedIndex
	freshness         map[string]string
	searchProject     SearchProjectResolver
	profileProbe      WorkspaceProfileProbe
	freshMu           sync.RWMutex
	mutationStep      func(string) error
}

func NewWorkspaces(data *appdata.Store, health func(context.Context) Health) *Workspaces {
	s := &Workspaces{data: data, health: health}
	return WithSearchProjects(s, s.ResolveProjectSearch)
}

func (s *Workspaces) load() (catalog, error) {
	data, err := s.data.ReadCatalog()
	if err != nil {
		return catalog{}, ErrCatalog
	}
	if data == nil {
		return catalog{Version: 1}, nil
	}
	var state catalog
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&state) != nil || state.Version != 1 || decoder.Decode(new(any)) != io.EOF {
		return catalog{}, ErrCatalog
	}
	ids := make(map[string]bool, len(state.Workspaces))
	for _, record := range state.Workspaces {
		if !validID(record.ID) || ids[record.ID] || !filepath.IsAbs(record.Root.Path) ||
			record.Root.Identity.Volume == "" || record.Root.Identity.File == "" || record.State != "active" ||
			!validName(record.DisplayName) || record.CreatedAt.IsZero() || !validMode(record.AccessMode) ||
			len(record.Capabilities) != 1 || record.Capabilities[0] != "read" {
			return catalog{}, ErrCatalog
		}
		ids[record.ID] = true
	}
	if !validProjectCatalog(state) {
		return catalog{}, ErrCatalog
	}
	return state, nil
}

func (s *Workspaces) List(ctx context.Context) ([]Workspace, error) {
	state, err := s.load()
	if err != nil {
		return nil, err
	}
	output := make([]Workspace, 0, len(state.Workspaces))
	for _, record := range state.Workspaces {
		output = append(output, s.workspaceSummary(ctx, record))
	}
	return output, nil
}

func (s *Workspaces) find(id string) (workspaceRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.findLocked(id)
}

func (s *Workspaces) findLocked(id string) (workspaceRecord, error) {
	state, err := s.load()
	if err != nil {
		return workspaceRecord{}, err
	}
	for _, record := range state.Workspaces {
		if record.ID == id {
			return record, nil
		}
	}
	return workspaceRecord{}, ErrUnknownWorkspace
}

func (s *Workspaces) Tree(id, directory string) ([]fsroot.Entry, error) {
	return s.ScopedTree(id, directory, "")
}

func (s *Workspaces) ScopedTree(id, directory, project string) ([]fsroot.Entry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	directory, err := s.checkProject(id, project, directory, true)
	if err != nil {
		return nil, err
	}
	record, err := s.findLocked(id)
	if err != nil {
		return nil, err
	}
	return record.Root.Tree(directory)
}

func (s *Workspaces) Markdown(id, path string) ([]byte, error) {
	record, err := s.find(id)
	if err != nil {
		return nil, err
	}
	return record.Root.ReadMarkdown(path)
}

func (s *Workspaces) Image(id, note, image string) ([]byte, string, error) {
	return s.ScopedImage(id, note, image, "")
}

func (s *Workspaces) ScopedImage(id, note, image, project string) ([]byte, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkEditPath(id, note, project); err != nil {
		return nil, "", err
	}
	if _, err := s.checkProject(id, project, image, false); err != nil {
		return nil, "", err
	}
	record, err := s.findLocked(id)
	if err != nil {
		return nil, "", err
	}
	if _, err := record.Root.MarkdownIdentity(note); err != nil {
		return nil, "", err
	}
	return record.Root.ReadImage(image)
}

func (s *Workspaces) Register(ctx context.Context, request RegistrationRequest) (Workspace, error) {
	if !validMode(request.AccessMode) || len(request.RootPath) > 32767 || strings.ContainsFunc(request.RootPath, unicode.IsControl) {
		return Workspace{}, ErrInvalidWorkspace
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.health(ctx).RequireWritable(); err != nil {
		return Workspace{}, err
	}
	state, err := s.load()
	if err != nil {
		return Workspace{}, err
	}
	root, err := fsroot.Resolve(request.RootPath)
	if err != nil {
		return Workspace{}, err
	}
	if root.Network() {
		request.AccessMode = "read_only"
	}
	parent := filepath.Dir(root.Path)
	if parent == root.Path {
		if !root.Network() {
			return Workspace{}, ErrInvalidWorkspace
		}
	} else {
		parentRoot, err := fsroot.Resolve(parent)
		if err != nil || parentRoot.Identity.Volume != root.Identity.Volume {
			return Workspace{}, ErrInvalidWorkspace
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Workspace{}, ErrInvalidWorkspace
	}
	homeRoot, err := fsroot.Resolve(home)
	if err != nil || homeRoot.Identity == root.Identity {
		return Workspace{}, ErrInvalidWorkspace
	}
	privateRoot, err := fsroot.Resolve(s.data.Path())
	if err != nil {
		return Workspace{}, ErrInvalidWorkspace
	}
	if err := checkOverlap(root, privateRoot, ErrInvalidWorkspace); err != nil {
		return Workspace{}, err
	}
	for _, existing := range state.Workspaces {
		if err := checkOverlap(root, existing.Root, ErrWorkspaceOverlap); err != nil {
			return Workspace{}, err
		}
	}
	name := strings.TrimSpace(request.DisplayName)
	if name == "" {
		name = filepath.Base(root.Path)
	}
	if !validName(name) {
		return Workspace{}, ErrInvalidWorkspace
	}
	now := time.Now().UTC()
	record := workspaceRecord{
		Workspace: Workspace{ID: newWorkspaceID(now), DisplayName: name, AccessMode: request.AccessMode,
			State: "active", Capabilities: []string{"read"}},
		Root: root, CreatedAt: now,
	}
	state.Workspaces = append(state.Workspaces, record)
	data, err := json.Marshal(state)
	if err != nil {
		return Workspace{}, err
	}
	if !root.Available() {
		return Workspace{}, fsroot.ErrUnavailable
	}
	if err := s.data.PublishCatalog(data); err != nil {
		return Workspace{}, err
	}
	return s.workspaceSummary(ctx, record), nil
}

func checkOverlap(candidate, existing fsroot.Registration, rejection error) error {
	inside, err := fsroot.Contains(existing.Identity, candidate.Path)
	if err != nil {
		return fsroot.ErrUnavailable
	}
	if inside {
		return rejection
	}
	contains, err := fsroot.Contains(candidate.Identity, existing.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fsroot.ErrUnavailable
	}
	if contains {
		return rejection
	}
	return nil
}

func validName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 120 && !strings.ContainsFunc(name, unicode.IsControl)
}

func validMode(mode string) bool { return mode == "read_only" || mode == "read_write" }

const ulidDigits = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func validID(id string) bool {
	return len(id) == 26 && id[0] <= '7' && !strings.ContainsFunc(id, func(r rune) bool { return !strings.ContainsRune(ulidDigits, r) })
}

func newWorkspaceID(at time.Time) string {
	var value [16]byte
	binary.BigEndian.PutUint64(value[:8], uint64(at.UnixMilli())<<16)
	rand.Read(value[6:])
	var result [26]byte
	var accumulator uint32
	bits, position := 2, 0 // The ULID has 128 bits encoded as 26 base-32 digits.
	for _, byteValue := range value {
		accumulator = accumulator<<8 | uint32(byteValue)
		bits += 8
		for bits >= 5 {
			bits -= 5
			result[position] = ulidDigits[(accumulator>>bits)&31]
			position++
		}
	}
	return string(result[:])
}
