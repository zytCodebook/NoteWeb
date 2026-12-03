package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"devknowledge/internal/appdata"
	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"

	"github.com/gin-gonic/gin"
)

type memoryPathIndex struct {
	meta             service.IndexMetadata
	rows             map[[32]byte]string
	reads, writes    int
	failBeforeCommit bool
}

func (m *memoryPathIndex) Metadata(context.Context, string) (service.IndexMetadata, error) {
	return m.meta, nil
}

func (m *memoryPathIndex) LookupPath(_ context.Context, _ string, want service.IndexMetadata, hash [32]byte) (string, error) {
	m.reads++
	if m.meta != want {
		return "", service.ErrPathKey
	}
	path, ok := m.rows[hash]
	if !ok {
		return "", fs.ErrNotExist
	}
	return path, nil
}

func (m *memoryPathIndex) PutPath(_ context.Context, _ string, want service.IndexMetadata, codec pathkey.Codec, row service.IndexedPath) error {
	m.writes++
	if m.meta != want {
		return service.ErrPathKey
	}
	if previous, ok := m.rows[row.Hash]; ok {
		if err := row.CheckExisting(codec, previous); err != nil {
			return err
		}
	}
	m.rows[row.Hash] = row.RelativePath
	return nil
}

func TestSystemNTFSCollisionAndSourceSwitchHTTP(t *testing.T) {
	f := newReadingFixture(t)
	system := make([]byte, 2*(1<<16))
	for i := 0; i < len(system)/2; i++ {
		binary.LittleEndian.PutUint16(system[2*i:], uint16(i))
	}
	// The deliberately inaccurate table folds distinct physical names together.
	binary.LittleEndian.PutUint16(system[2*'Y':], 'X')
	codec, err := pathkey.NTFSSystem(system)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"X.md", "Y.md"} {
		if err := os.WriteFile(filepath.Join(f.root, path), []byte("# "+path), 0600); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{"X.md"}
	index := &memoryPathIndex{}
	client := f.client(t, func(context.Context) service.Health {
		return service.Health{Status: "ok", DB: "up", Schema: "current"}
	}, index, func(context.Context, fsroot.Registration) (pathkey.Codec, []string, error) {
		return codec, paths, nil
	})
	base := "/api/workspaces/" + f.id
	rebuild := base + "/path-index/rebuild"
	client(http.MethodPost, rebuild, nil, 204)
	before := index.meta
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		requireErrorCode(t, client(method, base+"/path-index?relativePath=Y.md", nil, 409), "E_PATH_KEY_COLLISION")
	}
	paths = append(paths, "Y.md")
	requireErrorCode(t, client(http.MethodPost, rebuild, nil, 409), "E_PATH_KEY_COLLISION")
	if index.meta != before || len(index.rows) != 1 {
		t.Fatal("collision changed the prior generation")
	}
	for _, path := range paths {
		client(http.MethodGet, base+"/document?relativePath="+path, nil, 200)
	}
	if err := os.Remove(filepath.Join(f.root, "Y.md")); err != nil {
		t.Fatal(err)
	}
	paths = paths[:1]
	codec, err = pathkey.NTFS(system)
	if err != nil {
		t.Fatal(err)
	}
	requireErrorCode(t, client(http.MethodGet, base+"/path-index?relativePath=X.md", nil, 409), "E_PATH_KEY_UNAVAILABLE")
	client(http.MethodPost, rebuild, nil, 204)
	client(http.MethodGet, base+"/path-index?relativePath=X.md", nil, 200)
	if index.meta.Generation != before.Generation+1 || index.meta.Fold == before.Fold {
		t.Fatal("source change did not publish a separate generation")
	}
}

func (m *memoryPathIndex) RebuildPaths(_ context.Context, _ string, local service.IndexMetadata, codec pathkey.Codec, rows []service.IndexedPath, verify func() error) (service.IndexMetadata, error) {
	if err := verify(); err != nil {
		return service.IndexMetadata{}, err
	}
	if m.failBeforeCommit {
		return service.IndexMetadata{}, errors.New("injected transaction failure")
	}
	next := make(map[[32]byte]string)
	for _, row := range rows {
		if previous, ok := next[row.Hash]; ok {
			if err := codec.CheckConflict(previous, row.Bytes); err != nil {
				return service.IndexMetadata{}, err
			}
		}
		next[row.Hash] = row.RelativePath
	}
	m.meta = service.IndexMetadata{Version: codec.Version(), Generation: max(local.Generation, m.meta.Generation) + 1}
	m.rows = next
	return m.meta, nil
}

func TestPathIndexDriftAndRecovery(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("workspace reader fixture needs a supported filesystem")
	}
	base := t.TempDir()
	root := filepath.Join(base, "workspace")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	note := []byte("# Keep original bytes\n")
	noteFile := filepath.Join(root, "Note.md")
	if err := os.WriteFile(noteFile, note, 0600); err != nil {
		t.Fatal(err)
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2ioAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pixel.png"), png, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := appdata.Open(filepath.Join(base, "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(data.Close)

	confirmed := false
	codec := pathkey.ByteExact()
	store := &memoryPathIndex{}
	health := func(context.Context) service.Health { return service.Health{Status: "ok", DB: "up", Schema: "current"} }
	probe := func(context.Context, fsroot.Registration) (pathkey.Codec, []string, error) {
		if !confirmed {
			return pathkey.Codec{}, nil, fsroot.ErrFoldUnconfirmed
		}
		return codec, []string{"Note.md"}, nil
	}
	gin.SetMode(gin.TestMode)
	ws := service.NewIndexedWorkspaces(service.NewWorkspaces(data, health), store, probe)
	client := workspaceClient(t, NewWithWorkspaces(8080, health, nil, ws))
	var registered service.Workspace
	if err := json.Unmarshal(client(http.MethodPost, "/api/workspaces", service.RegistrationRequest{RootPath: root, AccessMode: "read_only"}, 201), &registered); err != nil {
		t.Fatal(err)
	}
	prefix := "/api/workspaces/" + registered.ID
	lookup := prefix + "/path-index?relativePath=Note.md"
	rebuild := prefix + "/path-index/rebuild"
	ref := service.ReadingReference{WorkspaceID: registered.ID, RelativePath: "Note.md"}
	position := &service.ReadingPosition{HeadingID: "original", ScrollOffset: 12}
	client(http.MethodPost, "/api/recents/opened", service.ReadingUpdate{ReadingReference: ref}, 204)
	writePosition := func(ref service.ReadingReference, status int) []byte {
		return client(http.MethodPut, "/api/recents/position", service.ReadingUpdate{ReadingReference: ref, Position: position}, status)
	}
	writePosition(ref, 204)
	reading, err := data.ReadReadingState()
	if err != nil {
		t.Fatal(err)
	}
	verifyKept := func(catalog []byte) {
		t.Helper()
		for _, suffix := range []string{"/tree", "/document?relativePath=Note.md", "/image?notePath=Note.md&relativePath=pixel.png"} {
			client(http.MethodGet, prefix+suffix, nil, 200)
		}
		recents := client(http.MethodGet, "/api/recents", nil, 200)
		if !bytes.Contains(recents, []byte(`"headingId":"original"`)) {
			t.Fatal("reading position disappeared")
		}
		equal := func(actual []byte, err error, want []byte) {
			t.Helper()
			if err != nil || !bytes.Equal(actual, want) {
				t.Fatal("original bytes changed unexpectedly")
			}
		}
		actual, err := data.ReadCatalog()
		equal(actual, err, catalog)
		actual, err = data.ReadReadingState()
		equal(actual, err, reading)
		actual, err = os.ReadFile(noteFile)
		equal(actual, err, note)
	}
	blocked := func(reason string, key string) {
		t.Helper()
		reads, writes := store.reads, store.writes
		if summaries := client(http.MethodGet, "/api/workspaces", nil, 200); !bytes.Contains(summaries, []byte(reason)) {
			t.Fatalf("missing workspace reason: %s", summaries)
		}
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			response := client(method, lookup, nil, 409)
			if !bytes.Contains(response, []byte("E_PATH_KEY_UNAVAILABLE")) {
				t.Fatal("wrong failure code")
			}
		}
		keyed := ref
		keyed.PathKey = &key
		writePosition(keyed, 409)
		if store.reads != reads || store.writes != writes {
			t.Fatal("a disabled index was accessed")
		}
	}
	catalog, err := data.ReadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	blocked(service.FoldUnconfirmed, "old")
	client(http.MethodPost, rebuild, nil, 409)
	verifyKept(catalog)
	confirmed = true
	blocked(service.ProfileMismatch, "old")
	client(http.MethodPost, rebuild, nil, 204)
	var first struct{ PathKey string }
	if err := json.Unmarshal(client(http.MethodGet, lookup, nil, 200), &first); err != nil || first.PathKey == "" {
		t.Fatal("first publication could not be read")
	}
	catalog, err = data.ReadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	firstMeta := store.meta
	confirmed = false
	blocked(service.FoldUnconfirmed, first.PathKey)
	verifyKept(catalog)
	confirmed = true
	store.meta.Fold = "drift"
	blocked(service.ProfileMismatch, first.PathKey)
	verifyKept(catalog)
	store.meta = firstMeta
	store.meta.Profile = pathkey.POSIXCI
	blocked(service.ProfileMismatch, first.PathKey)
	store.meta = firstMeta
	store.meta.Generation++
	blocked(service.ProfileMismatch, first.PathKey)
	store.meta = firstMeta
	codec = pathkey.POSIXFold()
	blocked(service.ProfileMismatch, first.PathKey)
	store.failBeforeCommit = true
	client(http.MethodPost, rebuild, nil, 500)
	if store.meta != firstMeta {
		t.Fatal("injected failure published a generation")
	}
	verifyKept(catalog)
	store.failBeforeCommit = false
	client(http.MethodPost, rebuild, nil, 204)
	var second struct{ PathKey string }
	if err := json.Unmarshal(client(http.MethodPut, lookup, nil, 200), &second); err != nil ||
		second.PathKey == "" || second.PathKey == first.PathKey || store.meta.Generation != firstMeta.Generation+1 {
		t.Fatal("rebuild did not enable a new generation")
	}
	var keyed = ref
	keyed.PathKey = &first.PathKey
	writePosition(keyed, 409)
	keyed.PathKey = &second.PathKey
	writePosition(keyed, 204)
	catalog, err = data.ReadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	verifyKept(catalog)
}
