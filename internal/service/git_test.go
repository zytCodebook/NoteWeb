package service

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"devknowledge/internal/fsroot"
)

func writeGitFixture(t *testing.T, root, name string, contents []byte) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, contents, 0600); err != nil {
		t.Fatal(err)
	}
}

func initGitFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{".git/objects/info", ".git/objects/pack", ".git/refs/heads", "child"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(name)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeGitFixture(t, root, ".git/HEAD", []byte("ref: refs/heads/main\n"))
	writeGitFixture(t, root, ".git/config", []byte("[core]\n\trepositoryformatversion = 0\n\tbare = false\n\tfilemode = false\n\tfsmonitor = missing-must-not-run\n"))
	writeGitFixture(t, root, "child/Note.md", []byte("# Child\n"))
	writeGitFixture(t, root, "with space.md", []byte("# Untracked\n"))
	if runtime.GOOS != "windows" {
		writeGitFixture(t, root, "with\nline.md", []byte("# Untracked\n"))
	}
	return root
}

func addGitObject(t *testing.T, root, kind string, payload []byte) [20]byte {
	t.Helper()
	raw := append([]byte(fmt.Sprintf("%s %d\x00", kind, len(payload))), payload...)
	sum := sha1.Sum(raw)
	hash := hex.EncodeToString(sum[:])
	var compressed bytes.Buffer
	w := zlib.NewWriter(&compressed)
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, root, ".git/objects/"+hash[:2]+"/"+hash[2:], compressed.Bytes())
	return sum
}

func populateGitHistory(t *testing.T, root string) (string, string) {
	t.Helper()
	const tracked = "tracked note.md"
	blob := addGitObject(t, root, "blob", []byte("# Tracked\n"))
	staged := addGitObject(t, root, "blob", []byte("# Staged\n"))
	tree := addGitObject(t, root, "tree", append([]byte("100644 "+tracked+"\x00"), blob[:]...))
	const who = "Fixture Author <fixture@example.invalid> 1735689600 +0000"
	first := addGitObject(t, root, "commit", []byte(fmt.Sprintf("tree %x\nauthor %s\ncommitter %s\n\nFirst fixture\n", tree, who, who)))
	next := addGitObject(t, root, "commit", []byte(fmt.Sprintf("tree %x\nparent %x\nauthor %s\ncommitter %s\n\nSecond fixture\n", tree, first, who, who)))
	writeGitFixture(t, root, ".git/refs/heads/main", []byte(fmt.Sprintf("%x\n", next)))
	// A synthetic v2 index exercises index refresh and preserves the explicit
	// staged state. Fixture construction needs no repository-mutating commands.
	var header [12]byte
	copy(header[:], "DIRC")
	binary.BigEndian.PutUint32(header[4:], 2)
	binary.BigEndian.PutUint32(header[8:], 1)
	entry := make([]byte, (62+len(tracked)+1+7)&^7)
	binary.BigEndian.PutUint32(entry[24:], 0100644)
	copy(entry[40:], staged[:])
	binary.BigEndian.PutUint16(entry[60:], uint16(len(tracked)))
	copy(entry[62:], tracked)
	index := append(header[:], entry...)
	check := sha1.Sum(index)
	writeGitFixture(t, root, ".git/index", append(index, check[:]...))
	writeGitFixture(t, root, tracked, []byte("# Unstaged as well\n"))
	return fmt.Sprintf("%x", first), fmt.Sprintf("%x", next)
}

func gitFixtureSnapshot(t *testing.T, root string) map[string]struct {
	Sum      [32]byte
	Modified time.Time
} {
	t.Helper()
	type stamp = struct {
		Sum      [32]byte
		Modified time.Time
	}
	result := map[string]stamp{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		hash := sha256.New()
		if _, err := io.Copy(hash, file); err != nil {
			return err
		}
		result[path] = stamp{[32]byte(hash.Sum(nil)), info.ModTime()}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func resolveGitFixture(t *testing.T, path string) fsroot.Registration {
	t.Helper()
	root, err := fsroot.Resolve(path)
	if err != nil {
		t.Skipf("workspace platform unavailable: %v", err)
	}
	return root
}

func TestGitReadOnlyFixture(t *testing.T) {
	exe := trustedGit()
	if exe == "" {
		t.Skip("trusted Git installation missing")
	}
	ctx := t.Context()
	path := initGitFixture(t)
	root := resolveGitFixture(t, path)
	status := gitView(ctx, root, exe, false, 0, 0)
	log := gitView(ctx, root, exe, true, 0, 10)
	if !status.Available || !status.Unborn || status.Entries == nil || !log.Available || log.Commits == nil || len(*log.Commits) != 0 {
		t.Fatalf("unborn status=%+v log=%+v", status, log)
	}
	first, second := populateGitHistory(t, path)
	before := gitFixtureSnapshot(t, path)
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_CONFIG_GLOBAL", "GIT_ASKPASS", "SSH_ASKPASS"} {
		t.Setenv(key, filepath.Join(path, "child"))
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.bare")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	status = gitView(ctx, root, exe, false, 0, 0)
	if !status.Available || status.Branch != "main" || status.Unborn {
		t.Fatalf("real status: %+v", status)
	}
	find := map[string]string{}
	for _, item := range *status.Entries {
		find[item.Path] = item.Status
	}
	if find["tracked note.md"] != "MM" || find["with space.md"] != "??" || (runtime.GOOS != "windows" && find["with\nline.md"] != "??") {
		t.Fatalf("unexpected path/status: %+v", find)
	}
	log = gitView(ctx, root, exe, true, 0, 1)
	if !log.Available || log.Next == nil || *log.Next != 1 || len(*log.Commits) != 1 || (*log.Commits)[0].ID != second {
		t.Fatalf("history page one: %+v", log)
	}
	log = gitView(ctx, root, exe, true, 1, 1)
	if !log.Available || log.Next != nil || len(*log.Commits) != 1 || (*log.Commits)[0] != (GitCommit{first, "First fixture", "Fixture Author", "2025-01-01T00:00:00Z"}) {
		if log.Commits != nil {
			t.Fatalf("history page two: %+v", *log.Commits)
		}
		t.Fatalf("history page two unavailable: %+v", log)
	}
	if !reflect.DeepEqual(before, gitFixtureSnapshot(t, path)) {
		t.Fatal("the Git integration modified a worktree or metadata file")
	}
	if got := gitView(ctx, resolveGitFixture(t, filepath.Join(path, "child")), exe, false, 0, 0); got.Reason != "not_worktree_root" {
		t.Fatalf("registered child must not read sibling changes: %+v", got)
	}
	if got := gitView(ctx, root, "", false, 0, 0); got.Reason != "git_missing" {
		t.Fatalf("missing executable: %+v", got)
	}
	expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	if got := gitView(expired, root, exe, false, 0, 0); got.Reason != "git_timeout" {
		t.Fatalf("deadline: %+v", got)
	}
}

func TestGitRejectsRepositoryRedirectsAndUnsafeConfig(t *testing.T) {
	for _, tc := range []struct{ path, reason string }{
		{"external-git-file", "git_metadata_external"}, {".git/commondir", "git_linked_worktree"},
		{".git/objects/info/alternates", "git_external_objects"}, {".git/objects/info/http-alternates", "git_external_objects"},
		{".git/config.worktree", "unsupported_repository_layout"}, {".git/config", "unsupported_repository_layout"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			root := initGitFixture(t)
			if tc.path == "external-git-file" {
				root = t.TempDir()
				writeGitFixture(t, root, ".git", []byte("gitdir: ../external/.git\n"))
			} else {
				writeGitFixture(t, root, tc.path, []byte("[filter \"external\"]\n\tclean = external-program\n"))
			}
			// A sentinel executable would return git_command_failed if preflight
			// leaked through to process execution.
			if got := gitView(t.Context(), resolveGitFixture(t, root), filepath.Join(root, "never-a-git-executable"), false, 0, 0); got.Available || got.Reason != tc.reason {
				t.Fatalf("unsafe repository: %+v", got)
			}
		})
	}
}

func TestGitStatusNULFrames(t *testing.T) {
	const head = "# branch.oid (initial)\x00# branch.head main\x00"
	check := func(name string) error {
		if name == "" || strings.HasPrefix(name, "../") {
			return fs.ErrInvalid
		}
		return nil
	}
	oid := strings.Repeat("a", 40)
	rename := "2 R. N... 100644 100644 100644 " + oid + " " + oid + " R100 "
	_, _, got, err := parseGitStatus([]byte(head+rename+" a space\nline.md\x00old name.md\x00"), check)
	if err != nil || len(got) != 1 || got[0].Path != " a space\nline.md" || got[0].Original != "old name.md" {
		t.Fatalf("framed rename: %+v %v", got, err)
	}
	for _, bad := range []string{"? unterminated", "? ../outside.md\x00", "1 M. N... bogus\x00", rename + "target.md\x00", rename + "target.md\x00../outside.md\x00"} {
		if _, _, _, err := parseGitStatus([]byte(head+bad), check); !errors.Is(err, errGitOutput) {
			t.Fatalf("accepted malformed/ineligible %q", bad)
		}
	}
}
