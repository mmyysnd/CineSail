package images

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mmyysnd/CineSail/internal/plaindir"
)

func (s *Service) cacheRoot(create bool) (*os.Root, error) {
	path, err := filepath.Abs(s.cacheDir)
	if err != nil {
		return nil, err
	}
	parent, name := filepath.Dir(path), filepath.Base(path)
	if create {
		if err := os.MkdirAll(parent, 0700); err != nil {
			return nil, err
		}
	}
	directory, err := plaindir.Open(parent)
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	if create {
		if err := directory.Mkdir(name, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	return plaindir.Child(directory, name)
}

var cachedExts = []string{".jpg", ".png"}

func (s *Service) lookup(key string) (*os.File, error) {
	cache, err := s.cacheRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer cache.Close()
	for _, ext := range cachedExts {
		name := key + ext
		info, err := cache.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("cached image must be a regular file")
		}
		return cache.Open(name)
	}
	return nil, nil
}
