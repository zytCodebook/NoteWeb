//go:build !windows

package fsroot

import "os"

func (r Registration) mutateSource(name string, expected Snapshot, _ Registration, _ string, _ bool, _ func() error) error {
	if err := r.checkMutationSource(name, expected); err != nil {
		return err
	}
	// A directory-relative rename/unlink does not exclude independent POSIX writers.
	return ErrDurability
}

func privatePayload(file *os.File) bool {
	info, err := file.Stat()
	return err == nil && info.Mode().Perm()&0077 == 0
}

func (Registration) guardRestoredMarkdown(string, Snapshot) (func(), error) {
	return nil, ErrDurability
}
