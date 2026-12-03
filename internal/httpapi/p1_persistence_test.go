package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"devknowledge/internal/appdata"
	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"
	"devknowledge/migrations"

	"github.com/gin-gonic/gin"
)

const migrateGuidance = "Run devknowledge migrate up explicitly."

type pendingSchemaCase struct {
	state            service.MigrationState
	reason, guidance string
}

var pendingSchemas = []pendingSchemaCase{
	{service.MigrationState{}, "schema_unapplied", migrateGuidance},
	{service.MigrationState{Applied: true, Version: migrations.LatestVersion - 1}, "schema_behind", migrateGuidance},
	{service.MigrationState{Applied: true, Version: migrations.LatestVersion, Dirty: true}, "schema_dirty", "Inspect the failed migration before repair or index rebuild."},
	{service.MigrationState{Applied: true, Version: migrations.LatestVersion + 1}, "schema_ahead", "Use a binary that supports the applied schema."},
}

type readingFixture struct {
	data          *appdata.Store
	root, sibling string
	id            string
	ref           service.ReadingReference
	position      service.ReadingPosition
}

func newReadingFixture(t *testing.T) readingFixture {
	t.Helper()
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("workspace reader fixture needs a supported filesystem")
	}
	gin.SetMode(gin.TestMode)
	base := t.TempDir()
	f := readingFixture{root: filepath.Join(base, "workspace"), sibling: filepath.Join(base, "other")}
	for _, dir := range []string{f.root, f.sibling} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2ioAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"Note.md": []byte("# Preserve exact bytes\r\n"), "pixel.png": png} {
		if err := os.WriteFile(filepath.Join(f.root, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	f.data, err = appdata.Open(filepath.Join(base, "app-data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.data.Close)
	health := func(context.Context) service.Health {
		return service.ClassifySchema(service.MigrationState{Applied: true, Version: migrations.LatestVersion}, migrations.LatestVersion)
	}
	client := f.client(t, health, nil, nil)
	var workspace service.Workspace
	if err := json.Unmarshal(client(http.MethodPost, "/api/workspaces", f.registration(f.root), 201), &workspace); err != nil || workspace.ID == "" {
		t.Fatal("could not seed a workspace through the registration endpoint")
	}
	f.id = workspace.ID
	f.ref = service.ReadingReference{WorkspaceID: f.id, RelativePath: "Note.md"}
	f.position = service.ReadingPosition{HeadingID: "preserve-exact-bytes", ScrollOffset: 64}
	client(http.MethodPost, "/api/recents/opened", service.ReadingUpdate{ReadingReference: f.ref}, 204)
	client(http.MethodPut, "/api/recents/position", service.ReadingUpdate{ReadingReference: f.ref, Position: &f.position}, 204)
	return f
}

func (f readingFixture) registration(path string) service.RegistrationRequest {
	return service.RegistrationRequest{RootPath: path, AccessMode: "read_only"}
}

func (f readingFixture) client(t *testing.T, health func(context.Context) service.Health, index service.PathIndex, probe service.PathProbe) workspaceRequest {
	t.Helper()
	ws := service.NewIndexedWorkspaces(service.NewWorkspaces(f.data, health), index, probe)
	return workspaceClient(t, NewWithWorkspaces(8080, health, nil, ws))
}

func snapshotDirs(t *testing.T, dirs ...string) map[string][]byte {
	t.Helper()
	files := make(map[string][]byte)
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Name() == "writer.lock" {
				continue // The OS lock owns a byte range on Windows.
			}
			path := filepath.Join(dir, entry.Name())
			files[path], err = os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	return files
}

func requireErrorCode(t *testing.T, body []byte, want string) {
	t.Helper()
	var envelope struct{ Error struct{ Code string } }
	if json.Unmarshal(body, &envelope) != nil || envelope.Error.Code != want {
		t.Fatalf("expected %s, got %s", want, body)
	}
}

func TestPendingSchemaReaderMatrix(t *testing.T) {
	for _, tc := range pendingSchemas {
		t.Run(tc.reason, func(t *testing.T) {
			health := func(context.Context) service.Health {
				return service.ClassifySchema(tc.state, migrations.LatestVersion)
			}
			index := &memoryPathIndex{}
			verifyPendingSchemaReader(t, tc, health, index)
			if index.reads != 0 || index.writes != 0 || index.meta.Generation != 0 {
				t.Fatal("pending schema touched path index rows")
			}
		})
	}
}

func verifyPendingSchemaReader(t *testing.T, tc pendingSchemaCase, health func(context.Context) service.Health, index service.PathIndex) {
	t.Helper()
	f := newReadingFixture(t)
	probe := func(context.Context, fsroot.Registration) (pathkey.Codec, []string, error) {
		t.Error("schema-pending operation probed canonical path rules")
		return pathkey.ByteExact(), []string{"Note.md"}, nil
	}
	client := f.client(t, health, index, probe)
	dirs := []string{f.data.Path(), f.root, f.sibling}
	before := snapshotDirs(t, dirs...)
	var got service.Health
	body := client(http.MethodGet, "/healthz", nil, 200)
	if err := json.Unmarshal(body, &got); err != nil || !reflect.DeepEqual(got, service.Health{
		Status: "degraded", DB: "up", Schema: "pending", Reasons: []string{tc.reason}, Guidance: tc.guidance,
	}) {
		t.Fatalf("unexpected health: %s", body)
	}
	prefix := "/api/workspaces/" + f.id
	if !bytes.Contains(client(http.MethodGet, prefix+"/tree", nil, 200), []byte(`"Note.md"`)) {
		t.Fatal("directory tree did not include the registered note")
	}
	var document struct{ Markdown string }
	if err := json.Unmarshal(client(http.MethodGet, prefix+"/document?relativePath=Note.md", nil, 200), &document); err != nil ||
		document.Markdown != string(before[filepath.Join(f.root, "Note.md")]) {
		t.Fatal("reader did not return original Markdown")
	}
	if image := client(http.MethodGet, prefix+"/image?notePath=Note.md&relativePath=pixel.png", nil, 200); !bytes.Equal(image, before[filepath.Join(f.root, "pixel.png")]) {
		t.Fatal("reader did not return original image")
	}
	var recents struct{ LastOpened *service.RecentDocument }
	if err := json.Unmarshal(client(http.MethodGet, "/api/recents", nil, 200), &recents); err != nil ||
		recents.LastOpened == nil || !recents.LastOpened.Available || recents.LastOpened.ReadingReference != f.ref || recents.LastOpened.Position != f.position {
		t.Fatal("recents did not restore the original position")
	}
	key := "previous-key"
	keyed := f.ref
	keyed.PathKey = &key
	for _, ref := range []service.ReadingReference{f.ref, keyed} {
		requireErrorCode(t, client(http.MethodPost, "/api/recents/opened", service.ReadingUpdate{ReadingReference: ref}, 503), "E_SCHEMA_PENDING")
		requireErrorCode(t, client(http.MethodPut, "/api/recents/position", service.ReadingUpdate{ReadingReference: ref, Position: &service.ReadingPosition{ScrollOffset: 128}}, 503), "E_SCHEMA_PENDING")
	}
	requireErrorCode(t, client(http.MethodPost, "/api/workspaces", f.registration(f.sibling), 503), "E_SCHEMA_PENDING")
	requireErrorCode(t, client(http.MethodPut, prefix+"/path-index?relativePath=Note.md", nil, 503), "E_SCHEMA_PENDING")
	requireErrorCode(t, client(http.MethodPost, prefix+"/path-index/rebuild", nil, 503), "E_SCHEMA_PENDING")
	if !reflect.DeepEqual(snapshotDirs(t, dirs...), before) {
		t.Fatal("pending schema requests changed workspace or application data bytes")
	}
}

func TestInvalidPrivateRecordPreserved(t *testing.T) {
	for _, record := range []struct{ file, collection, invalid, code string }{
		{"catalog.json", "workspaces", `{"formatVersion":1,"workspaces":[{}]}`, "E_CATALOG_UNAVAILABLE"},
		{"reading.json", "recents", `{"formatVersion":1,"recents":[{}]}`, "E_READING_STATE_UNAVAILABLE"},
	} {
		for reason, invalid := range map[string]string{
			"future_format": `{"formatVersion":9000,"` + record.collection + `":[]}`, "invalid_content": record.invalid, "malformed_json": `{`,
		} {
			t.Run(record.file+"/"+reason, func(t *testing.T) {
				f := newReadingFixture(t)
				path := filepath.Join(f.data.Path(), record.file)
				if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
					t.Fatal(err)
				}
				before := snapshotDirs(t, f.data.Path())
				health := func(context.Context) service.Health {
					return service.ClassifySchema(service.MigrationState{Applied: true, Version: migrations.LatestVersion}, migrations.LatestVersion)
				}
				client := f.client(t, health, nil, nil)
				requireErrorCode(t, client(http.MethodGet, "/api/"+record.collection, nil, 409), record.code)
				if record.collection == "workspaces" {
					requireErrorCode(t, client(http.MethodPost, "/api/workspaces", f.registration(f.sibling), 409), record.code)
				} else {
					requireErrorCode(t, client(http.MethodPost, "/api/recents/opened", service.ReadingUpdate{ReadingReference: f.ref}, 409), record.code)
					requireErrorCode(t, client(http.MethodPut, "/api/recents/position", service.ReadingUpdate{ReadingReference: f.ref, Position: &f.position}, 409), record.code)
				}
				if !reflect.DeepEqual(snapshotDirs(t, f.data.Path()), before) {
					t.Fatal("read or rejected write rewrote invalid application data")
				}
			})
		}
	}
}
