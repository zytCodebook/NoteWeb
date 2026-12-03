package appdata

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

const PathEnv = "DEVKNOWLEDGE_APP_DATA"
const catalog = "catalog.json"
const readingState = "reading.json"
const maxRecordSize = 4 << 20

var ErrBusy = errors.New("E_WRITER_BUSY: another process owns this application data directory")

type Store struct {
	root *os.Root
	lock *os.File
}

func Path() (string, error) {
	if path := os.Getenv(PathEnv); path != "" {
		if !filepath.IsAbs(path) || filepath.Dir(path) == path {
			return "", errors.New("DEVKNOWLEDGE_APP_DATA must name an absolute application data directory")
		}
		return filepath.Clean(path), nil
	}
	if runtime.GOOS == "linux" {
		base := os.Getenv("XDG_STATE_HOME")
		if !filepath.IsAbs(base) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			base = filepath.Join(home, ".local", "state")
		}
		return filepath.Join(base, "devknowledge", "local"), nil
	}
	base, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		base, err = os.UserCacheDir() // LocalAppData
	}
	return filepath.Join(base, "DevKnowledge", "local"), err
}

func Open(path string) (*Store, error) {
	if err := privateDirectory(path); err != nil {
		return nil, errors.New("cannot open the private application data directory")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, errors.New("cannot resolve the private application data directory")
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		return nil, errors.New("cannot open the private application data directory")
	}
	lock, err := root.OpenFile("writer.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		root.Close()
		return nil, errors.New("cannot open the application data lock")
	}
	if err := lockFile(lock); err != nil {
		lock.Close()
		root.Close()
		return nil, err
	}
	return &Store{root: root, lock: lock}, nil
}

func (s *Store) Path() string { return s.root.Name() }

func (s *Store) Close() {
	s.lock.Close()
	s.root.Close()
}

func (s *Store) ReadCatalog() ([]byte, error) {
	return s.readRecord(catalog)
}

func (s *Store) ReadReadingState() ([]byte, error) {
	return s.readRecord(readingState)
}

func (s *Store) readRecord(name string) ([]byte, error) {
	file, err := s.root.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxRecordSize {
		return nil, errors.New("invalid application data record")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxRecordSize+1))
	if err == nil && (len(data) == 0 || len(data) > maxRecordSize) {
		return nil, errors.New("invalid application data record size")
	}
	return data, err
}

func (s *Store) PublishCatalog(data []byte) error {
	return s.publishRecord(catalog, data)
}

func (s *Store) PublishReadingState(data []byte) error {
	return s.publishRecord(readingState, data)
}

func (s *Store) publishRecord(target string, data []byte) error {
	if len(data) == 0 || len(data) > maxRecordSize {
		return errors.New("invalid application data record size")
	}
	previous, err := s.readRecord(target)
	if err != nil {
		return err
	}
	if previous != nil {
		if err := s.replaceRecord(target+".bak", previous); err != nil {
			return err
		}
	}
	return s.replaceRecord(target, data)
}

func (s *Store) replaceRecord(target string, data []byte) error {
	var suffix [16]byte
	rand.Read(suffix[:])
	name := target + "-" + hex.EncodeToString(suffix[:]) + ".tmp"
	file, err := s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer s.root.Remove(name)
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return publish(s.root, name, target)
}
