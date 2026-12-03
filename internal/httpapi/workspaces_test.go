package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"devknowledge/internal/appdata"
	"devknowledge/internal/service"

	"github.com/gin-gonic/gin"
)

func TestWorkspaceReadsWithoutMySQL(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("workspace containment is supported on Windows and Linux")
	}
	base := t.TempDir()
	root := filepath.Join(base, "workspace")
	nested := filepath.Join(root, "nested")
	sibling := filepath.Join(base, "sibling")
	for _, path := range []string{root, nested, sibling} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"workspace/README.md":        "# Home\n\n[Inside](nested/inside.md) [Outside](../sibling/outside.md)\n\n![Remote](https://invalid.example/image.png)\n\n<script>bad()</script>",
		"workspace/nested/inside.md": "# Inside\n\n[Back](../README.md)",
		"workspace/ᲀ.md":             "first", "workspace/В.md": "second",
		"sibling/outside.md": "must remain private",
	} {
		if err := os.WriteFile(filepath.Join(base, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dataPath := filepath.Join(base, "data")
	data, err := appdata.Open(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { data.Close() }()
	gin.SetMode(gin.TestMode)
	health := func(context.Context) service.Health {
		return service.ClassifySchema(service.MigrationState{Version: 1, Applied: true}, 1)
	}
	registry := service.NewWorkspaces(data, health)
	engine := NewWithWorkspaces(8080, health, nil, registry)
	if res := perform(engine, request(http.MethodGet, "/api/workspaces")); res.Code != http.StatusForbidden {
		t.Fatal("workspace read accepted without a session")
	}
	call := workspaceClient(t, engine)
	registration := func(path string) service.RegistrationRequest {
		return service.RegistrationRequest{RootPath: path, AccessMode: "read_only"}
	}
	res := call(http.MethodPost, "/api/workspaces", registration(root), http.StatusCreated)
	var workspace service.Workspace
	if err := json.Unmarshal(res, &workspace); err != nil || workspace.ID == "" || workspace.DisplayName != "workspace" {
		t.Fatalf("invalid registration response: %s", res)
	}
	if _, err := registry.Markdown(workspace.ID, "nested/inside.md"); err != nil {
		t.Fatalf("rooted nested read: %v", err)
	}
	if res := call(http.MethodPost, "/api/workspaces", registration(nested), http.StatusConflict); !bytes.Contains(res, []byte("E_WORKSPACE_OVERLAP")) {
		t.Fatalf("nested root was not rejected by identity: %s", res)
	}
	prefix := "/api/workspaces/" + workspace.ID
	document := prefix + "/document?relativePath="
	for _, path := range []string{"../sibling/outside.md", "nested/../README.md"} {
		call(http.MethodGet, document+url.QueryEscape(path), nil, http.StatusBadRequest)
	}
	call(http.MethodGet, document+"readme.md", nil, http.StatusNotFound)
	read := func(fn workspaceRequest, path string) string {
		t.Helper()
		var note struct {
			HTML     string
			Markdown string
			PathKey  *string
		}
		res := fn(http.MethodGet, document+url.QueryEscape(path), nil, http.StatusOK)
		if err := json.Unmarshal(res, &note); err != nil || note.PathKey != nil {
			t.Fatalf("unexpected read response: %s", res)
		}
		return note.HTML
	}
	html := read(call, "README.md")
	if !strings.Contains(html, `note=nested%2Finside.md`) || !strings.Contains(html, `data-blocked-link`) ||
		strings.Contains(html, "<script") || strings.Contains(html, "<img") || strings.Contains(html, "../sibling") {
		t.Fatalf("unsafe or missing rendered links: %s", html)
	}
	if !strings.Contains(read(call, "nested/inside.md"), "note=README.md") ||
		!strings.Contains(read(call, "ᲀ.md"), "first") || !strings.Contains(read(call, "В.md"), "second") {
		t.Fatal("exact-name reads did not preserve distinct files and in-root parent links")
	}
	reference := service.ReadingReference{WorkspaceID: workspace.ID, RelativePath: "nested/inside.md"}
	position := &service.ReadingPosition{HeadingID: "inside", ScrollOffset: 440, HeadingOffset: 128}
	call(http.MethodPost, "/api/recents/opened", service.ReadingUpdate{ReadingReference: reference}, http.StatusNoContent)
	call(http.MethodPut, "/api/recents/position", service.ReadingUpdate{ReadingReference: reference, Position: position}, http.StatusNoContent)
	readingBefore, err := data.ReadReadingState()
	if err != nil || bytes.Contains(readingBefore, []byte("pathKey")) {
		t.Fatal("local reading state did not remain independent of canonical keys")
	}
	key := "unverified-key"
	keyed := reference
	keyed.PathKey = &key
	if response := call(http.MethodPut, "/api/recents/position", service.ReadingUpdate{ReadingReference: keyed, Position: position}, http.StatusConflict); !bytes.Contains(response, []byte("E_PATH_KEY_UNAVAILABLE")) {
		t.Fatalf("unverified canonical key was accepted: %s", response)
	}
	before, err := data.ReadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	data.Close()
	data, err = appdata.Open(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	healthDown := func(context.Context) service.Health { return service.DatabaseDown() }
	degraded := workspaceClient(t, NewWithWorkspaces(8080, healthDown, nil, service.NewWorkspaces(data, healthDown)))
	degraded(http.MethodGet, prefix+"/tree", nil, http.StatusOK)
	var restored struct{ LastOpened *service.RecentDocument }
	if err := json.Unmarshal(degraded(http.MethodGet, "/api/recents", nil, http.StatusOK), &restored); err != nil ||
		restored.LastOpened == nil || !restored.LastOpened.Available || restored.LastOpened.RelativePath != reference.RelativePath ||
		restored.LastOpened.Position != *position {
		t.Fatal("could not restore the exact reading position after restarting without MySQL")
	}
	degraded(http.MethodPut, "/api/recents/position", service.ReadingUpdate{ReadingReference: reference, Position: position}, http.StatusServiceUnavailable)
	readingAfter, err := data.ReadReadingState()
	if err != nil || !bytes.Equal(readingBefore, readingAfter) {
		t.Fatal("a rejected request changed the reading record")
	}
	if !strings.Contains(read(degraded, "nested/inside.md"), "Inside") {
		t.Fatal("registered note no longer readable in degraded mode")
	}
	if res := degraded(http.MethodPost, "/api/workspaces", registration(sibling), http.StatusServiceUnavailable); !bytes.Contains(res, []byte("E_DB_UNAVAILABLE")) {
		t.Fatal("new registration accepted during database outage")
	}
	after, err := data.ReadCatalog()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("degraded requests changed the catalog")
	}
}

type workspaceRequest func(string, string, any, int) []byte

func workspaceClient(t *testing.T, engine http.Handler) workspaceRequest {
	t.Helper()
	session := sessionRequest(engine, localOrigin, "same-origin")
	var credentials map[string]string
	if session.Code != http.StatusOK || json.Unmarshal(session.Body.Bytes(), &credentials) != nil {
		t.Fatal("cannot obtain a local session")
	}
	return func(method string, path string, body any, status int) []byte {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, localOrigin+path, bytes.NewReader(data))
		for _, cookie := range session.Result().Cookies() {
			req.AddCookie(cookie)
		}
		req.Header.Set("Origin", localOrigin)
		req.Header.Set(csrfHeader, credentials["csrf"])
		res := perform(engine, req)
		if res.Code != status {
			t.Fatalf("%s %s returned %d, expected %d: %s", method, path, res.Code, status, res.Body.String())
		}
		return res.Body.Bytes()
	}
}
