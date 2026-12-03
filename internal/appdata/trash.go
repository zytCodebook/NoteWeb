package appdata

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func trashID(s string) bool {
	return len(s) == 26 && s[0] >= '0' && s[0] <= '7' &&
		!strings.ContainsFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", r) })
}

func (s *Store) trashLocation(workspace, entry string) (string, error) {
	if !trashID(workspace) || (entry != "" && !trashID(entry)) {
		return "", fs.ErrInvalid
	}
	return filepath.Join("trash", workspace, entry), nil
}

func (s *Store) TrashEntries(workspace string) ([]string, error) {
	name, err := s.trashLocation(workspace, "")
	if err != nil {
		return nil, err
	}
	dir, err := s.openTrash(name, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	items, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, err
	}
	var result []string
	for _, item := range items {
		if item.IsDir() && trashID(item.Name()) {
			result = append(result, item.Name())
		}
	}
	return result, nil
}

func (s *Store) OpenTrash(workspace, entry string, create bool) (*os.Root, error) {
	if entry == "" {
		return nil, fs.ErrInvalid
	}
	name, err := s.trashLocation(workspace, entry)
	if err != nil {
		return nil, err
	}
	return s.openTrash(name, create)
}

func (s *Store) openTrash(name string, create bool) (*os.Root, error) {
	parent := "."
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		next := filepath.Join(parent, part)
		_, err := s.root.Lstat(next)
		missing := errors.Is(err, fs.ErrNotExist)
		if err != nil && (!missing || !create) {
			return nil, err
		}
		if err := privateDirectory(filepath.Join(s.Path(), next)); err != nil {
			return nil, err
		}
		if missing {
			if err := flushTrashDirectory(s.root, parent); err != nil {
				return nil, err
			}
		}
		parent = next
	}
	return s.root.OpenRoot(name)
}

func ReadTrashFile(dir *os.Root, name string, limit int64) ([]byte, error) {
	if name != "manifest.json" && name != "payload" && name != "payload.part" {
		return nil, fs.ErrInvalid
	}
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, fs.ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, fs.ErrInvalid
	}
	return b, err
}

func WriteTrashTemp(dir *os.Root, name string, data []byte, written func() error) error {
	if name != "manifest.json.tmp" && name != "payload.part" {
		return fs.ErrInvalid
	}
	f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := written(); err != nil {
		return errors.Join(err, f.Close())
	}
	return errors.Join(f.Sync(), f.Close())
}

func PublishTrashFile(dir *os.Root, from, to string) error {
	if !(from == "payload.part" && to == "payload" || from == "manifest.json.tmp" && to == "manifest.json") {
		return fs.ErrInvalid
	}
	return publishTrashFile(dir, from, to)
}

// RetireTrash is called only after a restored note was verified and journaled.
func (s *Store) RetireTrash(workspace, entry string) error {
	if entry == "" {
		return fs.ErrInvalid
	}
	name, err := s.trashLocation(workspace, entry)
	if err != nil {
		return err
	}
	if err := s.root.RemoveAll(name); err != nil {
		return err
	}
	return flushTrashDirectory(s.root, filepath.Dir(name))
}
