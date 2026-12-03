package fsroot

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
)

var (
	ErrGitLayout   = errors.New("unsupported git metadata layout")
	ErrGitMetadata = errors.New("git metadata is outside the supported root")
	ErrGitWorktree = errors.New("linked Git worktree")
	ErrGitObjects  = errors.New("external Git object store")
)

// GitMetadata verifies the local metadata tree without following links or mount points.
func (r Registration) GitMetadata(ctx context.Context) ([]byte, error) {
	root, err := r.open("", true)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	git, err := lookupChild(root, ".git", true, r.Identity.Volume)
	if err != nil {
		return nil, ErrGitMetadata
	}
	defer git.Close()
	var config []byte
	var head, objects bool
	count := 0
	var verify func(*os.File, string, int) error
	verify = func(dir *os.File, prefix string, depth int) error {
		if depth > 32 {
			return ErrGitLayout
		}
		for {
			entries, readErr := dir.ReadDir(128)
			for _, entry := range entries {
				count++
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if count > 100000 {
					return ErrGitLayout
				}
				name := prefix + entry.Name()
				switch strings.ToLower(name) {
				case "commondir", "gitdir":
					return ErrGitWorktree
				case "objects/info/alternates", "objects/info/http-alternates":
					return ErrGitObjects
				case "config.worktree":
					return ErrGitLayout
				}
				child, err := openChild(dir, entry, entry.IsDir(), r.Identity.Volume)
				if err != nil {
					if name == "objects" || strings.HasPrefix(name, "objects/") {
						return ErrGitObjects
					}
					return ErrGitMetadata
				}
				switch {
				case entry.IsDir():
					objects = objects || name == "objects"
					err = verify(child, name+"/", depth+1)
				case name == "config":
					config, err = io.ReadAll(io.LimitReader(child, (64<<10)+1))
				case name == "HEAD":
					head = true
				}
				child.Close()
				if err != nil {
					return err
				}
			}
			if readErr == io.EOF {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	}
	if err := verify(git, "", 0); err != nil {
		return nil, err
	}
	if !head || !objects || len(config) > 64<<10 || confirmPath(root, ".git", git) != nil {
		return nil, ErrGitLayout
	}
	return config, nil
}

// CheckGitPath accepts raw relative names, including line breaks on POSIX.
func (r Registration) CheckGitPath(name string) error {
	if !validGitPath(name) {
		return ErrPath
	}
	root, err := r.open("", true)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := root
	defer func() {
		if dir != root {
			dir.Close()
		}
	}()
	parts := strings.Split(name, "/")
	for i, part := range parts {
		var entry fs.DirEntry
		for {
			entries, readErr := dir.ReadDir(128)
			for _, candidate := range entries {
				if candidate.Name() == part {
					entry = candidate
					break
				}
			}
			if entry != nil {
				break
			}
			if readErr == io.EOF {
				return nil // A tracked path or one of its ancestors can have been deleted.
			}
			if readErr != nil {
				return readErr
			}
		}
		if i < len(parts)-1 && !entry.IsDir() {
			return ErrBoundary
		}
		child, err := openChild(dir, entry, entry.IsDir(), r.Identity.Volume)
		if err != nil {
			return err
		}
		if dir != root {
			dir.Close()
		}
		dir = child
	}
	return confirmPath(root, name, dir)
}

func validGitPath(name string) bool {
	if len(name) == 0 || len(name) > 4096 || strings.ContainsAny(name, "\x00\\:") {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.EqualFold(segment, ".git") {
			return false
		}
	}
	return true
}
