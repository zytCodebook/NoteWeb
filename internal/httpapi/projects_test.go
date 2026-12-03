package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"devknowledge/internal/service"
	"devknowledge/migrations"
)

func TestProjectBindingRulesAndReading(t *testing.T) {
	f := newReadingFixture(t)
	var unavailable bool
	health := func(context.Context) service.Health {
		if unavailable {
			return service.DatabaseDown()
		}
		return service.ClassifySchema(service.MigrationState{Applied: true, Version: migrations.LatestVersion}, migrations.LatestVersion)
	}
	request := f.client(t, health, nil, nil)
	write := func(name, contents string) {
		t.Helper()
		path := filepath.Join(f.root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const task = "alpha/nested/Tasks (one).md"
	const existing = "# Keep existing AGENTS.md\r\n"
	write(task, "---\ntitle: 'Roadmap [scope] (v1)'\n---\n# Tasks")
	write("alpha/AGENTS.md", existing)
	write("alpha-other/Outside.md", "# Outside")
	var project service.Project
	decode := func(body []byte, dest any) {
		t.Helper()
		if err := json.Unmarshal(body, dest); err != nil {
			t.Fatal(err)
		}
	}
	decode(request("POST", "/api/projects", map[string]any{"name": "Plan", "phase": "Build"}, 201), &project)
	path := "/api/projects/" + project.ID
	rules := path + "/rules"
	preview := func(paths ...string) service.RulesPreview {
		t.Helper()
		var result service.RulesPreview
		decode(request("POST", rules+"/preview", map[string]any{"relativePaths": paths, "expectedRevision": project.Revision}, 200), &result)
		return result
	}
	checkError := func(method, path string, body any, status int, code string) {
		t.Helper()
		requireErrorCode(t, request(method, path, body, status), code)
	}
	if got := preview(); got.SuggestedPath != nil || len(got.ReferencedDocuments) != 0 {
		t.Fatalf("unbound preview: %+v", got)
	}
	checkError("POST", rules+"/preview", map[string]any{"relativePaths": []string{task}}, 403, "E_PROJECT_SCOPE")
	request("PUT", "/api/rules/global", map[string]any{"markdown": "Global line", "expectedRevision": 0}, 200)
	request("PUT", rules, map[string]any{"markdown": "Project line", "expectedRevision": 0}, 200)
	request("GET", "/api/projects", nil, 200)
	var view service.RulesView
	decode(request("GET", rules, nil, 200), &view)
	if view.Global.Markdown != "Global line" || view.Project == nil || view.Project.Markdown != "Project line" {
		t.Fatalf("inherited rules: %+v", view)
	}
	update := func(endpoint string, data map[string]any) {
		t.Helper()
		data["expectedRevision"] = project.Revision
		decode(request("PUT", path+endpoint, data, 200), &project)
	}
	update("/binding", map[string]any{"workspaceId": f.id, "directory": nil})
	if project.Binding == nil || project.Binding.Directory != nil {
		t.Fatalf("workspace root binding: %+v", project.Binding)
	}
	update("/binding", map[string]any{"workspaceId": f.id, "directory": "alpha"})
	update("/shortcuts", map[string]any{"shortcuts": map[string]string{"tasks": task}})
	got := preview(task, task)
	markdown := strings.ReplaceAll(got.Markdown, "\r\n", "\n")
	if got.SuggestedPath == nil || *got.SuggestedPath != "alpha/AGENTS.md" || len(got.ReferencedDocuments) != 1 ||
		!strings.Contains(markdown, "## Global rules\n\nGlobal line\n\n## Project rules\n\nProject line") ||
		!strings.Contains(got.Markdown, "- [Roadmap \\[scope\\] \\(v1\\)](nested/Tasks%20%28one%29.md)") {
		t.Fatalf("preview: %+v", got)
	}
	state := snapshotDirs(t, f.data.Path())
	checkError("PATCH", path, map[string]any{"name": "overwrite", "expectedRevision": 1}, 409, "E_PROJECT_REVISION_CONFLICT")
	checkError("PUT", rules, map[string]any{"markdown": "overwrite", "expectedRevision": 0}, 409, "E_PROJECT_REVISION_CONFLICT")
	checkError("PUT", "/api/rules/global", map[string]any{"markdown": "overwrite", "expectedRevision": 0}, 409, "E_PROJECT_REVISION_CONFLICT")
	checkError("PUT", path+"/shortcuts", map[string]any{"shortcuts": map[string]string{"tasks": "alpha-other/Outside.md"}, "expectedRevision": project.Revision}, 403, "E_PROJECT_SCOPE")
	checkError("POST", rules+"/preview", map[string]any{"relativePaths": []string{"alpha/../Note.md"}}, 403, "E_PROJECT_SCOPE")
	if !reflect.DeepEqual(state, snapshotDirs(t, f.data.Path())) {
		t.Fatal("rejected updates modified the catalog or its backup")
	}
	root := "/api/workspaces/" + f.id
	query := url.Values{"projectId": {project.ID}}
	tree := request("GET", root+"/tree?"+query.Encode(), nil, 200)
	if !bytes.Contains(tree, []byte("alpha/nested")) || bytes.Contains(tree, []byte("alpha-other")) {
		t.Fatalf("wrong tree: %s", tree)
	}
	query.Set("relativePath", task)
	request("GET", root+"/document?"+query.Encode(), nil, 200)
	query.Set("relativePath", "alpha-other/Outside.md")
	checkError("GET", root+"/document?"+query.Encode(), nil, 403, "E_PROJECT_SCOPE")
	checkError("GET", root+"/tree?projectId="+project.ID+"&directory=alpha-other", nil, 403, "E_PROJECT_SCOPE")
	checkError("POST", root+"/document", map[string]any{"projectId": project.ID, "relativePath": "alpha/New.md"}, 403, "E_WORKSPACE_READ_ONLY")
	ref := service.ReadingReference{WorkspaceID: f.id, RelativePath: task, ProjectID: project.ID}
	request("POST", "/api/recents/opened", service.ReadingUpdate{ReadingReference: ref}, 204)
	if recent := request("GET", "/api/recents", nil, 200); !bytes.Contains(recent, []byte("\"projectName\":\"Plan\"")) {
		t.Fatalf("missing project reading context: %s", recent)
	}
	update("/binding", map[string]any{"workspaceId": f.id, "directory": "alpha-other"})
	if shortcut := project.Shortcuts["tasks"]; shortcut.Valid || shortcut.RelativePath != task {
		t.Fatalf("old shortcut must require reselection: %+v", shortcut)
	}
	checkError("POST", rules+"/preview", map[string]any{"relativePaths": []string{task}}, 403, "E_PROJECT_SCOPE")
	if preview().SuggestedPath == nil {
		t.Fatal("rebound preview lost its placement")
	}
	update("/shortcuts", map[string]any{"shortcuts": map[string]string{"tasks": "alpha-other/Outside.md"}})
	if !project.Shortcuts["tasks"].Valid {
		t.Fatal("reselection should restore the shortcut")
	}
	request = f.client(t, health, nil, nil)
	decode(request("GET", path, nil, 200), &project)
	if !project.Shortcuts["tasks"].Valid || project.Binding == nil || *project.Binding.Directory != "alpha-other" {
		t.Fatalf("lost persistent state: %+v", project)
	}
	if recent := request("GET", "/api/recents", nil, 200); bytes.Contains(recent, []byte("\"projectId\"")) {
		t.Fatalf("rebound recent should remain readable in personal knowledge: %s", recent)
	}
	if err := os.Rename(filepath.Join(f.root, "alpha-other"), filepath.Join(f.root, "old-alpha-other")); err != nil {
		t.Fatal(err)
	}
	write("alpha-other/Outside.md", "# Different directory identity")
	checkError("GET", root+"/document?"+query.Encode(), nil, 403, "E_PROJECT_SCOPE")
	checkError("POST", rules+"/preview", map[string]any{"relativePaths": []string{"alpha-other/Outside.md"}}, 403, "E_PROJECT_SCOPE")
	update("/binding", map[string]any{"workspaceId": f.id, "directory": "alpha-other"})
	if project.Shortcuts["tasks"].Valid {
		t.Fatal("replacing the bound directory must require shortcut reselection")
	}
	unavailable = true
	request("GET", path, nil, 200)
	preview("alpha-other/Outside.md")
	checkError("PUT", rules, map[string]any{"markdown": "paused", "expectedRevision": 1}, 503, "E_DB_UNAVAILABLE")
	checkError("PATCH", path, map[string]any{"name": "paused", "expectedRevision": project.Revision}, 503, "E_DB_UNAVAILABLE")
	if contents, err := os.ReadFile(filepath.Join(f.root, "alpha", "AGENTS.md")); err != nil || string(contents) != existing {
		t.Fatalf("existing AGENTS.md modified: %v", err)
	}
}
