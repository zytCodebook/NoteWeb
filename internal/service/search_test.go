package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"devknowledge/internal/appdata"
)

func TestSearchReadPathsDoNotWaitForReconciliationWriter(t *testing.T) {
	data, err := appdata.Open(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	ws := NewWorkspaces(data, func(context.Context) Health { return DatabaseDown() })
	ws.mu.Lock()
	done := make(chan error, 1)
	go func() {
		_, searchErr := ws.Search(t.Context(), SearchQuery{Scope: "all", Q: "test"})
		_, tagsErr := ws.Tags(t.Context(), SearchQuery{Scope: "all"})
		_, listErr := ws.List(t.Context())
		done <- errors.Join(searchErr, tagsErr, listErr)
	}()
	var result error
	select {
	case result = <-done:
		ws.mu.Unlock()
	case <-time.After(2 * time.Second):
		ws.mu.Unlock()
		<-done
		t.Fatal("search read path waited for the reconciliation writer")
	}
	if result != nil {
		t.Fatal(result)
	}
}

func TestSearchSnippetAndBoundCursor(t *testing.T) {
	row := SearchCandidate{Filename: "Draft.md", Title: "Unrelated", Body: "Some code", Tags: []string{"café"}}
	field, snippet, ok := searchEvidence("café", row)
	if !ok || field != "tag" || len(snippet) != 1 || !snippet[0].Match {
		t.Fatal("tag-only evidence failed")
	}
	segments, ok := literalSnippet("Read É to continue", "é")
	if !ok || len(segments) != 3 || segments[1].Text != "É" || !segments[1].Match {
		t.Fatalf("normalized match lost original text: %+v", segments)
	}
	const id = "01AAAAAAAAAAAAAAAAAAAAAAAA"
	q, err := normalizeSearch(SearchQuery{Q: " 中Go ", Scope: "workspace", Workspace: id, Tags: []string{" É ", "É"}})
	if err != nil || q.Q != "中go" || len(q.Tags) != 1 || q.Tags[0] != "é" {
		t.Fatal("query normalization failed")
	}
	scope := map[string]searchableWorkspace{id: {}}
	key := SearchKey{Workspace: id, Hash: [32]byte{42}}
	fingerprint := searchFingerprint(q, []SearchScope{{ID: id, Metadata: IndexMetadata{Generation: 1}}})
	cursor := encodeSearchCursor(key, fingerprint)
	if got, err := decodeSearchCursor(cursor, fingerprint, scope); err != nil || got != key {
		t.Fatal("cursor round trip failed")
	}
	changed := searchFingerprint(q, []SearchScope{{ID: id, Metadata: IndexMetadata{Generation: 2}}})
	if _, err := decodeSearchCursor(cursor, changed, scope); !errors.Is(err, ErrSearchQuery) {
		t.Fatal("old generation cursor accepted")
	}
	if _, err := normalizeSearch(SearchQuery{Q: "secret", Scope: "all", Project: "missing"}); !errors.Is(err, ErrEditScope) {
		t.Fatal("unknown project widened search to all workspaces")
	}
}
