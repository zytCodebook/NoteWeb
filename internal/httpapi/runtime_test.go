package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devknowledge/internal/appdata"
	"devknowledge/internal/config"
	"devknowledge/internal/indexstore"
	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"
	"devknowledge/migrations"
	"devknowledge/web"

	mysql "github.com/go-sql-driver/mysql"
)

func buildBinary(t *testing.T) string {
	t.Helper()
	name := "devknowledge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", binary, "./cmd/devknowledge")
	cmd.Dir = "../.."
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build verification binary: %v\n%s", err, output)
	}
	return binary
}

func binaryEnv(path, dsn string) []string {
	return append(os.Environ(), "MODE=local", config.ConfigPathEnv+"="+path, config.MySQLDSNEnv+"="+dsn,
		appdata.PathEnv+"="+filepath.Join(filepath.Dir(path), "app-data"))
}

func startBinary(t *testing.T, binary, dsn string) string {
	t.Helper()
	baseURL, _ := startBinaryIn(t, binary, dsn, serveConfig(t, t.TempDir(), "test.toml", 0))
	return baseURL
}

func serveConfig(t *testing.T, dir, name string, port int) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("[server]\nport = "+strconv.Itoa(port)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func startBinaryIn(t *testing.T, binary, dsn, path string) (string, func()) {
	t.Helper()
	dir := filepath.Dir(path)
	cmd := exec.Command(binary, "serve")
	cmd.Env = binaryEnv(path, dsn)
	cmd.Dir = dir
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := sync.OnceFunc(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	t.Cleanup(stop)

	reports := make(chan []byte, 1)
	go func() {
		scanner := bufio.NewScanner(stderr)
		if scanner.Scan() {
			reports <- append([]byte(nil), scanner.Bytes()...)
		}
		close(reports)
		_, _ = io.Copy(io.Discard, stderr)
	}()
	select {
	case line := <-reports:
		var reported struct {
			Port int `json:"port"`
		}
		if json.Unmarshal(line, &reported) != nil || reported.Port == 0 {
			t.Fatal("verification binary did not report a local port")
		}
		if regexp.MustCompile(`(?i)[a-z]:[\\/]|(?:^|\s)/(?:home|tmp|users|mnt)/`).Match(line) ||
			bytes.Contains(line, []byte(dir)) || bytes.Contains(line, []byte(path)) {
			t.Fatal("startup log exposed an absolute path")
		}
		return "http://127.0.0.1:" + strconv.Itoa(reported.Port), stop
	case <-time.After(10 * time.Second):
		t.Fatal("verification binary did not start in time")
		return "", nil
	}
}

func TestWriterProcessExclusion(t *testing.T) {
	verifyWriterProcesses(t, buildBinary(t), unappliedMySQLFixture(t))
}

func verifyWriterProcesses(t *testing.T, binary, dsn string) {
	t.Helper()
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "app-data")
	data, err := appdata.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, publish := range []func([]byte) error{data.PublishCatalog, data.PublishReadingState} {
		if err := publish([]byte(`{"formatVersion":1}`)); err != nil {
			data.Close()
			t.Fatal(err)
		}
	}
	data.Close()
	before := snapshotDirs(t, dataDir)
	first, stop := startBinaryIn(t, binary, dsn, serveConfig(t, dir, "first.toml", 0))
	readHealth(t, first)
	// Reserve a port while the first is bound so its port cannot be reused for the second.
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	second := serveConfig(t, dir, "second.toml", port)
	invoke := func(args ...string) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Dir, cmd.Env = dir, binaryEnv(second, dsn)
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("%v did not finish", args)
		}
		return out, err
	}
	for _, args := range [][]string{{"serve"}, {"migrate", "up"}, {"reindex"}} {
		out, err := invoke(args...)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !bytes.Contains(out, []byte("E_WRITER_BUSY")) {
			t.Fatalf("%v did not fail with E_WRITER_BUSY: %v", args, err)
		}
	}
	out, err := invoke("migrate", "status")
	var status struct {
		Expected int  `json:"expected_version"`
		Applied  *int `json:"applied_version"`
		Dirty    bool `json:"dirty"`
	}
	if err != nil || json.Unmarshal(out, &status) != nil || status.Expected != migrations.LatestVersion || status.Applied != nil || status.Dirty {
		t.Fatalf("migrate status could not inspect an unapplied schema while serve held the lock: %v", err)
	}
	if !reflect.DeepEqual(snapshotDirs(t, dataDir), before) {
		t.Fatal("contending commands changed the application records")
	}
	stop()
	restarted, _ := startBinaryIn(t, binary, dsn, second)
	if restarted != "http://127.0.0.1:"+strconv.Itoa(port) {
		t.Fatal("second server did not bind its configured port")
	}
	readHealth(t, restarted)
}

func TestVersionWithoutConfiguration(t *testing.T) {
	binary := buildBinary(t)
	cmd := exec.CommandContext(t.Context(), binary, "version")
	cmd.Env = binaryEnv(filepath.Join(t.TempDir(), "does-not-exist.toml"), "invalid")
	output, err := cmd.Output()
	var version struct {
		Version       string
		SchemaVersion int
	}
	if err != nil || json.Unmarshal(output, &version) != nil || version.Version == "" || version.SchemaVersion != migrations.LatestVersion {
		t.Fatal("version must print without reading configuration")
	}
}

func httpGet(t *testing.T, url string) (int, string, []byte) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Get(url)
	if err != nil {
		t.Fatal("verification HTTP request failed:", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header.Get("Content-Type"), body
}

func readHealth(t *testing.T, baseURL string) service.Health {
	t.Helper()
	status, contentType, body := httpGet(t, baseURL+"/healthz")
	var health service.Health
	if status != http.StatusOK || !strings.HasPrefix(contentType, "application/json") ||
		json.Unmarshal(body, &health) != nil {
		t.Fatal("health did not return JSON")
	}
	return health
}

func TestEmbeddedAssets(t *testing.T) {
	binary := buildBinary(t)
	baseURL := startBinary(t, binary, "probe@tcp(127.0.0.1:1)/dk_verify")
	status, typ, index := httpGet(t, baseURL+"/")
	if status != http.StatusOK || !strings.HasPrefix(typ, "text/html") ||
		!bytes.Contains(index, []byte(`<div id="app">`)) {
		t.Fatal("binary did not return the embedded application")
	}
	references := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+\.(?:js|css))"`).FindAllSubmatch(index, -1)
	hasScript := false
	for _, entry := range references {
		url := string(entry[1])
		status, typ, got := httpGet(t, baseURL+url)
		if status != http.StatusOK || len(got) == 0 || bytes.Equal(got, index) {
			t.Fatalf("embedded asset missing or served from history fallback: %s", url)
		}
		if strings.HasSuffix(url, ".js") {
			hasScript = true
			if !strings.Contains(typ, "javascript") {
				t.Fatal("incorrect script content type")
			}
		} else if !strings.HasPrefix(typ, "text/css") {
			t.Fatal("incorrect stylesheet content type")
		}
		want, err := os.ReadFile(filepath.Join("..", "..", "web", "dist", filepath.FromSlash(url[1:])))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("embedded asset differs from the build output: %s", url)
		}
	}
	if !hasScript {
		t.Fatal("embedded app has no bundled JavaScript")
	}
	status, _, body := httpGet(t, baseURL+"/assets/does-not-exist.js")
	if status != http.StatusNotFound || bytes.Equal(body, index) {
		t.Fatal("missing asset reached history fallback")
	}
	if health := readHealth(t, baseURL); health.Status != "degraded" || health.DB != "down" {
		t.Fatalf("unreachable DB did not produce F1 degraded health: %+v", health)
	}
}

func TestBundleCredentialScan(t *testing.T) {
	credential := regexp.MustCompile(`(?im)-----BEGIN (?:[A-Z]+ )*PRIVATE KEY-----|(?:gh[pousr]_|github_pat_)[A-Za-z0-9_]{25,}|(?:api[_-]?key|secret[_-]?key|password)\s*[:=]\s*["'][^"'\r\n]{8,}["']`)
	packages := []string{"cmd", "internal", "migrations", "web/src"}
	for _, dir := range packages {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, ent fs.DirEntry, err error) error {
			if err != nil || ent.IsDir() || strings.HasSuffix(path, "_test.go") {
				return err
			}
			body, err := os.ReadFile(path)
			if err == nil && credential.Match(body) {
				t.Errorf("credential-like literal in source file %s", ent.Name())
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := fs.WalkDir(web.Dist, ".", func(path string, ent fs.DirEntry, err error) error {
		if err != nil || ent.IsDir() {
			return err
		}
		body, err := fs.ReadFile(web.Dist, path)
		if err == nil && (credential.Match(body) || bytes.Contains(body, []byte(sessionCookie))) {
			t.Errorf("credential-like literal or session cookie name in built file %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMySQLBootstrap(t *testing.T) {
	if testing.Short() {
		t.Skip("database tests disabled by -short")
	}
	dsn := os.Getenv("DEVKNOWLEDGE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("DEVKNOWLEDGE_TEST_MYSQL_DSN not set")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || (cfg.DBName != "" && cfg.DBName != "dk_verify") {
		t.Fatal("provide a MySQL verification DSN with an empty database or dk_verify")
	}
	cfg.DBName = ""
	cfg.Timeout = 3 * time.Second
	cfg.ReadTimeout = 5 * time.Second
	cfg.WriteTimeout = 5 * time.Second
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal("cannot open the verification MySQL connection")
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var version, currentUser string
	if err := admin.QueryRowContext(ctx, "SELECT VERSION(), CURRENT_USER()").Scan(&version, &currentUser); err != nil {
		t.Fatal("configured verification MySQL is unreachable or verification authentication failed")
	}
	if !strings.HasPrefix(version, "8.4.") || !strings.HasPrefix(currentUser, cfg.User+"@") {
		t.Fatal("verification requires MySQL 8.4 and the intended MySQL user")
	}

	binary := buildBinary(t)
	for _, migrated := range []bool{false, true} {
		name := "F2_unapplied"
		if migrated {
			name = "F3_fresh_schema"
		}
		t.Run(name, func(t *testing.T) {
			schemaDSN := scratchSchema(t, admin, cfg)
			if migrated {
				migrateCLI(t, binary, schemaDSN, "up", true)
				migrateCLI(t, binary, schemaDSN, "status", true)
			} else {
				migrateCLI(t, binary, schemaDSN, "status", false)
			}

			health := readHealth(t, startBinary(t, binary, schemaDSN))
			if migrated {
				if health.Status != "ok" || health.DB != "up" || health.Schema != "current" {
					t.Fatalf("freshly migrated database did not become healthy: %+v", health)
				}
				t.Run("path_index_transactions", func(t *testing.T) { verifyPathIndexTransactions(t, schemaDSN) })
				t.Run("note_reconciliation", func(t *testing.T) { verifyNoteReconciliation(t, admin, schemaDSN) })
				for _, tc := range pendingSchemas[1:] {
					t.Run(tc.reason, func(t *testing.T) {
						verifyMySQLPendingSchema(t, admin, schemaDSN, tc)
					})
				}
				return
			}
			if health.Status != "degraded" || health.DB != "up" || health.Schema != "pending" ||
				len(health.Reasons) != 1 || health.Reasons[0] != "schema_unapplied" {
				t.Fatalf("unapplied database did not degrade as expected: %+v", health)
			}
			t.Run("writer_exclusion", func(t *testing.T) { verifyWriterProcesses(t, binary, schemaDSN) })
			t.Run("schema_unapplied", func(t *testing.T) {
				verifyMySQLPendingSchema(t, admin, schemaDSN, pendingSchemas[0])
			})
			rows, err := admin.QueryContext(t.Context(), "SHOW TABLES FROM dk_verify")
			if err != nil {
				t.Fatal("cannot inspect the isolated verification schema")
			}
			defer rows.Close()
			if rows.Next() || rows.Err() != nil {
				t.Fatal("startup or migrate status changed the previously empty schema")
			}
		})
	}
}

func verifyNoteReconciliation(t *testing.T, admin *sql.DB, dsn string) {
	t.Helper()
	store, err := indexstore.Open(dsn)
	if err != nil {
		t.Fatal("cannot open isolated reconciliation database")
	}
	defer store.Close()
	const workspace = "01BBBBBBBBBBBBBBBBBBBBBBBB"
	const operation = "01CCCCCCCCCCCCCCCCCCCCCCCC"
	codec := pathkey.ByteExact()
	key, hash, err := codec.Key("Note.md")
	if err != nil {
		t.Fatal(err)
	}
	row := service.IndexedPath{RelativePath: "Note.md", Hash: hash, Bytes: key}
	metadata, err := store.RebuildPaths(t.Context(), workspace, service.IndexMetadata{}, codec, []service.IndexedPath{row}, func() error { return nil })
	if err != nil {
		t.Fatal("cannot initialize canonical path projection")
	}
	collision := row
	collision.RelativePath = "Different.md"
	collision.Bytes, _, err = codec.Key(collision.RelativePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyNote(t.Context(), operation, workspace, metadata, codec, collision, []byte("collision")); !errors.Is(err, pathkey.ErrCollision) {
		t.Fatal("collision did not abort the note transaction")
	}
	var markers int
	markerQuery := "SELECT COUNT(*) FROM dk_verify.applied_operations WHERE operation_id=?"
	if err := admin.QueryRowContext(t.Context(), markerQuery, operation).Scan(&markers); err != nil || markers != 0 {
		t.Fatal("failed operation committed an index marker")
	}
	if err := store.ApplyNote(t.Context(), operation, workspace, metadata, codec, row, []byte("first")); err != nil {
		t.Fatal("cannot apply the recovered note")
	}
	if err := store.ApplyNote(t.Context(), operation, workspace, metadata, codec, row, []byte("retry")); err != nil {
		t.Fatal("duplicate operation was not idempotent")
	}
	var body string
	if err := admin.QueryRowContext(t.Context(), "SELECT body_text FROM dk_verify.notes WHERE workspace_id=?", workspace).Scan(&body); err != nil || body != "first" {
		t.Fatal("idempotent retry changed the note projection")
	}
	if err := admin.QueryRowContext(t.Context(), markerQuery, operation).Scan(&markers); err != nil || markers != 1 {
		t.Fatal("reconciliation did not commit exactly one index marker")
	}
}

func verifyMySQLPendingSchema(t *testing.T, admin *sql.DB, dsn string, tc pendingSchemaCase) {
	t.Helper()
	if tc.state.Applied {
		const setState = "UPDATE dk_verify.schema_migrations SET version = ?, dirty = ?"
		if _, err := admin.ExecContext(t.Context(), setState, tc.state.Version, tc.state.Dirty); err != nil {
			t.Fatal("cannot seed isolated migration metadata")
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := admin.ExecContext(ctx, setState, migrations.LatestVersion, false); err != nil {
				t.Error("cannot restore isolated migration metadata")
			}
		})
	}
	store, err := indexstore.Open(dsn)
	if err != nil {
		t.Fatal("cannot open isolated database")
	}
	defer store.Close()
	verifyPendingSchemaReader(t, tc, store.Health, store)
	if state, err := store.Schema(t.Context()); err != nil || state != tc.state {
		t.Fatal("application requests modified the migration metadata")
	}
}

func verifyPathIndexTransactions(t *testing.T, dsn string) {
	t.Helper()
	store, err := indexstore.Open(dsn)
	if err != nil {
		t.Fatal("cannot open path index fixture")
	}
	defer store.Close()
	ctx := t.Context()
	const id = "01AAAAAAAAAAAAAAAAAAAAAAAA"
	codec := pathkey.POSIXFold()
	row := func(path string) service.IndexedPath {
		t.Helper()
		data, hash, err := codec.Key(path)
		if err != nil {
			t.Fatal(err)
		}
		return service.IndexedPath{RelativePath: path, Hash: hash, Bytes: data}
	}
	original := row("Note.md")
	first, err := store.RebuildPaths(ctx, id, service.IndexMetadata{}, codec, []service.IndexedPath{original}, func() error { return nil })
	if err != nil || first.Generation != 1 || first.Version != codec.Version() {
		t.Fatal("initial transaction did not publish the expected metadata")
	}
	collision := row("Different.md")
	collision.Hash = original.Hash
	if err := store.PutPath(ctx, id, first, codec, collision); !errors.Is(err, pathkey.ErrCollision) {
		t.Fatal("unique key collision did not preserve the existing row")
	}
	renamed := row("note.md")
	if err := store.PutPath(ctx, id, first, codec, renamed); err != nil {
		t.Fatal("equivalent case rename failed")
	}
	injected := errors.New("test transaction abort")
	if _, err := store.RebuildPaths(ctx, id, first, codec, nil, func() error { return injected }); !errors.Is(err, injected) {
		t.Fatal("could not abort a staged rebuild")
	}
	actual, err := store.Metadata(ctx, id)
	if err != nil || actual != first {
		t.Fatal("aborted transaction changed metadata")
	}
	current, err := store.LookupPath(ctx, id, first, original.Hash)
	if err != nil || current != "note.md" {
		t.Fatal("aborted transaction changed a path")
	}
	second, err := store.RebuildPaths(ctx, id, first, codec, []service.IndexedPath{row("Replacement.md")}, func() error { return nil })
	if err != nil || second.Generation != 2 || second.Version != codec.Version() {
		t.Fatal("rebuild did not publish the new generation")
	}
	if _, err := store.LookupPath(ctx, id, first, original.Hash); !errors.Is(err, service.ErrPathKey) {
		t.Fatal("previous generation remained usable")
	}
	if _, err := store.LookupPath(ctx, id, second, original.Hash); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("old path survived replacement")
	}
}

func scratchSchema(t *testing.T, admin *sql.DB, cfg *mysql.Config) string {
	t.Helper()
	_, err := admin.ExecContext(t.Context(), "CREATE DATABASE dk_verify CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci")
	if err != nil {
		t.Fatal("cannot create dk_verify; confirm it is absent and the verification grant permits creation")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP DATABASE dk_verify"); err != nil {
			t.Error("cannot clean up the dk_verify schema created by this test")
		}
	})
	var charset, collation string
	if err := admin.QueryRowContext(t.Context(), "SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = 'dk_verify'").Scan(&charset, &collation); err != nil || charset != "utf8mb4" || collation != "utf8mb4_0900_ai_ci" {
		t.Fatal("scratch database does not have the approved character set and collation")
	}
	next := cfg.Clone()
	next.DBName = "dk_verify"
	return next.FormatDSN()
}

func migrateCLI(t *testing.T, binary, dsn, action string, migrated bool) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binary, "migrate", action)
	cmd.Dir = t.TempDir()
	cmd.Env = append(binaryEnv("", dsn), "DEVKNOWLEDGE_APP_DATA="+filepath.Join(cmd.Dir, "app-data"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("migrate %s failed; check the verification MySQL migration grant", action)
	}
	var status struct {
		Expected int  `json:"expected_version"`
		Applied  *int `json:"applied_version"`
		Dirty    bool `json:"dirty"`
	}
	if json.Unmarshal(out, &status) != nil || status.Expected != migrations.LatestVersion ||
		status.Dirty || (status.Applied != nil) != migrated ||
		(migrated && *status.Applied != status.Expected) {
		t.Fatalf("migrate %s returned unexpected migration state", action)
	}
}
