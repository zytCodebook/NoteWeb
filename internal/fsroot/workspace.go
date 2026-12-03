package fsroot

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrPath        = errors.New("invalid workspace path")
	ErrBoundary    = errors.New("unsupported workspace boundary")
	ErrReparse     = errors.New("reparse point within workspace")
	ErrUnavailable = errors.New("workspace root unavailable")
	ErrChanged     = errors.New("directory entry changed")
	ErrDocument    = errors.New("unsupported Markdown document")
)

// A reparse target describes metadata from a link, never a path to open directly.
type reparseTarget struct {
	target    string
	directory bool
}

func (*reparseTarget) Error() string { return "workspace reparse target" }

type Identity struct {
	Volume string `json:"volumeSerial"`
	File   string `json:"fileId"`
}

type Registration struct {
	Path     string   `json:"rootPath"`
	Identity Identity `json:"identity"`
}

type Entry struct {
	Name string `json:"name"`
	Path string `json:"relativePath"`
	Kind string `json:"kind"`
}

func Resolve(path string) (Registration, error) {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//?/") || strings.HasPrefix(filepath.ToSlash(path), "//./") {
		return Registration{}, ErrPath
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Registration{}, err
	}
	root, dir, err := openRoot(resolved)
	if err != nil {
		return Registration{}, err
	}
	defer root.Close()
	defer dir.Close()
	id, err := identify(dir)
	return Registration{Path: resolved, Identity: id}, err
}

// Contains compares the identity of an ancestor to each parent of a resolved directory.
func Contains(ancestor Identity, resolved string) (bool, error) {
	for current := resolved; ; current = filepath.Dir(current) {
		candidate, err := Resolve(current)
		if err != nil {
			return false, err
		}
		if candidate.Identity == ancestor {
			return true, nil
		}
		if current == filepath.Dir(current) {
			return false, nil
		}
	}
}

func openRoot(path string) (*os.Root, *os.File, error) {
	if err := preflightRoot(path); err != nil {
		return nil, nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, nil, err
	}
	dir, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	if err := checkRoot(dir); err != nil {
		dir.Close()
		root.Close()
		return nil, nil, err
	}
	return root, dir, nil
}

func (r Registration) open(path string, directory bool) (*os.File, error) {
	return r.openPath(path, directory, true)
}

func (r Registration) openPath(path string, directory, classifyReparse bool) (*os.File, error) {
	if err := ValidateRelative(path, directory); err != nil {
		return nil, err
	}
	root, dir, err := openRoot(r.Path)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer root.Close()
	id, err := identify(dir)
	if err != nil || id != r.Identity {
		dir.Close()
		return nil, ErrUnavailable
	}
	if path == "" {
		return dir, nil
	}
	var parents []*os.File
	defer func() {
		for _, parent := range parents {
			parent.Close()
		}
	}()
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		parents = append(parents, dir)
		child, err := lookupChild(dir, segment, directory || i < len(segments)-1, id.Volume)
		if err != nil {
			var target *reparseTarget
			if errors.As(err, &target) {
				if classifyReparse && r.containsReparseTarget(strings.Join(segments[:i], "/"), target) {
					return nil, ErrReparse
				}
				return nil, ErrBoundary
			}
			return nil, err
		}
		dir = child
	}
	if err := confirmPath(parents[0], path, dir); err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

func (r Registration) containsReparseTarget(parent string, target *reparseTarget) bool {
	absolute := target.target
	if !filepath.IsAbs(absolute) {
		if filepath.VolumeName(absolute) != "" || strings.HasPrefix(filepath.ToSlash(absolute), "/") {
			return false
		}
		absolute = filepath.Join(r.Path, filepath.FromSlash(parent), absolute)
	}
	relative, err := filepath.Rel(r.Path, absolute)
	if err != nil || filepath.Clean(filepath.Join(r.Path, relative)) != filepath.Clean(absolute) {
		return false
	}
	if relative == "." {
		relative = ""
	}
	// Resolve the candidate by exact names from the registered root. A second reparse is denied.
	file, err := r.openPath(filepath.ToSlash(relative), target.directory, false)
	if err != nil {
		return false
	}
	file.Close()
	return true
}

func lookupChild(parent *os.File, name string, directory bool, volume string) (*os.File, error) {
	for {
		entries, readErr := parent.ReadDir(128)
		for _, entry := range entries {
			if entry.Name() == name {
				return openChild(parent, entry, directory, volume)
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil, fs.ErrNotExist
		}
		if readErr != nil {
			return nil, readErr
		}
	}
}

func (r Registration) Tree(path string) ([]Entry, error) {
	return r.tree(path, false)
}

func (r Registration) tree(path string, index bool) ([]Entry, error) {
	dir, err := r.open(path, true)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if index {
		if err := confirmIndexDirectory(dir); err != nil {
			return nil, err
		}
	}
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	result := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		relative := name
		if path != "" {
			relative = path + "/" + name
		}
		if ValidateRelative(relative, false) != nil || (!entry.IsDir() && !IsMarkdown(name)) {
			continue
		}
		opened, err := openChild(dir, entry, entry.IsDir(), r.Identity.Volume)
		if err != nil {
			if index && !errors.Is(err, ErrBoundary) && !errors.Is(err, ErrReparse) {
				return nil, err
			}
			continue
		}
		opened.Close()
		kind := "markdown"
		if entry.IsDir() {
			kind = "directory"
		}
		result = append(result, Entry{Name: name, Path: relative, Kind: kind})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Kind != result[j].Kind {
			return result[i].Kind == "directory"
		}
		return result[i].Name < result[j].Name
	})
	return result, nil
}

func (r Registration) Available() bool {
	return r.DirectoryAvailable("")
}

func (r Registration) DirectoryAvailable(name string) bool {
	_, err := r.DirectoryIdentity(name)
	return err == nil
}

func (r Registration) DirectoryIdentity(name string) (Identity, error) {
	dir, err := r.open(name, true)
	if err != nil {
		return Identity{}, err
	}
	defer dir.Close()
	return identify(dir)
}

func IsMarkdown(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".markdown"
}

func (r Registration) ReadMarkdown(path string) ([]byte, error) {
	file, err := r.openMarkdown(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const maxMarkdown = 2 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxMarkdown+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxMarkdown || !utf8.Valid(data) {
		return nil, ErrDocument
	}
	return data, nil
}

func (r Registration) MarkdownIdentity(path string) (Identity, error) {
	file, err := r.openMarkdown(path)
	if err != nil {
		return Identity{}, err
	}
	defer file.Close()
	return identify(file)
}

func (r Registration) openMarkdown(path string) (*os.File, error) {
	if err := ValidateRelative(path, false); err != nil {
		return nil, err
	}
	if !IsMarkdown(path) {
		return nil, fs.ErrNotExist
	}
	return r.open(path, false)
}

func ValidateRelative(path string, allowRoot bool) error {
	if allowRoot && path == "" {
		return nil
	}
	if len(path) > 1024 || !utf8.ValidString(path) {
		return ErrPath
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || len(segment) > 255 || strings.ContainsAny(segment, `\:<>"|?*`) ||
			strings.EqualFold(segment, ".git") || strings.EqualFold(segment, ".devknowledge") ||
			strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") ||
			strings.ContainsFunc(segment, unicode.IsControl) {
			return ErrPath
		}
		base, _, _ := strings.Cut(segment, ".")
		base = strings.ToUpper(strings.TrimRight(base, " "))
		switch base {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return ErrPath
		}
		if suffix, ok := strings.CutPrefix(base, "COM"); ok && reservedDeviceNumber(suffix) {
			return ErrPath
		}
		if suffix, ok := strings.CutPrefix(base, "LPT"); ok && reservedDeviceNumber(suffix) {
			return ErrPath
		}
	}
	return nil
}

func reservedDeviceNumber(suffix string) bool {
	return suffix != "" && utf8.RuneCountInString(suffix) == 1 && strings.Contains("123456789¹²³", suffix)
}
