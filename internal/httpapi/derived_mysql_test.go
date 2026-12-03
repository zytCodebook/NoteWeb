package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devknowledge/internal/appdata"
	"devknowledge/internal/fsroot"
	"devknowledge/internal/indexstore"
	"devknowledge/internal/notemeta"
	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"
	"devknowledge/migrations"
	"github.com/gin-gonic/gin"
	mysql "github.com/go-sql-driver/mysql"
)

func TestDerivedSearchMySQL(t *testing.T) {
	if testing.Short() || (runtime.GOOS != "windows" && runtime.GOOS != "linux") {
		t.Skip("requires MySQL and rooted workspace support")
	}
	dsn := os.Getenv("DEVKNOWLEDGE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("DEVKNOWLEDGE_TEST_MYSQL_DSN not set")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || (cfg.DBName != "" && cfg.DBName != "dk_verify") {
		t.Fatal("provide an isolated verification DSN")
	}
	cfg.DBName = ""
	cfg.Timeout = 3 * time.Second
	cfg.ReadTimeout = 5 * time.Second
	cfg.WriteTimeout = 5 * time.Second
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal("cannot open verification DB")
	}
	t.Cleanup(func() { _ = admin.Close() })
	var version string
	if err := admin.QueryRowContext(t.Context(), "SELECT VERSION()").Scan(&version); err != nil || (!strings.HasPrefix(version, "8.0.") && !strings.HasPrefix(version, "8.4.")) {
		t.Fatal("requires MySQL 8.0 or 8.4")
	}
	t.Logf("MySQL fixture version %s", version)
	schemaDSN := scratchSchema(t, admin, cfg)
	upgradeFromV3(t, schemaDSN)
	store, err := indexstore.Open(schemaDSN)
	if err != nil {
		t.Fatal("cannot open isolated index store")
	}
	defer store.Close()
	schema, err := sql.Open("mysql", schemaDSN)
	if err != nil {
		t.Fatal("cannot open isolated database")
	}
	defer schema.Close()
	ctx := t.Context()
	const plain = "# Quiet heading\nneutral body\n"
	files := map[string]string{
		"FileNeedle.md": "---\ntitle: Unrelated\ntags: [common]\n---\n" + plain,
		"Title.md":      "---\ntitle: TitleNeedle\ntags: [common]\n---\n" + plain,
		"Body.md":       "---\ntitle: Journal\ntags: [common, Words]\n---\n# Plain\n\n深海调度中Go and bodyneedle %_\n[Open](Title.md)\n",
		"Tag.md":        "---\ntitle: Tagged\ntags: [TagNeedle, common]\n---\n" + plain,
		"Oversized.md":  "---\ntitle: " + strings.Repeat("题", 515) + "\nnote_id: " + strings.Repeat("x", 27) + "\ntags: [valid, " + strings.Repeat("x", 129) + "]\n---\n[bad](../Other.md)\nkept text",
	}
	for i := range 26 {
		files[fmt.Sprintf("Page%d.md", i)] = "---\ntitle: Pagination\n---\npagecanary"
	}
	base := t.TempDir()
	firstRoot := writeDerivedNotes(t, base, "first", files)
	writeDerivedNotes(t, firstRoot, "project", map[string]string{"Included.md": "# projectcanary"})
	writeDerivedNotes(t, firstRoot, "project-other", map[string]string{"Excluded.md": "# projectcanary"})
	secondRoot := writeDerivedNotes(t, base, "second", map[string]string{"Secret.md": "---\ntags: [secrettag]\n---\n# secretbody"})
	data, err := appdata.Open(filepath.Join(base, "private"))
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	var down, unconfirmed atomic.Bool
	health := func(ctx context.Context) service.Health {
		if down.Load() {
			return service.DatabaseDown()
		}
		return store.Health(ctx)
	}
	codec := pathkey.ByteExact()
	probe := func(_ context.Context, r fsroot.Registration) (pathkey.Codec, []string, error) {
		if unconfirmed.Load() && r.Path == secondRoot {
			return pathkey.Codec{}, nil, fsroot.ErrFoldUnconfirmed
		}
		var paths []string
		pending := []string{""}
		for len(pending) > 0 {
			dir := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			items, err := r.Tree(dir)
			if err != nil {
				return pathkey.Codec{}, nil, err
			}
			for _, item := range items {
				if item.Kind == "markdown" {
					paths = append(paths, item.Path)
				} else {
					pending = append(pending, item.Path)
				}
			}
		}
		return codec, paths, nil
	}
	ws := service.NewDerivedWorkspaces(service.NewIndexedWorkspaces(service.NewWorkspaces(data, health), store, probe), store)
	first, err := ws.Register(ctx, service.RegistrationRequest{RootPath: firstRoot, AccessMode: "read_only"})
	if err != nil {
		t.Fatal(err)
	}
	projectName, dir := "Project scope", "project"
	projectRecord, err := ws.CreateProject(ctx, service.ProjectPatch{Name: &projectName})
	if err != nil {
		t.Fatal(err)
	}
	projectID := projectRecord.ID
	if _, err := ws.BindProject(ctx, projectID, service.BindingUpdate{
		ProjectBinding:   service.ProjectBinding{WorkspaceID: first.ID, Directory: &dir},
		ExpectedRevision: &projectRecord.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	second, err := ws.Register(ctx, service.RegistrationRequest{RootPath: secondRoot, AccessMode: "read_only"})
	if err != nil {
		t.Fatal(err)
	}
	oldTime, err := os.Stat(filepath.Join(firstRoot, "Oversized.md"))
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := ws.Reindex(ctx, "")
	if err != nil {
		t.Fatalf("initial rebuild: %v", err)
	}
	if len(rebuilt) != 2 || rebuilt[0].Notes != len(files)+2 || rebuilt[0].Generation != 1 || len(rebuilt[0].Diagnostics) < 4 {
		t.Fatalf("missing rebuild diagnostics: %+v", rebuilt)
	}
	noteFile := filepath.Join(firstRoot, "Oversized.md")
	if body, err := os.ReadFile(noteFile); err != nil || string(body) != files["Oversized.md"] {
		t.Fatal("rebuild changed authored bytes")
	}
	if info, err := os.Stat(noteFile); err != nil || !info.ModTime().Equal(oldTime.ModTime()) {
		t.Fatal("rebuild changed mtime")
	}
	gin.SetMode(gin.TestMode)
	engine := NewWithWorkspaces(8080, health, nil, ws)
	client := workspaceClient(t, engine)
	if got := perform(engine, request(http.MethodGet, "/api/search?scope=all&q=needle")); got.Code != 403 {
		t.Fatal("search accepted a request without a session")
	}
	search := func(values url.Values) service.SearchResult {
		t.Helper()
		var result service.SearchResult
		if err := json.Unmarshal(client(http.MethodGet, "/api/search?"+values.Encode(), nil, 200), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	scoped := func(q string) url.Values {
		return url.Values{"q": {q}, "scope": {"workspace"}, "workspaceId": {first.ID}}
	}
	for _, tc := range []struct{ q, path, field string }{
		{"fileneedle", "FileNeedle.md", "filename"}, {"titleneedle", "Title.md", "title"}, {"tagneedle", "Tag.md", "tag"},
		{"bodyneedle", "Body.md", "body"}, {"中", "Body.md", "body"}, {"中Go", "Body.md", "body"}, {"深海", "Body.md", "body"}, {"%_", "Body.md", "body"},
	} {
		hits := search(scoped(tc.q)).Hits
		if len(hits) != 1 || hits[0].RelativePath != tc.path || hits[0].Field != tc.field || len(hits[0].Snippet) == 0 {
			t.Fatalf("%q returned %+v", tc.q, hits)
		}
	}
	var ngram int
	if err := schema.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes WHERE workspace_id=? AND MATCH(title,body_text) AGAINST('深海' IN BOOLEAN MODE)>0`, first.ID).Scan(&ngram); err != nil || ngram != 1 {
		t.Fatalf("ngram index did not match direct query: %v", err)
	}
	filters := scoped("bodyneedle")
	filters["tag"] = []string{"COMMON", "words"}
	if len(search(filters).Hits) != 1 {
		t.Fatal("repeated tags did not filter independently")
	}
	filters["tag"] = []string{"common", "tagneedle"}
	if len(search(filters).Hits) != 0 {
		t.Fatal("independent tag filters widened the keyword match")
	}
	firstPage := search(scoped("pagecanary"))
	page := scoped("pagecanary")
	page.Set("cursor", firstPage.NextCursor)
	secondPage := search(page)
	if len(firstPage.Hits) != 24 || len(secondPage.Hits) != 2 {
		t.Fatal("keyset paging did not return all distinct canonical notes")
	}
	seen := map[string]bool{}
	for _, hit := range append(firstPage.Hits, secondPage.Hits...) {
		if seen[hit.PathKey] {
			t.Fatal("duplicated canonical key")
		}
		seen[hit.PathKey] = true
	}
	requireErrorCode(t, client(http.MethodGet, "/api/search?scope=all&q=needle&projectId=unknown", nil, 403), "E_PROJECT_SCOPE")
	project := search(url.Values{"scope": {"all"}, "q": {"projectcanary"}, "projectId": {projectID}})
	if len(project.Hits) != 1 || project.Hits[0].RelativePath != "project/Included.md" || project.Hits[0].ProjectID != projectID || len(project.Freshness) != 1 {
		t.Fatalf("project scope leaked an out-of-directory hit: %+v", project)
	}
	unconfirmed.Store(true)
	if hit := search(url.Values{"scope": {"all"}, "q": {"secretbody"}}); len(hit.Hits) != 0 || hit.Freshness[1].Reason != service.FoldUnconfirmed {
		t.Fatal("unconfirmed workspace returned content")
	}
	if tags := client(http.MethodGet, "/api/tags", nil, 200); bytes.Contains(tags, []byte("secrettag")) || !bytes.Contains(tags, []byte("tagneedle")) {
		t.Fatal("unauthorized tags leaked or valid tags missing")
	}
	unconfirmed.Store(false)
	verifyDerivedConstraints(t, schema, first.ID, second.ID)
	meta, err := store.Metadata(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondMeta, err := store.Metadata(ctx, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("abort before publication")
	if _, err := store.RebuildNotes(ctx, first.ID, meta, codec, nil, func() error { return injected }); !errors.Is(err, injected) {
		t.Fatalf("failed to exercise roll back: %v", err)
	}
	if got := search(scoped("bodyneedle")); len(got.Hits) != 1 || got.Freshness[0].State != "current" {
		t.Fatal("aborted rebuild discarded old rows")
	}
	if current, _ := store.Metadata(ctx, first.ID); current != meta {
		t.Fatal("aborted rebuild published another generation")
	}
	root, err := fsroot.Resolve(firstRoot)
	if err != nil {
		t.Fatal(err)
	}
	fact, source, mtime, err := root.IndexSnapshot("Body.md")
	if err != nil {
		t.Fatal(err)
	}
	key, hash, err := codec.Key("Body.md")
	if err != nil {
		t.Fatal(err)
	}
	postcommit := service.IndexedNote{IndexedPath: service.IndexedPath{RelativePath: "Body.md", Hash: hash, Bytes: key}, ContentHash: fact.Revision,
		Size: int64(len(source)), Mtime: mtime, Note: notemeta.Parse("Body.md", source)}
	if _, err := store.RebuildNotes(ctx, first.ID, meta, codec, []service.IndexedNote{postcommit}, func() error { return nil }); err != nil {
		t.Fatalf("postcommit fixture: %v", err)
	}
	if got := search(scoped("bodyneedle")); len(got.Hits) != 0 || got.Freshness[0].Reason != service.ProfileMismatch {
		t.Fatal("DB/catalog split advertised stale rows")
	}
	if _, err := ws.Reindex(ctx, first.ID); err != nil {
		t.Fatalf("retry cannot restore catalog/index: %v", err)
	}
	if current, _ := store.Metadata(ctx, second.ID); current != secondMeta {
		t.Fatal("workspace-scoped rebuild changed sibling generation")
	}
	requireErrorCode(t, client(http.MethodGet, "/api/search?"+page.Encode(), nil, 400), "E_SEARCH_INVALID")
	verifyExternalReconciliation(t, ws, derivedSearchFixture{search, scoped, firstRoot, first.ID}, schema, &down)
	if runtime.GOOS == "windows" {
		if err := os.Rename(firstRoot+"-offline", firstRoot); err != nil {
			t.Fatal(err)
		}
		codec = pathkey.POSIXFold() // Synthetic fold profile; production NTFS confirmation remains separate.
		verifyMutationProjectionMySQL(t, service.NewEditorWorkspaces(ws, store), schema, first.ID, firstRoot)
		table := make([]byte, 2*(1<<16))
		for i := range len(table) / 2 {
			binary.LittleEndian.PutUint16(table[2*i:], uint16(i))
		}
		binary.LittleEndian.PutUint16(table[2*'Y':], 'X')
		codec, err = pathkey.NTFSSystem(table)
		if err != nil {
			t.Fatal(err)
		}
		verifySystemTableCollisionMySQL(t, ws, client, schema, first.ID, firstRoot)
	}
}

func verifySystemTableCollisionMySQL(t *testing.T, ws *service.Workspaces, client workspaceRequest, db *sql.DB, id, root string) {
	t.Helper()
	for _, name := range []string{"X.md", "Y.md"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("# "+name), 0600); err != nil {
			t.Fatal(err)
		}
		if name == "X.md" {
			if _, err := ws.Reindex(t.Context(), id); err != nil {
				t.Fatal(err)
			}
		}
	}
	prefix := "/api/workspaces/" + id + "/path-index"
	requireErrorCode(t, client(http.MethodPut, prefix+"?relativePath=Y.md", nil, 409), "E_PATH_KEY_COLLISION")
	requireErrorCode(t, client(http.MethodPost, prefix+"/rebuild", nil, 409), "E_PATH_KEY_COLLISION")
	var count int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM notes WHERE workspace_id=? AND rel_path IN ('X.md','Y.md')", id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("collision changed note projection count: %d, %v", count, err)
	}
	client(http.MethodGet, prefix+"?relativePath=X.md", nil, 200)
	requireErrorCode(t, client(http.MethodGet, prefix+"?relativePath=Y.md", nil, 409), "E_PATH_KEY_COLLISION")
	t.Log("System NTFS alias collision rejected under the MySQL projection lock")
}

func verifyMutationProjectionMySQL(t *testing.T, ws *service.Workspaces, db *sql.DB, id, root string) {
	t.Helper()
	ctx := t.Context()
	if _, err := ws.Reindex(ctx, id); err != nil {
		t.Fatal(err)
	}
	mode := "read_write"
	if _, err := ws.Patch(ctx, id, service.WorkspacePatch{AccessMode: &mode}); err != nil {
		t.Fatal(err)
	}
	const oldName, caseName, finalName = "New.md", "new.md", "Renamed Body.md"
	original, err := os.ReadFile(filepath.Join(root, oldName))
	if err != nil {
		t.Fatal(err)
	}
	row := func(name string) (uint64, error) {
		var pk uint64
		err := db.QueryRowContext(ctx, "SELECT id FROM notes WHERE workspace_id=? AND BINARY rel_path=?", id, name).Scan(&pk)
		return pk, err
	}
	initial, err := row(oldName)
	if err != nil {
		t.Fatal(err)
	}
	revision := fsroot.Revision(original)
	for _, pair := range [][2]string{{oldName, caseName}, {caseName, finalName}} {
		result, err := ws.MutateDocument(ctx, id, service.MutationRequest{RelativePath: pair[0], NewRelativePath: pair[1], ExpectedRevision: revision}, true)
		if err != nil || result.IndexState != "indexed" {
			t.Fatalf("rename projection %+v %v", result, err)
		}
		if pk, err := row(pair[1]); err != nil || pk != initial {
			t.Fatalf("rename lost note identity: %d %v", pk, err)
		}
		if _, err := row(pair[0]); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("old spelling still indexed: %v", err)
		}
	}
	deleted, err := ws.MutateDocument(ctx, id, service.MutationRequest{RelativePath: finalName, ExpectedRevision: revision}, false)
	if err != nil || deleted.IndexState != "indexed" {
		t.Fatalf("delete projection %+v %v", deleted, err)
	}
	if _, err := row(finalName); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted path still indexed: %v", err)
	}
	if item, err := ws.RestoreTrash(ctx, id, deleted.EntryID); err != nil || item.IndexState != "indexed" {
		t.Fatalf("restore projection %+v %v", item, err)
	}
	if _, err := row(finalName); err != nil {
		t.Fatalf("restored path not indexed: %v", err)
	}
	if restored, err := os.ReadFile(filepath.Join(root, finalName)); err != nil || !bytes.Equal(original, restored) {
		t.Fatalf("restored bytes: %v", err)
	}
	var markers int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM applied_operations WHERE workspace_id=?", id).Scan(&markers); err != nil || markers != 4 {
		t.Fatalf("operation markers = %d: %v", markers, err)
	}
	t.Log("case-only and ordinary rename kept note PK; delete/restore published four mutation markers")
}

func upgradeFromV3(t *testing.T, dsn string) {
	t.Helper()
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid isolated DSN")
	}
	cfg.MultiStatements = true
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal("cannot open migration fixture")
	}
	defer db.Close()
	for _, name := range []string{"000001_create_app_meta.up.sql", "000002_create_workspace_path_index.up.sql", "000003_create_note_reconciliation.up.sql"} {
		body, err := migrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), string(body)); err != nil {
			t.Fatalf("prepare v3 fixture: %v", err)
		}
	}
	if _, err := db.ExecContext(t.Context(), "CREATE TABLE schema_migrations(version BIGINT NOT NULL PRIMARY KEY, dirty BOOLEAN NOT NULL); INSERT INTO schema_migrations VALUES(3,FALSE)"); err != nil {
		t.Fatal("cannot record v3 migration state")
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO notes(workspace_id,path_key_hash,rel_path,filename,title,body_text,content_hash,size_bytes,indexed_at)
		VALUES('01ZZZZZZZZZZZZZZZZZZZZZZZZ',UNHEX(REPEAT('12',32)),'Before.md','Before.md','Before','legacy content',REPEAT('a',64),14,UTC_TIMESTAMP(6))`); err != nil {
		t.Fatal(err)
	}
	migrateCLI(t, buildBinary(t), dsn, "up", true)
	var body string
	if err := db.QueryRowContext(t.Context(), "SELECT body_text FROM notes WHERE rel_path='Before.md'").Scan(&body); err != nil || body != "legacy content" {
		t.Fatal("migration discarded the v3 note projection")
	}
}

func writeDerivedNotes(t *testing.T, base, label string, files map[string]string) string {
	t.Helper()
	root := filepath.Join(base, label)
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func verifyDerivedConstraints(t *testing.T, db *sql.DB, first, second string) {
	t.Helper()
	ctx := t.Context()
	var note, tag uint64
	if err := db.QueryRowContext(ctx, "SELECT id FROM notes WHERE workspace_id=? AND rel_path='Title.md'", first).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT id FROM tags WHERE workspace_id=? AND name='secrettag'", second).Scan(&tag); err != nil {
		t.Fatal(err)
	}
	var driverError *mysql.MySQLError
	if _, err := db.ExecContext(ctx, "INSERT INTO note_tags VALUES(?,?,?)", first, note, tag); !errors.As(err, &driverError) || driverError.Number != 1452 {
		t.Fatal("cross-workspace FK was accepted")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM notes WHERE id=?", note); !errors.As(err, &driverError) || driverError.Number != 1451 {
		t.Fatal("foreign key delete did not restrict")
	}
	var target uint64
	if err := db.QueryRowContext(ctx, "SELECT target_note_pk FROM links WHERE workspace_id=? AND target_text='Title.md'", first).Scan(&target); err != nil || target != note {
		t.Fatal("local link did not resolve to its workspace note")
	}
}

type derivedSearchFixture struct {
	search   func(url.Values) service.SearchResult
	scoped   func(string) url.Values
	root, id string
}

func verifyExternalReconciliation(t *testing.T, ws *service.Workspaces, f derivedSearchFixture, db *sql.DB, down *atomic.Bool) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); ws.RunReconciliation(ctx, 500*time.Millisecond, 35*time.Millisecond) }()
	defer func() { stop(); <-done }()
	await := func(state string, check func() bool) {
		t.Helper()
		deadline := time.Now().Add(12 * time.Second)
		for time.Now().Before(deadline) {
			if check() {
				return
			}
			time.Sleep(80 * time.Millisecond)
		}
		t.Fatalf("reconciliation did not reach %s", state)
	}
	file := filepath.Join(f.root, "Body.md")
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(body, []byte("bodyneedle"), []byte("bodyupdate"), 1)
	if len(body) != len(changed) {
		t.Fatal("must exercise same-size external modification")
	}
	if err := os.WriteFile(file, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	await("same-size same-mtime change", func() bool { return len(f.search(f.scoped("bodyupdate")).Hits) == 1 })
	if len(f.search(f.scoped("bodyneedle")).Hits) != 0 {
		t.Fatal("stale snippet exposed")
	}
	if err := os.Rename(file, filepath.Join(f.root, "Renamed.md")); err != nil {
		t.Fatal(err)
	}
	await("external rename", func() bool {
		rows := f.search(f.scoped("bodyupdate")).Hits
		return len(rows) == 1 && rows[0].RelativePath == "Renamed.md"
	})
	if got, err := os.ReadFile(filepath.Join(f.root, "Renamed.md")); err != nil || !bytes.Equal(changed, got) {
		t.Fatal("rename reconciliation modified Markdown")
	}
	if err := os.Remove(filepath.Join(f.root, "Renamed.md")); err != nil {
		t.Fatal(err)
	}
	await("external deletion in MySQL", func() bool {
		var count int
		return db.QueryRowContext(ctx, "SELECT COUNT(*) FROM notes WHERE workspace_id=? AND rel_path='Renamed.md'", f.id).Scan(&count) == nil && count == 0
	})
	down.Store(true)
	if err := os.WriteFile(filepath.Join(f.root, "New.md"), []byte("# Externalqueue"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := f.search(f.scoped("externalqueue")); len(got.Hits) != 0 || got.Freshness[0].Reason != "db_unavailable" {
		t.Fatal("database outage did not suspend search")
	}
	down.Store(false)
	await("automatic retry after database recovery", func() bool { return len(f.search(f.scoped("externalqueue")).Hits) == 1 })
	// The watcher and its active scan can hold Windows directory handles.
	// Quiesce them before simulating removal of the physical workspace root.
	stop()
	<-done
	if err := os.Rename(f.root, f.root+"-offline"); err != nil {
		t.Fatal(err)
	}
	if got := f.search(f.scoped("externalqueue")); len(got.Hits) != 0 || got.Freshness[0].Reason != "workspace_unavailable" {
		t.Fatal("offline workspace returned a hit")
	}
	var remains int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM notes WHERE workspace_id=? AND rel_path='New.md'", f.id).Scan(&remains); err != nil || remains != 1 {
		t.Fatalf("unavailable workspace index row count=%d: %v", remains, err)
	}
}
