package fsroot

import (
	"context"
	"errors"
	"os"

	"devknowledge/internal/pathkey"
)

var ErrFoldUnconfirmed = errors.New("workspace folding rules are unconfirmed")

// VisitIndexPaths checks the directory mode even for empty directories.
func (r Registration) VisitIndexPaths(ctx context.Context, visit func(string) error) (pathkey.Codec, error) {
	codec, err := r.indexRootProfile()
	if err != nil {
		return pathkey.Codec{}, err
	}
	return codec, r.visitIndexPaths(ctx, visit)
}

// IndexProfile confirms the volume and all reachable directory modes. Search
// checks each returned file separately, so it does not open every note here.
func (r Registration) IndexProfile(ctx context.Context) (pathkey.Codec, error) {
	codec, err := r.indexRootProfile()
	if err != nil {
		return pathkey.Codec{}, err
	}
	return codec, r.CheckIndexDirectories(ctx)
}

func (r Registration) indexRootProfile() (pathkey.Codec, error) {
	root, err := r.open("", true)
	if err != nil {
		return pathkey.Codec{}, err
	}
	defer root.Close()
	return probeIndexRoot(root)
}

func (r Registration) CheckIndexDirectories(ctx context.Context) error {
	root, err := r.open("", true)
	if err != nil {
		return err
	}
	defer root.Close()
	// Walk under held ancestor handles. Reopening each directory by a relative
	// path would rescan the same parent for each sibling on wide workspaces.
	var verify func(*os.File, string) error
	verify = func(dir *os.File, relative string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := confirmIndexDirectory(dir); err != nil {
			return err
		}
		entries, err := dir.ReadDir(-1)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if relative != "" {
				name = relative + "/" + name
			}
			if ValidateRelative(name, false) != nil {
				continue
			}
			child, err := openChild(dir, entry, true, r.Identity.Volume)
			if errors.Is(err, ErrBoundary) || errors.Is(err, ErrReparse) {
				continue
			}
			if err != nil {
				return err
			}
			err = confirmPath(root, name, child)
			if err == nil {
				err = verify(child, name)
			}
			child.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	return verify(root, "")
}

func (r Registration) visitIndexPaths(ctx context.Context, visit func(string) error) error {
	pending := []string{""}
	for len(pending) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		directory := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		entries, err := r.tree(directory, true)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Kind == "directory" {
				pending = append(pending, entry.Path)
			} else if visit != nil {
				if err := visit(entry.Path); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
