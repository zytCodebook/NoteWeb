//go:build p1aprobes && (windows || linux)

// These tests evaluate candidate primitives before the P1-A runtime uses them.
package probes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode"

	"devknowledge/internal/appdata"
	"devknowledge/internal/httpapi"
	"devknowledge/internal/service"
	"github.com/gin-gonic/gin"
)

func require(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func workspaceGateway(t *testing.T, root string) func(string, int, string) []byte {
	t.Helper()
	data, err := appdata.Open(filepath.Join(t.TempDir(), "data"))
	require(t, err)
	t.Cleanup(data.Close)
	health := func(context.Context) service.Health { return service.Health{Status: "ok", DB: "up", Schema: "current"} }
	gin.SetMode(gin.TestMode)
	server := httpapi.NewWithWorkspaces(8080, health, nil, service.NewWorkspaces(data, health))
	const origin = "http://127.0.0.1:8080"
	session := httptest.NewRecorder()
	server.ServeHTTP(session, httptest.NewRequest(http.MethodGet, origin+"/api/session", nil))
	var token struct{ CSRF string }
	require(t, json.Unmarshal(session.Body.Bytes(), &token))
	if session.Code != http.StatusOK || token.CSRF == "" {
		t.Fatal("workspace gateway could not create a local session")
	}
	body, err := json.Marshal(service.RegistrationRequest{RootPath: root, AccessMode: "read_only"})
	require(t, err)
	request := httptest.NewRequest(http.MethodPost, origin+"/api/workspaces", bytes.NewReader(body))
	request.Header.Set("Origin", origin)
	request.Header.Set("X-DevKnowledge-CSRF", token.CSRF)
	for _, cookie := range session.Result().Cookies() {
		request.AddCookie(cookie)
	}
	registration := httptest.NewRecorder()
	server.ServeHTTP(registration, request)
	if registration.Code != http.StatusCreated {
		t.Fatalf("workspace registration returned %d: %s", registration.Code, registration.Body)
	}
	var workspace service.Workspace
	require(t, json.Unmarshal(registration.Body.Bytes(), &workspace))
	return func(path string, status int, code string) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, origin+"/api/workspaces/"+workspace.ID+path, nil)
		for _, cookie := range session.Result().Cookies() {
			req.AddCookie(cookie)
		}
		resp := httptest.NewRecorder()
		server.ServeHTTP(resp, req)
		if resp.Code != status || (code != "" && !strings.Contains(resp.Body.String(), `"code":"`+code+`"`)) {
			t.Fatalf("%s returned %d, expected %d %s: %s", path, resp.Code, status, code, resp.Body)
		}
		return resp.Body.Bytes()
	}
}

func TestWorkspaceBoundary(t *testing.T) {
	base := t.TempDir()
	rootPath := filepath.Join(base, "workspace")
	sibling := filepath.Join(base, "sibling")
	nested := filepath.Join(rootPath, "nested")
	for _, dir := range []string{rootPath, sibling, nested} {
		require(t, os.Mkdir(dir, 0700))
	}
	require(t, os.WriteFile(filepath.Join(nested, "inside.md"), []byte("inside"), 0600))
	require(t, os.WriteFile(filepath.Join(sibling, "outside.md"), []byte("outside"), 0600))
	root, err := os.OpenRoot(rootPath)
	require(t, err)
	defer root.Close()
	data, err := root.ReadFile("nested/inside.md")
	require(t, err)
	if string(data) != "inside" {
		t.Fatal("unexpected in-root bytes")
	}
	if _, err := root.ReadFile("../sibling/outside.md"); err == nil {
		t.Fatal("out-of-root path opened")
	}
	rootInfo, err := root.Stat(".")
	require(t, err)
	for _, fixture := range []struct {
		name string
		path string
		want bool
	}{{"duplicate", rootPath, true}, {"nested", nested, true}, {"sibling", sibling, false}} {
		t.Run(fixture.name, func(t *testing.T) {
			for dir := fixture.path; ; dir = filepath.Dir(dir) {
				info, err := os.Stat(dir)
				require(t, err)
				if os.SameFile(rootInfo, info) {
					if !fixture.want {
						t.Fatal("sibling matched root identity")
					}
					return
				}
				if dir == filepath.Dir(dir) {
					if fixture.want {
						t.Fatal("missing ancestor identity")
					}
					return
				}
			}
		})
	}
	probeBoundary(t, root, rootPath, sibling)
}

func TestPathFoldOnFixtureVolume(t *testing.T) {
	t.Logf("%s %s, Unicode %s", runtime.Version(), runtime.GOOS, unicode.Version)
	version := "bytes-v1"
	fold := func(name string) string { return name }
	if runtime.GOOS == "windows" {
		version = "go-upper-" + unicode.Version
		fold = func(name string) string { return strings.Map(unicode.ToUpper, name) }
	}
	for _, fixture := range []struct {
		name, original, lookup string
		rejectGoUpper          bool
	}{
		{"ascii-case", "Note.md", "note.md", false},
		{"nfc-nfd", "caf\u00e9.md", "cafe\u0301.md", false},
		{"non-ascii-case", "r\u00e9sum\u00e9.md", "R\u00c9SUM\u00c9.MD", false},
		{"no-expansion", "stra\u00dfe.md", "strasse.md", false},
		{"cyrillic-added-mapping", "\u1c80.md", "\u0412.md", true},
		{"supplementary-plane-case", "\U00010428.md", "\U00010400.md", true},
		{"fullwidth-case", "\uff41.md", "\uff21.md", false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			root := t.TempDir()
			original := filepath.Join(root, fixture.original)
			require(t, os.WriteFile(original, []byte("fixture"), 0600))
			info, err := os.Stat(original)
			require(t, err)
			alias, err := os.Stat(filepath.Join(root, fixture.lookup))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			fsEqual := err == nil && os.SameFile(info, alias)
			probeSystemFold(t, fixture.original, fixture.lookup, fsEqual)
			foldEqual := fold(fixture.original) == fold(fixture.lookup)
			if runtime.GOOS == "windows" && fixture.rejectGoUpper {
				if fsEqual || !foldEqual {
					t.Fatalf("expected the observed NTFS collision with %s", version)
				}
				second, err := os.OpenFile(filepath.Join(root, fixture.lookup), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				require(t, err)
				secondInfo, err := second.Stat()
				require(t, second.Close())
				require(t, err)
				if os.SameFile(info, secondInfo) {
					t.Fatal("second entry has the first entry's identity")
				}
				t.Logf("reject %s: %q and %q coexist with distinct file identities and fold to the same bytes", version, fixture.original, fixture.lookup)
				return
			}
			if fsEqual != foldEqual {
				t.Fatalf("volume equality=%t; %s equality=%t for %q and %q", fsEqual, version, foldEqual, fixture.original, fixture.lookup)
			}
			t.Logf("volume and candidate equality=%t", fsEqual)
		})
	}
}

func TestPathKeyVersionFraming(t *testing.T) {
	frame := func(version string) []byte {
		return []byte(strings.Join([]string{"dk.pathkey.v2", "posix-cs", version, "nested", "inside.md", ""}, "\x00"))
	}
	b := frame("bytes-v1")
	if !bytes.Equal(b, []byte("dk.pathkey.v2\x00posix-cs\x00bytes-v1\x00nested\x00inside.md\x00")) {
		t.Fatal("unexpected v2 framing")
	}
	if sha256.Sum256(b) == sha256.Sum256(frame("bytes-v2")) {
		t.Fatal("fold revision did not change key")
	}
}

const writerChild = "DK_P1A_PROBE_WRITER_FILE"

func TestWriterLockChild(t *testing.T) {
	path := os.Getenv(writerChild)
	if path == "" {
		t.Skip("only run by TestWriterExclusion")
	}
	handle, err := openLock(path)
	if err != nil {
		t.Fatalf("writer-lock: %v", err)
	}
	if os.Getenv("DK_P1A_PROBE_HOLD_LOCK") == "1" {
		waitForInterruption(t)
	}
	require(t, handle.Close())
}

func TestWriterExclusion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "writer.lock")
	child := func() *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestWriterLockChild$")
		cmd.Env = append(os.Environ(), writerChild+"="+path)
		return cmd
	}
	holder := child()
	holder.Env = append(holder.Env, "DK_P1A_PROBE_HOLD_LOCK=1")
	startProbeChild(t, holder)
	if out, err := child().CombinedOutput(); err == nil || !bytes.Contains(out, []byte("writer-lock: busy")) {
		t.Fatalf("unexpected second-writer result: %v\n%s", err, out)
	}
	interruptProbe(t, holder)
	if out, err := child().CombinedOutput(); err != nil {
		t.Fatalf("lock was not reacquired: %v\n%s", err, out)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("lock file should survive handle closure")
	}
}

func startProbeChild(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	in, err := cmd.StdinPipe()
	require(t, err)
	t.Cleanup(func() { in.Close() })
	out, err := cmd.StdoutPipe()
	require(t, err)
	require(t, cmd.Start())
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	ready := make([]byte, len("ready\n"))
	_, err = io.ReadFull(out, ready)
	require(t, err)
	if string(ready) != "ready\n" {
		t.Fatal("unexpected child handshake")
	}
}

func waitForInterruption(t *testing.T) {
	t.Helper()
	_, err := fmt.Fprintln(os.Stdout, "ready")
	require(t, err)
	_, err = io.Copy(io.Discard, os.Stdin)
	require(t, err)
}

func interruptProbe(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	require(t, cmd.Process.Kill())
	if err := cmd.Wait(); err == nil {
		t.Fatal("probe child did not exit abnormally")
	}
}

const (
	catalogChild = "DK_P1A_PROBE_CATALOG_DIR"
	oldCatalog   = `{"formatVersion":1,"workspaces":[]}`
	newCatalog   = `{"formatVersion":2,"workspaces":[]}`
)

func stageCatalog(t *testing.T, dir, body string) string {
	t.Helper()
	f, err := os.CreateTemp(dir, "catalog-*.part")
	require(t, err)
	defer f.Close()
	_, err = f.WriteString(body)
	require(t, err)
	require(t, f.Sync())
	require(t, f.Close())
	verifyPrivate(t, f.Name(), false)
	return f.Name()
}

func TestCatalogWriterChild(t *testing.T) {
	dir := os.Getenv(catalogChild)
	if dir == "" {
		t.Skip("only run by TestCatalogPublicationCandidate")
	}
	stage := stageCatalog(t, dir, newCatalog)
	if os.Getenv("DK_P1A_PROBE_REPLACE_CATALOG") == "1" {
		require(t, replaceCatalog(stage, filepath.Join(dir, "catalog.json")))
	}
	waitForInterruption(t)
}

func TestCatalogPublicationCandidate(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "private")
	require(t, makePrivateDir(dir))
	published := filepath.Join(dir, "catalog.json")
	check := func(want string) {
		actual, err := os.ReadFile(published)
		require(t, err)
		if !json.Valid(actual) || string(actual) != want {
			t.Fatal("incorrect published catalog")
		}
		verifyPrivate(t, published, false)
	}
	verifyPrivate(t, dir, true)
	require(t, replaceCatalog(stageCatalog(t, dir, oldCatalog), published))
	check(oldCatalog)
	for _, scenario := range []struct{ replace, want string }{{"0", oldCatalog}, {"1", newCatalog}} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCatalogWriterChild$")
		cmd.Env = append(os.Environ(), catalogChild+"="+dir, "DK_P1A_PROBE_REPLACE_CATALOG="+scenario.replace)
		startProbeChild(t, cmd)
		interruptProbe(t, cmd)
		check(scenario.want)
	}
	if err := replaceCatalog(filepath.Join(dir, "missing.part"), published); err == nil {
		t.Fatal("unexpected success replacing catalog from missing stage")
	}
	check(newCatalog)
	backup, err := os.ReadFile(published)
	require(t, err)
	require(t, os.Remove(published))
	require(t, replaceCatalog(stageCatalog(t, dir, string(backup)), published))
	check(newCatalog)
}
