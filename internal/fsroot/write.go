package fsroot

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"
)

const MaxMarkdownBytes = 2 << 20

var ErrDurability = errors.New("filesystem publication boundary is unverified")

type RevisionConflict struct {
	Revision string
	Recovery bool
}

func (*RevisionConflict) Error() string { return "workspace file revision changed" }

type Snapshot struct {
	Revision string
	Identity Identity
}

func Revision(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func (r Registration) Snapshot(name string) (Snapshot, []byte, error) {
	file, err := r.openMarkdown(name)
	if err != nil {
		return Snapshot{}, nil, err
	}
	defer file.Close()
	return readSnapshot(file)
}

// IndexSnapshot reads the verified file object and checks revision hints around the read.
func (r Registration) IndexSnapshot(name string) (Snapshot, []byte, int64, error) {
	file, err := r.openMarkdown(name)
	if err != nil {
		return Snapshot{}, nil, 0, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return Snapshot{}, nil, 0, err
	}
	snapshot, data, err := readSnapshot(file)
	if err != nil {
		return Snapshot{}, nil, 0, err
	}
	after, err := file.Stat()
	if err != nil || before.Size() != after.Size() || before.ModTime() != after.ModTime() || int64(len(data)) != after.Size() {
		return Snapshot{}, nil, 0, ErrChanged
	}
	return snapshot, data, after.ModTime().UnixNano(), nil
}

func readSnapshot(file *os.File) (Snapshot, []byte, error) {
	id, err := identify(file)
	if err != nil {
		return Snapshot{}, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxMarkdownBytes+1))
	if err != nil {
		return Snapshot{}, nil, err
	}
	if len(data) > MaxMarkdownBytes || !utf8.Valid(data) {
		return Snapshot{}, nil, ErrDocument
	}
	return Snapshot{Revision: Revision(data), Identity: id}, data, nil
}

// PublishMarkdown creates a new file when before is nil. Replacement requires
// both the original revision and identity, checked after the commit callback.
func (r Registration) PublishMarkdown(name string, before *Snapshot, data []byte, commit func() error) error {
	return r.PublishMarkdownRecoverable(name, before, data, "", commit)
}

func (r Registration) PublishMarkdownRecoverable(name string, before *Snapshot, data []byte, operation string, commit func() error) error {
	if ValidateRelative(name, false) != nil || !IsMarkdown(name) || len(data) > MaxMarkdownBytes || !utf8.Valid(data) {
		return ErrDocument
	}
	if r.Network() {
		return ErrDurability
	}
	if operation != "" && (len(operation) != 26 || strings.ContainsFunc(operation, func(r rune) bool { return !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z') })) {
		return ErrPath
	}
	return r.publishWorkspace(name, before, data, operation, commit, nil, nil)
}

// PublishImage only installs at an unused destination.
func (r Registration) PublishImage(name string, data []byte) (Identity, error) {
	if ValidateRelative(name, false) != nil || ValidateRaster(data, RasterType(name)) != nil {
		return Identity{}, ErrImage
	}
	if r.Network() {
		return Identity{}, ErrDurability
	}
	var id Identity
	err := r.publishWorkspace(name, nil, data, "", nil, &id, nil)
	return id, err
}

func (r Registration) checkTarget(name string, before *Snapshot) error {
	current, _, err := r.Snapshot(name)
	if errors.Is(err, fs.ErrNotExist) {
		if before == nil {
			return nil
		}
		return &RevisionConflict{}
	}
	if err != nil {
		return err
	}
	if before == nil || current != *before {
		return &RevisionConflict{Revision: current.Revision}
	}
	return nil
}

func (r Registration) WriteSupported() bool {
	return !r.Network() && r.platformWritable()
}

func (r Registration) Network() bool {
	return strings.HasPrefix(strings.ReplaceAll(r.Path, `\`, "/"), "//") || r.platformNetwork()
}
