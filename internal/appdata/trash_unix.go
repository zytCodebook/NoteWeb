//go:build !windows

package appdata

import "os"

func flushTrashDirectory(root *os.Root, name string) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func publishTrashFile(dir *os.Root, from, to string) error {
	if err := dir.Link(from, to); err != nil {
		return err
	}
	if err := dir.Remove(from); err != nil {
		return err
	}
	return flushTrashDirectory(dir, ".")
}
