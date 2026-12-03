package fsroot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"unicode/utf8"
)

var ErrTrashCopyRequired = errors.New("trash requires a private copy")

// RenameMarkdown moves one protected file object to an unused exact name.
func (r Registration) RenameMarkdown(from, to string, expected Snapshot) error {
	if !IsMarkdown(from) || !IsMarkdown(to) || ValidateRelative(from, false) != nil || ValidateRelative(to, false) != nil {
		return ErrPath
	}
	if from == to {
		return ErrPath
	}
	if target, _, err := r.Snapshot(to); err == nil {
		return &RevisionConflict{Revision: target.Revision}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return r.mutateSource(from, expected, r, to, false, nil)
}

// MoveMarkdownToTrash installs the same object as a private payload. The
// publication callback must durably publish the manifest before this move.
func (r Registration) MoveMarkdownToTrash(name string, expected Snapshot, trash Registration, publishManifest func() error) error {
	return r.mutateSource(name, expected, trash, "payload", true, publishManifest)
}

// RemoveMarkdownAfterCopy is used only after the separate recovery copy and
// manifest are verified as published.
func (r Registration) RemoveMarkdownAfterCopy(name string, expected Snapshot) error {
	return r.mutateSource(name, expected, Registration{}, "", false, nil)
}

func (r Registration) checkMutationSource(name string, expected Snapshot) error {
	actual, _, err := r.Snapshot(name)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrChanged) || errors.Is(err, ErrDocument) ||
		errors.Is(err, ErrBoundary) || errors.Is(err, ErrReparse) {
		return &RevisionConflict{Revision: actual.Revision}
	}
	if err != nil {
		return err
	}
	if actual != expected {
		return &RevisionConflict{Revision: actual.Revision}
	}
	return nil
}

// CheckPrivatePayload verifies the regular trash object has a private ACL.
func (r Registration) CheckPrivatePayload(name string) error {
	file, err := r.open(name, false)
	if err != nil {
		return err
	}
	defer file.Close()
	if !privatePayload(file) {
		return os.ErrPermission
	}
	return nil
}

// ObserveRestoreTarget hashes existing bytes independently of Markdown validity.
func (r Registration) ObserveRestoreTarget(ctx context.Context, name string) (*Snapshot, error) {
	file, err := r.openMarkdown(name)
	if errors.Is(err, fs.ErrNotExist) {
		dir, dirErr := r.open(name, true)
		if errors.Is(dirErr, fs.ErrNotExist) {
			return nil, nil
		}
		if dirErr != nil {
			return nil, dirErr
		}
		defer dir.Close()
		id, err := identify(dir)
		return &Snapshot{Identity: id}, err
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	id, err := identify(file)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	var count int64
	var buffer [64 << 10]byte
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := file.Read(buffer[:])
		count += int64(n)
		_, _ = h.Write(buffer[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	after, err := file.Stat()
	if err != nil || count != info.Size() || after.Size() != info.Size() || after.ModTime() != info.ModTime() {
		return nil, ErrChanged
	}
	return &Snapshot{Identity: id, Revision: hex.EncodeToString(h.Sum(nil))}, nil
}

func (r Registration) RestoreMarkdown(name string, data []byte, prepared func(Identity) error, commit func() error) error {
	if !IsMarkdown(name) || ValidateRelative(name, false) != nil || len(data) > MaxMarkdownBytes || !utf8.Valid(data) {
		return ErrDocument
	}
	if !r.WriteSupported() {
		return ErrDurability
	}
	return r.publishWorkspace(name, nil, data, "", commit, nil, prepared)
}

// GuardRestoredMarkdown keeps the verified destination intact while a
// completed restore retires its recovery object.
func (r Registration) GuardRestoredMarkdown(name string, expected Snapshot) (func(), error) {
	if ValidateRelative(name, false) != nil || !IsMarkdown(name) {
		return nil, ErrPath
	}
	return r.guardRestoredMarkdown(name, expected)
}
