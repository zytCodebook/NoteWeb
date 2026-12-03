package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/service"
	"devknowledge/migrations"
)

func TestMutationHTTPContracts(t *testing.T) {
	f := newReadingFixture(t)
	h := service.ClassifySchema(service.MigrationState{Applied: true, Version: migrations.LatestVersion}, migrations.LatestVersion)
	client := f.client(t, func(context.Context) service.Health { return h }, nil, nil)
	root := "/api/workspaces/" + f.id
	const original = "# Preserve exact bytes\r\n"
	revision := fsroot.Revision([]byte(original))
	readOnlyRename := service.MutationRequest{RelativePath: "Note.md", NewRelativePath: "Renamed.md", ExpectedRevision: revision}
	requireErrorCode(t, client(http.MethodPost, root+"/document/rename", readOnlyRename, 403), "E_WORKSPACE_READ_ONLY")
	client(http.MethodGet, root+"/trash", nil, 200)
	client(http.MethodPatch, root, map[string]string{"accessMode": "read_write"}, 200)
	query := url.Values{"relativePath": {"Note.md"}, "expectedRevision": {revision}}
	requireErrorCode(t, client(http.MethodDelete, root+"/document?"+query.Encode()+"&bogus=one", nil, 400), "E_PATH_INVALID")
	h = service.DatabaseDown()
	requireErrorCode(t, client(http.MethodDelete, root+"/document?"+query.Encode(), nil, 503), "E_DB_UNAVAILABLE")
	client(http.MethodGet, root+"/trash", nil, 200)
	h = service.ClassifySchema(service.MigrationState{Applied: true, Version: migrations.LatestVersion}, migrations.LatestVersion)
	if runtime.GOOS != "windows" {
		requireErrorCode(t, client(http.MethodDelete, root+"/document?"+query.Encode(), nil, 500), "E_DURABILITY_UNVERIFIED")
		if actual, err := os.ReadFile(filepath.Join(f.root, "Note.md")); err != nil || string(actual) != original {
			t.Fatal("unverified delete modified the source")
		}
		return
	}
	stale := readOnlyRename
	stale.ExpectedRevision = fsroot.Revision([]byte("stale"))
	requireErrorCode(t, client(http.MethodPost, root+"/document/rename", stale, 409), "E_REVISION_CONFLICT")
	var renamed service.MutationResult
	if err := json.Unmarshal(client(http.MethodPost, root+"/document/rename", readOnlyRename, 200), &renamed); err != nil ||
		renamed.RelativePath != "Renamed.md" || renamed.Revision != revision || renamed.IndexState != "pending_reindex" {
		t.Fatalf("rename response: %+v %v", renamed, err)
	}
	var recents struct{ Recents []service.RecentDocument }
	if err := json.Unmarshal(client(http.MethodGet, "/api/recents", nil, 200), &recents); err != nil ||
		len(recents.Recents) != 1 || !recents.Recents[0].Available || recents.Recents[0].RelativePath != "Renamed.md" ||
		recents.Recents[0].Position != f.position {
		t.Fatalf("rename did not preserve the recent file identity and position: %+v %v", recents, err)
	}
	query.Set("relativePath", "Renamed.md")
	var deleted service.MutationResult
	if err := json.Unmarshal(client(http.MethodDelete, root+"/document?"+query.Encode(), nil, 200), &deleted); err != nil || deleted.EntryID == "" {
		t.Fatalf("delete response: %+v %v", deleted, err)
	}
	restoreURL := root + "/trash/" + deleted.EntryID + "/restore"
	path := filepath.Join(f.root, "Renamed.md")
	const other = "# Externally created note"
	if err := os.WriteFile(path, []byte(other), 0600); err != nil {
		t.Fatal(err)
	}
	body := client(http.MethodPost, restoreURL, struct{}{}, 409)
	requireErrorCode(t, body, "E_RESTORE_CONFLICT")
	var conflict struct {
		Error struct{ CurrentHash, TrashHash string }
	}
	if err := json.Unmarshal(body, &conflict); err != nil || conflict.Error.CurrentHash != fsroot.Revision([]byte(other)) || conflict.Error.TrashHash != revision {
		t.Fatalf("restore conflict: %s", body)
	}
	if current, err := os.ReadFile(path); err != nil || string(current) != other {
		t.Fatal("restore conflict changed the occupant")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	client(http.MethodPost, restoreURL, struct{}{}, 200)
	if current, err := os.ReadFile(path); err != nil || string(current) != original {
		t.Fatal("restore did not install the exact original bytes")
	}
	var trash struct{ Entries []service.TrashEntry }
	if err := json.Unmarshal(client(http.MethodGet, root+"/trash", nil, 200), &trash); err != nil ||
		len(trash.Entries) != 1 || !trash.Entries[0].RestorePending {
		t.Fatalf("restored entry was not marked pending while index is unavailable: %+v %v", trash, err)
	}
}

func TestGitHTTPContracts(t *testing.T) {
	f := newReadingFixture(t)
	client := f.client(t, func(context.Context) service.Health { return service.DatabaseDown() }, nil, nil)
	root := "/api/workspaces/" + f.id
	var view service.GitResult
	if err := json.Unmarshal(client(http.MethodGet, root+"/git/status", nil, 200), &view); err != nil || view.Available || view.Reason == "" {
		t.Fatalf("unavailable git response: %+v %v", view, err)
	}
	for _, query := range []string{"limit=101", "offset=-1", "limit=2&limit=3", "path=../other"} {
		requireErrorCode(t, client(http.MethodGet, root+"/git/log?"+query, nil, 400), "E_GIT_QUERY_INVALID")
	}
	client(http.MethodGet, root+"/document?relativePath=Note.md", nil, 200)
}

func TestMissingGitHTTPPreservesNoteWorkflows(t *testing.T) {
	f := newReadingFixture(t)
	health := func(context.Context) service.Health {
		return service.ClassifySchema(service.MigrationState{Applied: true, Version: migrations.LatestVersion}, migrations.LatestVersion)
	}
	ws := service.WithMissingGitForTest(service.NewWorkspaces(f.data, health))
	client := workspaceClient(t, NewWithWorkspaces(8080, health, nil, ws))
	root := "/api/workspaces/" + f.id
	for _, route := range []string{"/git/status", "/git/log?limit=5"} {
		var view service.GitResult
		if err := json.Unmarshal(client(http.MethodGet, root+route, nil, 200), &view); err != nil || view.Available || view.Reason != "git_missing" {
			t.Fatalf("expected git_missing on %s: %+v, %v", route, view, err)
		}
	}
	client(http.MethodGet, root+"/document?relativePath=Note.md", nil, 200)
	client(http.MethodPatch, root, map[string]string{"accessMode": "read_write"}, 200)
	zero := uint64(0)
	client(http.MethodPut, root+"/draft", service.DraftUpdate{RelativePath: "Note.md", ExpectedDraftVersion: &zero,
		Draft: service.Draft{Source: "# Draft with no Git", BaseRevision: fsroot.Revision([]byte("# Preserve exact bytes\r\n"))}}, 200)
	if runtime.GOOS == "windows" {
		client(http.MethodPost, root+"/document", service.DocumentWrite{RelativePath: "Without Git.md"}, 201)
		client(http.MethodGet, root+"/document?relativePath=Without+Git.md", nil, 200)
	}
}
