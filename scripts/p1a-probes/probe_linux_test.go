//go:build p1aprobes

package probes

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func probeSystemFold(*testing.T, string, string, bool) {}

func probeBoundary(t *testing.T, root *os.Root, rootPath, sibling string) {
	t.Helper()
	require(t, os.Symlink(sibling, filepath.Join(rootPath, "linked")))
	if _, err := root.ReadFile("linked/outside.md"); err == nil {
		t.Fatal("out-of-root symlink opened")
	}
	rootDir, err := root.Open(".")
	require(t, err)
	defer rootDir.Close()
	nested, err := root.Open("nested")
	require(t, err)
	defer nested.Close()
	rootMount := mountInfo(t, rootDir)
	if mountInfo(t, nested).Mnt_id != rootMount.Mnt_id {
		t.Fatal("normal directory unexpectedly crossed mounts")
	}
	fd, err := openAtSameMount(rootDir, "nested/inside.md")
	require(t, err)
	require(t, unix.Close(fd))
	if fd, err := openAtSameMount(rootDir, "linked/outside.md"); !errors.Is(err, unix.ELOOP) {
		if err == nil {
			unix.Close(fd)
		}
		t.Fatalf("expected openat2 to reject the symlink, got %v", err)
	}
	t.Log("statx returned the same mount identity for the root and a normal child")
}

func TestBindMountDetection(t *testing.T) {
	path := os.Getenv("DK_P1A_PROBE_BIND_ROOT")
	if path == "" {
		t.Skip("requires a disposable same-filesystem bind mount at <fixture>/bind")
	}
	root, err := os.OpenRoot(path)
	require(t, err)
	defer root.Close()
	ordinary, err := root.Open(".")
	require(t, err)
	defer ordinary.Close()
	bound, err := root.Open("bind")
	require(t, err)
	defer bound.Close()
	base, target := mountInfo(t, ordinary), mountInfo(t, bound)
	if base.Dev_major != target.Dev_major || base.Dev_minor != target.Dev_minor {
		t.Fatal("fixture is not a same-device bind mount")
	}
	if base.Mnt_id == target.Mnt_id {
		t.Fatal("mount identity did not detect a same-device bind mount")
	}
	if fd, err := openAtSameMount(ordinary, "bind"); !errors.Is(err, unix.EXDEV) {
		if err == nil {
			unix.Close(fd)
		}
		t.Fatalf("expected openat2 to reject the mount, got %v", err)
	}
	api := workspaceGateway(t, path)
	api("/tree?directory=bind", 400, "E_PATH_OUTSIDE_ROOT")
	api("/document?relativePath=bind%2Foutside.md", 400, "E_PATH_OUTSIDE_ROOT")
	if bytes.Contains(api("/tree", 200, ""), []byte(`"name":"bind"`)) {
		t.Fatal("tree exposed the bound directory")
	}
	t.Log("rooted open crossed the fixture bind mount; statx identified it and openat2 rejected it")
}

func openAtSameMount(root *os.File, rel string) (int, error) {
	return unix.Openat2(int(root.Fd()), rel, &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_XDEV | unix.RESOLVE_NO_SYMLINKS,
	})
}

func mountInfo(t *testing.T, file *os.File) unix.Statx_t {
	t.Helper()
	var info unix.Statx_t
	require(t, unix.Statx(int(file.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID_UNIQUE, &info))
	if info.Mask&unix.STATX_MNT_ID_UNIQUE == 0 {
		t.Fatal("kernel did not supply a unique mount identity")
	}
	return info
}

func openLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			err = errors.New("busy")
		}
		return nil, err
	}
	return f, nil
}

func makePrivateDir(path string) error {
	return os.Mkdir(path, 0700)
}

func verifyPrivate(t *testing.T, path string, dir bool) {
	t.Helper()
	info, err := os.Stat(path)
	require(t, err)
	mode := os.FileMode(0600)
	if dir {
		mode = 0700
	}
	if info.Mode().Perm() != mode {
		t.Fatalf("permissions=%o, want %o", info.Mode().Perm(), mode)
	}
}

func replaceCatalog(stage, destination string) error {
	dir, err := os.Open(filepath.Dir(destination))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := os.Rename(stage, destination); err != nil {
		return err
	}
	return dir.Sync()
}
