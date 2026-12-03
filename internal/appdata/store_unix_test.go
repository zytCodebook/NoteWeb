//go:build !windows

package appdata

import (
	"os"
	"testing"
)

func checkPrivate(t *testing.T, path string, directory bool) {
	t.Helper()
	want := os.FileMode(0600)
	if directory {
		want = 0700
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != want {
		t.Fatalf("private mode = %o, want %o", info.Mode().Perm(), want)
	}
}

func makeNonPrivate(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0755); err != nil {
		t.Fatal(err)
	}
}
