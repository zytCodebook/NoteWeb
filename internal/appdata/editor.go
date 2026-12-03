package appdata

import (
	"errors"
	"io"
	"io/fs"
	"strings"
)

// Editor records are private, flat files beneath the exclusively held app-data root.
// Callers serialize each read/modify/publish sequence with the workspace service lock.
func editorName(name string) bool {
	return len(name) > 0 && len(name) < 150 && strings.HasPrefix(name, "editor-") &&
		!strings.ContainsFunc(name, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.')
		})
}

func (s *Store) ReadEditor(name string, limit int64) ([]byte, error) {
	if !editorName(name) {
		return nil, fs.ErrInvalid
	}
	info, err := s.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fs.ErrInvalid
	}
	file, err := s.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(data)) > limit {
		return nil, fs.ErrInvalid
	}
	return data, err
}

func (s *Store) PublishEditor(name string, data []byte) error {
	if !editorName(name) {
		return fs.ErrInvalid
	}
	return s.replaceRecord(name, data)
}

func (s *Store) RemoveEditor(name string) error {
	if !editorName(name) {
		return fs.ErrInvalid
	}
	err := s.root.Remove(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) EditorNames(prefix string) ([]string, error) {
	dir, err := s.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	var result []string
	for _, name := range names {
		if editorName(name) && strings.HasPrefix(name, prefix) && !strings.HasSuffix(name, ".tmp") {
			result = append(result, name)
		}
	}
	return result, nil
}
