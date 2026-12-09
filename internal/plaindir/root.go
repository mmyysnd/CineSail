// Package plaindir 提供不跟随符号链接的普通目录打开助手，防止目录遍历逃逸到目标目录之外。
package plaindir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrNotDirectory 表示目标不是普通目录，或在打开过程中被替换。
var ErrNotDirectory = errors.New("expected a plain directory")

// Open 打开路径指向的普通目录（不跟随符号链接）并校验打开前后为同一目录。
func Open(path string) (*os.Root, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	return checked(info, func() (*os.Root, error) { return os.OpenRoot(path) })
}

// Child 在已打开的父目录下打开单个直接子目录（不跟随符号链接）。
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
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	if !os.SameFile(actual, expected) {
		_ = root.Close()
		return nil, ErrNotDirectory
	}
	return root, nil
}
