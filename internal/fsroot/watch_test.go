package fsroot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestNativeWorkspaceChangeHint(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("native workspace watcher is unavailable")
	}
	base := t.TempDir()
	root, err := Resolve(base)
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(base, "nested")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	hint := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- root.WatchChanges(ctx, func() {
			select {
			case hint <- struct{}{}:
			default:
			}
		})
	}()
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	defer cancel()
	for i := 0; ; i++ {
		select {
		case <-ticker.C:
			if err := os.WriteFile(filepath.Join(child, "Note.md"), []byte{byte(i)}, 0600); err != nil {
				t.Fatal(err)
			}
		case <-hint:
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("watch shutdown: %v", err)
			}
			return
		case err := <-done:
			t.Fatalf("no change hint for nested external write: %v", err)
		}
	}
}
