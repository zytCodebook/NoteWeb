//go:build p1cverify

package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"
)

// This entry point exists only in the tagged Go test binary. The synthetic
// corpus supplies an exact profile for checked scratch roots; other roots use
// ordinary production volume verification.
func TestSearchFixtureProcess(t *testing.T) {
	if len(os.Args) < 4 || os.Args[2] != "--" {
		t.Skip("fixture subprocess only")
	}
	private := os.Getenv("DEVKNOWLEDGE_APP_DATA")
	parent := filepath.Dir(private)
	if !filepath.IsAbs(private) || !strings.HasPrefix(filepath.Base(parent), "p1c-verify-") {
		t.Fatal("expected one designated isolated fixture directory")
	}
	allowed := map[fsroot.Registration]bool{}
	for _, name := range filepath.SplitList(os.Getenv("P1C_FIXTURE_ROOTS")) {
		r, err := fsroot.Resolve(name)
		if err != nil || filepath.Dir(r.Path) != parent {
			t.Fatal("workspace is outside the fixture")
		}
		allowed[r] = true
	}
	workspacePathProbe = func(ctx context.Context, r fsroot.Registration) (pathkey.Codec, []string, error) {
		if !allowed[r] {
			return service.ProbeWorkspacePaths(ctx, r)
		}
		var paths []string
		dirs := []string{""}
		for len(dirs) > 0 {
			if err := ctx.Err(); err != nil {
				return pathkey.Codec{}, nil, err
			}
			directory := dirs[len(dirs)-1]
			dirs = dirs[:len(dirs)-1]
			entries, err := r.Tree(directory)
			if err != nil {
				return pathkey.Codec{}, nil, err
			}
			for _, entry := range entries {
				if entry.Kind == "directory" {
					dirs = append(dirs, entry.Path)
				} else {
					paths = append(paths, entry.Path)
				}
			}
		}
		return pathkey.ByteExact(), paths, nil
	}
	workspaceProfileProbe = func(ctx context.Context, r fsroot.Registration) (pathkey.Codec, error) {
		if !allowed[r] {
			return service.ProbeWorkspaceProfile(ctx, r)
		}
		return pathkey.ByteExact(), r.CheckIndexDirectories(ctx)
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(t.Context(), os.Args[3:], os.Stdout, log); err != nil {
		t.Fatal(err)
	}
}
