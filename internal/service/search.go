package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/notemeta"
	"devknowledge/internal/pathkey"
	"golang.org/x/text/unicode/norm"
)

var ErrSearchQuery = errors.New("invalid search scope, query or cursor")

type SearchQuery struct {
	Q         string   `json:"q"`
	Tags      []string `json:"tags"`
	Scope     string   `json:"scope"`
	Workspace string   `json:"workspaceId"`
	Project   string   `json:"projectId"`
	Cursor    string   `json:"-"`
	TagsOnly  bool     `json:"tagsOnly"`
}

type SearchScope struct {
	ID        string
	Metadata  IndexMetadata
	Directory string
}

type ProjectSearchScope struct{ Workspace, Directory string }
type SearchProjectResolver func(context.Context, string) (ProjectSearchScope, error)

// WithSearchProjects supplies the trusted project-binding authority when present.
func WithSearchProjects(s *Workspaces, resolver SearchProjectResolver) *Workspaces {
	s.searchProject = resolver
	return s
}

type SearchKey struct {
	Workspace string
	Hash      [32]byte
}
type SearchCandidate struct {
	Key                                   SearchKey
	Path, Revision, Filename, Title, Body string
	Tags                                  []string
}

type WorkspaceFreshness struct {
	ID     string `json:"workspaceId"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

type Snippet struct {
	Text  string `json:"text"`
	Match bool   `json:"match"`
}
type SearchHit struct {
	Workspace     string    `json:"workspaceId"`
	WorkspaceName string    `json:"workspaceName"`
	RelativePath  string    `json:"relativePath"`
	PathKey       string    `json:"pathKey"`
	Title         string    `json:"title"`
	Field         string    `json:"matchedField,omitempty"`
	Snippet       []Snippet `json:"snippet"`
	ProjectID     string    `json:"projectId,omitempty"`
}

type SearchResult struct {
	Hits       []SearchHit          `json:"hits"`
	Freshness  []WorkspaceFreshness `json:"freshness"`
	NextCursor string               `json:"nextCursor,omitempty"`
}

type TagsResult struct {
	Tags      []string             `json:"tags"`
	Freshness []WorkspaceFreshness `json:"freshness"`
}

type searchableWorkspace struct {
	record    workspaceRecord
	codec     pathkey.Codec
	directory string
}

func normalizeSearch(query SearchQuery) (SearchQuery, error) {
	if query.Project != "" && !validID(query.Project) {
		return query, ErrEditScope
	}
	if (query.Scope != "all" && query.Scope != "workspace") || (query.Scope == "workspace" && !validID(query.Workspace)) ||
		(query.Scope == "all" && query.Workspace != "") || !utf8.ValidString(query.Q) || utf8.RuneCountInString(query.Q) > 128 ||
		strings.ContainsFunc(query.Q, unicode.IsControl) || len(query.Tags) > 16 || len(query.Cursor) > 512 {
		return query, ErrSearchQuery
	}
	query.Q = norm.NFC.String(strings.ToLower(strings.TrimSpace(query.Q)))
	tags := map[string]bool{}
	queryTags := make([]string, 0, len(query.Tags))
	for _, raw := range query.Tags {
		value, ok := notemeta.Tag(raw)
		if !ok {
			return query, ErrSearchQuery
		}
		if !tags[value] {
			queryTags = append(queryTags, value)
			tags[value] = true
		}
	}
	sort.Strings(queryTags)
	query.Tags = queryTags
	if !query.TagsOnly && query.Q == "" && len(query.Tags) == 0 {
		return query, ErrSearchQuery
	}
	return query, nil
}

func (s *Workspaces) searchScopes(ctx context.Context, q SearchQuery) ([]SearchScope, map[string]searchableWorkspace, []WorkspaceFreshness, error) {
	state, err := s.load()
	if err != nil {
		return nil, nil, nil, err
	}
	var binding ProjectSearchScope
	if q.Project != "" {
		if s.searchProject == nil {
			return nil, nil, nil, ErrEditScope
		}
		binding, err = s.searchProject(ctx, q.Project)
		if err != nil || !validID(binding.Workspace) || fsroot.ValidateRelative(binding.Directory, true) != nil ||
			(q.Scope == "workspace" && q.Workspace != binding.Workspace) {
			return nil, nil, nil, ErrEditScope
		}
	}
	scopes := []SearchScope{}
	accepted := map[string]searchableWorkspace{}
	freshness := []WorkspaceFreshness{}
	health := s.health(ctx)
	for _, r := range state.Workspaces {
		if q.Scope == "workspace" && q.Workspace != r.ID {
			continue
		}
		if binding.Workspace != "" && binding.Workspace != r.ID {
			continue
		}
		status := WorkspaceFreshness{ID: r.ID, State: "pending"}
		if !r.Root.Available() {
			status.Reason = "workspace_unavailable"
		} else if binding.Directory != "" && !r.Root.DirectoryAvailable(binding.Directory) {
			status.Reason = "project_directory_unavailable"
		} else if s.derived == nil || health.RequireWritable() != nil {
			status.Reason = IndexUnavailable
			if len(health.Reasons) > 0 {
				status.Reason = health.Reasons[0]
			}
		} else {
			codec, meta, reason := s.indexStatus(ctx, r)
			status.Reason = reason
			if reason == "" {
				ready, err := s.derived.ProjectionReady(ctx, r.ID, meta)
				if err != nil || !ready {
					status.Reason = IndexUnavailable
				} else {
					scopes = append(scopes, SearchScope{ID: r.ID, Metadata: meta, Directory: binding.Directory})
					accepted[r.ID] = searchableWorkspace{r, codec, binding.Directory}
					if s.freshnessState(r.ID) == "current" {
						status.State = "current"
					} else {
						status.Reason = "reconciliation_pending"
					}
				}
			}
		}
		freshness = append(freshness, status)
	}
	if q.Scope == "workspace" && len(freshness) == 0 {
		return nil, nil, nil, ErrUnknownWorkspace
	}
	if binding.Workspace != "" && len(freshness) == 0 {
		return nil, nil, nil, ErrEditScope
	}
	sort.Slice(scopes, func(i, j int) bool { return scopes[i].ID < scopes[j].ID })
	return scopes, accepted, freshness, nil
}

const searchLimit = 24
const indexBatch = 32

func (s *Workspaces) Search(ctx context.Context, query SearchQuery) (SearchResult, error) {
	q, err := normalizeSearch(query)
	if err != nil {
		return SearchResult{}, err
	}
	scopes, accepted, freshness, err := s.searchScopes(ctx, q)
	if err != nil {
		return SearchResult{}, err
	}
	result := SearchResult{Hits: []SearchHit{}, Freshness: freshness}
	fingerprint := searchFingerprint(q, scopes)
	key, err := decodeSearchCursor(q.Cursor, fingerprint, accepted)
	if err != nil {
		return SearchResult{}, err
	}
	if len(scopes) == 0 {
		return result, nil
	}
	for ctx.Err() == nil {
		rows, err := s.derived.SearchPage(ctx, scopes, q, key, indexBatch)
		if err != nil {
			return SearchResult{}, err
		}
		for _, row := range rows {
			before := key
			key = row.Key
			workspace, ok := accepted[row.Key.Workspace]
			if !ok {
				continue
			}
			if !workspace.readable(row) {
				markSearchPending(result.Freshness, row.Key.Workspace)
				continue
			}
			field, snippet, match := searchEvidence(q.Q, row)
			if !match {
				continue
			}
			if len(result.Hits) == searchLimit {
				result.NextCursor = encodeSearchCursor(before, fingerprint)
				return result, nil
			}
			result.Hits = append(result.Hits, SearchHit{row.Key.Workspace, workspace.record.DisplayName, row.Path, hex.EncodeToString(row.Key.Hash[:]), row.Title, field, snippet, q.Project})
		}
		if len(rows) < indexBatch {
			return result, nil
		}
	}
	return SearchResult{}, ctx.Err()
}

func (w searchableWorkspace) readable(row SearchCandidate) bool {
	if w.directory != "" && !strings.HasPrefix(row.Path, w.directory+"/") {
		return false
	}
	_, hash, err := w.codec.Key(row.Path)
	if err != nil || hash != row.Key.Hash {
		return false
	}
	current, _, _, err := w.record.Root.IndexSnapshot(row.Path)
	return err == nil && current.Revision == row.Revision
}

func (s *Workspaces) Tags(ctx context.Context, query SearchQuery) (TagsResult, error) {
	query.TagsOnly = true
	if query.Scope == "" {
		query.Scope = "all"
		if query.Workspace != "" {
			query.Scope = "workspace"
		}
	}
	q, err := normalizeSearch(query)
	if err != nil {
		return TagsResult{}, err
	}
	scopes, accepted, freshness, err := s.searchScopes(ctx, q)
	if err != nil {
		return TagsResult{}, err
	}
	result := TagsResult{Tags: []string{}, Freshness: freshness}
	if len(scopes) == 0 {
		return result, nil
	}
	var key SearchKey
	seen := map[string]bool{}
	for ctx.Err() == nil {
		rows, err := s.derived.SearchPage(ctx, scopes, q, key, indexBatch)
		if err != nil {
			return TagsResult{}, err
		}
		for _, row := range rows {
			key = row.Key
			workspace, ok := accepted[row.Key.Workspace]
			if !ok {
				continue
			}
			if !workspace.readable(row) {
				markSearchPending(result.Freshness, row.Key.Workspace)
				continue
			}
			for _, tag := range row.Tags {
				if !seen[tag] {
					seen[tag] = true
					result.Tags = append(result.Tags, tag)
				}
			}
		}
		if len(rows) < indexBatch {
			sort.Strings(result.Tags)
			return result, nil
		}
	}
	return TagsResult{}, ctx.Err()
}

func markSearchPending(freshness []WorkspaceFreshness, id string) {
	for i := range freshness {
		if freshness[i].ID == id && freshness[i].State == "current" {
			freshness[i].State, freshness[i].Reason = "pending", "reconciliation_pending"
		}
	}
}

func searchFingerprint(q SearchQuery, scopes []SearchScope) string {
	body, _ := json.Marshal(struct {
		Query  SearchQuery
		Scopes []SearchScope
	}{q, scopes})
	hash := sha256.Sum256(body)
	return hex.EncodeToString(hash[:])
}

func encodeSearchCursor(key SearchKey, fingerprint string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(key.Workspace + hex.EncodeToString(key.Hash[:]) + fingerprint))
}

func decodeSearchCursor(cursor, fingerprint string, scope map[string]searchableWorkspace) (SearchKey, error) {
	if cursor == "" {
		return SearchKey{}, nil
	}
	body, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(body) != 154 || string(body[90:]) != fingerprint {
		return SearchKey{}, ErrSearchQuery
	}
	id := string(body[:26])
	if _, ok := scope[id]; !ok {
		return SearchKey{}, ErrSearchQuery
	}
	key, err := hex.DecodeString(string(body[26:90]))
	if err != nil {
		return SearchKey{}, ErrSearchQuery
	}
	return SearchKey{id, [32]byte(key)}, nil
}

// SearchTerms strips Boolean query syntax before constructing an ngram phrase.
func SearchTerms(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) })
}

func searchEvidence(q string, row SearchCandidate) (string, []Snippet, bool) {
	if q == "" {
		return "", []Snippet{{Text: row.Title}}, true
	}
	type fieldText struct{ field, value string }
	fields := []fieldText{{"filename", row.Filename}, {"title", row.Title}}
	for _, tag := range row.Tags {
		fields = append(fields, fieldText{"tag", tag})
	}
	fields = append(fields, fieldText{"body", row.Body})
	for _, field := range fields {
		if segments, ok := literalSnippet(field.value, q); ok {
			return field.field, segments, true
		}
	}
	// MySQL's ngram parser may match a phrase split by punctuation or whitespace.
	terms := SearchTerms(q)
	if len(terms) > 1 {
		for _, field := range []fieldText{{"title", row.Title}, {"body", row.Body}} {
			for _, token := range terms {
				if segments, ok := literalSnippet(field.value, token); ok {
					return field.field, segments, true
				}
			}
		}
	}
	return "", nil, false
}

func literalSnippet(value, query string) ([]Snippet, bool) {
	needle := strings.ToLower(query)
	lower := strings.ToLower(norm.NFC.String(value))
	start := strings.Index(lower, needle)
	if start < 0 {
		return nil, false
	}
	from := utf8.RuneCountInString(lower[:start])
	to := from + utf8.RuneCountInString(needle)
	if !norm.NFC.IsNormalString(value) {
		// Translate a normalized span back to complete original character groups.
		var iterator norm.Iter
		iterator.InitString(norm.NFC, value)
		normalizedOffset, originalOffset := 0, 0
		originalFrom, originalTo := -1, -1
		for !iterator.Done() {
			pos := iterator.Pos()
			chunk := iterator.Next()
			next := normalizedOffset + utf8.RuneCount(chunk)
			end := originalOffset + utf8.RuneCountInString(value[pos:iterator.Pos()])
			if originalFrom < 0 && from < next {
				originalFrom = originalOffset
			}
			if to <= next {
				originalTo = end
				break
			}
			normalizedOffset, originalOffset = next, end
		}
		if originalFrom < 0 || originalTo < 0 {
			return nil, false
		}
		from, to = originalFrom, originalTo
	}
	source := []rune(value)
	if to > len(source) {
		return nil, false
	}
	var result []Snippet
	if from > 0 {
		result = append(result, Snippet{Text: string(source[max(0, from-48):from])})
	}
	result = append(result, Snippet{Text: string(source[from:to]), Match: true})
	if to < len(source) {
		result = append(result, Snippet{Text: string(source[to:min(len(source), to+72)])})
	}
	return result, true
}
