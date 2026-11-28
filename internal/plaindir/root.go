package plaindir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

var ErrNotDirectory = errors.New("expected a plain directory")

func Open(path string) (*os.Root, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	return checked(info, func() (*os.Root, error) { return os.OpenRoot(path) })
}

func Child(parent *os.Root, name string) (*os.Root, error) {
	if name == "." || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return nil, ErrNotDirectory
	}
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	return checked(info, func() (*os.Root, error) { return parent.OpenRoot(name) })
}

func checked(expected fs.FileInfo, open func() (*os.Root, error)) (*os.Root, error) {
	if !expected.IsDir() {
		return nil, ErrNotDirectory
	}
	root, err := open()
	if err != nil {
		return nil, err
	}
	actual, err := root.Stat(".")
	if err != nil || !os.SameFile(actual, expected) {
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		return nil, ErrNotDirectory
	}
	return root, nil
}
