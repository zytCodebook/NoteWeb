package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/service"
	"devknowledge/migrations"
)

func TestEditorAccessDraftAndStaging(t *testing.T) {
	f := newReadingFixture(t)
	current := service.ClassifySchema(service.MigrationState{Applied: true, Version: migrations.LatestVersion}, migrations.LatestVersion)
	health := func(context.Context) service.Health { return current }
	ws := service.NewWorkspaces(f.data, health)
	engine := NewWithWorkspaces(8080, health, nil, ws)
	call := workspaceClient(t, engine)
	prefix := "/api/workspaces/" + f.id
	var note service.Document
	if err := json.Unmarshal(call(http.MethodGet, prefix+"/document?relativePath=Note.md", nil, 200), &note); err != nil || note.Revision == "" || note.DraftAvailable {
		t.Fatal("invalid reader response")
	}
	zero := uint64(0)
	draft := service.DraftUpdate{RelativePath: "Note.md", ExpectedDraftVersion: &zero, Draft: service.Draft{Source: "# draft", BaseRevision: note.Revision}}
	write := service.DocumentWrite{RelativePath: "Note.md", Markdown: &draft.Source, ExpectedRevision: note.Revision}
	for _, req := range []struct {
		method, suffix string
		body           any
	}{
		{http.MethodPut, "/draft", draft}, {http.MethodDelete, "/draft?relativePath=Note.md&expectedDraftVersion=0", nil},
		{http.MethodPut, "/document", write}, {http.MethodPost, "/document", service.DocumentWrite{RelativePath: "New.md"}},
		{http.MethodPost, "/staged-images", nil},
	} {
		requireErrorCode(t, call(req.method, prefix+req.suffix, req.body, 403), "E_WORKSPACE_READ_ONLY")
	}
	writeMode, newName := "read_write", "Renamed workspace"
	patch := service.WorkspacePatch{DisplayName: &newName, AccessMode: &writeMode}
	var changed service.Workspace
	if err := json.Unmarshal(call(http.MethodPatch, prefix, patch, 200), &changed); err != nil || changed.DisplayName != newName || changed.AccessMode != writeMode {
		t.Fatal("patch did not publish workspace summary")
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	status, body := uploadEditorImage(t, engine, prefix+"/staged-images", "fixture.png", encoded.Bytes())
	var stage service.Stage
	if status != 201 || json.Unmarshal(body, &stage) != nil || stage.ID == "" || stage.Reference == "" {
		t.Fatalf("staging failed: %d %s", status, body)
	}
	status, body = uploadEditorImage(t, engine, prefix+"/staged-images", "fixture.png", []byte("not raster data"))
	if status != 422 {
		t.Fatalf("invalid image returned %d", status)
	}
	requireErrorCode(t, body, "E_IMAGE_UNSUPPORTED")
	draft.Source += "\n![test](" + stage.Reference + ")"
	draft.StagedImages = []string{stage.ID}
	var saved service.DraftState
	if err := json.Unmarshal(call(http.MethodPut, prefix+"/draft", draft, 200), &saved); err != nil || saved.DraftVersion != 1 || saved.Draft == nil {
		t.Fatal("draft not persisted")
	}
	resumed := workspaceClient(t, NewWithWorkspaces(8080, health, nil, service.NewWorkspaces(f.data, health)))
	if err := json.Unmarshal(resumed(http.MethodGet, prefix+"/document?relativePath=Note.md", nil, 200), &note); err != nil || !note.DraftAvailable || note.DraftVersion != 1 {
		t.Fatal("reader lost draft availability")
	}
	if got := resumed(http.MethodGet, prefix+"/staged-images/"+stage.ID+"?notePath=Note.md", nil, 200); !bytes.Equal(got, encoded.Bytes()) {
		t.Fatal("reopened draft lost staged bytes")
	}
	readOnly := "read_only"
	resumed(http.MethodPatch, prefix, service.WorkspacePatch{AccessMode: &readOnly}, 200)
	resumed(http.MethodGet, prefix+"/staged-images/"+stage.ID+"?notePath=Note.md", nil, 200)
	resumed(http.MethodPatch, prefix, service.WorkspacePatch{AccessMode: &writeMode}, 200)
	resumed(http.MethodGet, prefix+"/staged-images/"+stage.ID+"?notePath=Other.md", nil, 422)
	resumed(http.MethodDelete, prefix+"/draft?relativePath=Note.md&expectedDraftVersion=1", nil, 200)
	stale := uint64(1)
	draft.ExpectedDraftVersion = &stale
	requireErrorCode(t, resumed(http.MethodPut, prefix+"/draft", draft, 409), "E_DRAFT_VERSION_CONFLICT")
	if err := json.Unmarshal(resumed(http.MethodGet, prefix+"/draft?relativePath=Note.md", nil, 200), &saved); err != nil || saved.DraftVersion != 2 || saved.Draft != nil {
		t.Fatal("stale autosave recreated discarded draft")
	}
	for _, test := range []struct {
		health service.Health
		code   string
	}{
		{service.DatabaseDown(), "E_DB_UNAVAILABLE"},
		{service.ClassifySchema(service.MigrationState{}, migrations.LatestVersion), "E_SCHEMA_PENDING"},
	} {
		current = test.health
		for _, req := range []struct {
			method, suffix string
			body           any
		}{
			{http.MethodPatch, "", patch}, {http.MethodPut, "/draft", draft}, {http.MethodDelete, "/draft?relativePath=Note.md&expectedDraftVersion=2", nil},
			{http.MethodPut, "/document", write}, {http.MethodPost, "/document", service.DocumentWrite{RelativePath: "New.md"}}, {http.MethodPost, "/staged-images", nil},
		} {
			requireErrorCode(t, resumed(req.method, prefix+req.suffix, req.body, 503), test.code)
		}
		resumed(http.MethodGet, prefix+"/document?relativePath=Note.md", nil, 200)
		preview := resumed(http.MethodPost, prefix+"/preview", map[string]string{"relativePath": "Note.md", "markdown": "# Preview\n\n<script>inert()</script>\n\n![remote](https://invalid.example/example.png)"}, 200)
		var rendered struct{ HTML string }
		if json.Unmarshal(preview, &rendered) != nil || !bytes.Contains([]byte(rendered.HTML), []byte(`<h1 id="preview">`)) || bytes.Contains([]byte(rendered.HTML), []byte(`<script>`)) || bytes.Contains([]byte(rendered.HTML), []byte(`<img`)) {
			t.Fatalf("preview differed from the safe reader contract: %s", preview)
		}
	}
}

func TestDocumentWriteRoutes(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("guarded canonical writes require NTFS")
	}
	f := newReadingFixture(t)
	health := func(context.Context) service.Health {
		return service.ClassifySchema(service.MigrationState{Applied: true, Version: migrations.LatestVersion}, migrations.LatestVersion)
	}
	client := f.client(t, health, nil, nil)
	prefix := "/api/workspaces/" + f.id
	mode := "read_write"
	client(http.MethodPatch, prefix, service.WorkspacePatch{AccessMode: &mode}, 200)
	var document service.Document
	response := client(http.MethodPost, prefix+"/document", service.DocumentWrite{RelativePath: "Created.md"}, 201)
	if json.Unmarshal(response, &document) != nil || document.RelativePath != "Created.md" || document.Revision != fsroot.Revision(nil) {
		t.Fatalf("unexpected blank creation: %s", response)
	}
	changed := "# saved\r\n"
	req := service.DocumentWrite{RelativePath: "Created.md", Markdown: &changed, ExpectedRevision: document.Revision}
	response = client(http.MethodPut, prefix+"/document", req, 200)
	if json.Unmarshal(response, &document) != nil || document.Revision != fsroot.Revision([]byte(changed)) || document.IndexState != "pending_reindex" {
		t.Fatalf("unexpected save result: %s", response)
	}
	target := filepath.Join(f.root, "Created.md")
	external := []byte("# external")
	if err := os.WriteFile(target, external, 0600); err != nil {
		t.Fatal(err)
	}
	req.ExpectedRevision = document.Revision
	response = client(http.MethodPut, prefix+"/document", req, 409)
	requireErrorCode(t, response, "E_REVISION_CONFLICT")
	var conflict struct{ Error struct{ Revision string } }
	if json.Unmarshal(response, &conflict) != nil || conflict.Error.Revision != fsroot.Revision(external) {
		t.Fatal("conflict omitted current disk revision")
	}
	if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, external) {
		t.Fatal("conflict overwrote external bytes")
	}
}

func uploadEditorImage(t *testing.T, engine http.Handler, route, name string, data []byte) (int, []byte) {
	t.Helper()
	var body bytes.Buffer
	upload := multipart.NewWriter(&body)
	if err := upload.WriteField("relativePath", "Note.md"); err != nil {
		t.Fatal(err)
	}
	image, err := upload.CreateFormFile("image", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := image.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := upload.Close(); err != nil {
		t.Fatal(err)
	}
	session := sessionRequest(engine, localOrigin, "same-origin")
	var credentials map[string]string
	if session.Code != 200 || json.Unmarshal(session.Body.Bytes(), &credentials) != nil {
		t.Fatal("missing local session")
	}
	request := httptest.NewRequest(http.MethodPost, localOrigin+route, &body)
	for _, cookie := range session.Result().Cookies() {
		request.AddCookie(cookie)
	}
	request.Header.Set("Origin", localOrigin)
	request.Header.Set(csrfHeader, credentials["csrf"])
	request.Header.Set("Content-Type", upload.FormDataContentType())
	res := perform(engine, request)
	return res.Code, res.Body.Bytes()
}
