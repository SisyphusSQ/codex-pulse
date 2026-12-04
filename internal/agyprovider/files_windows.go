//go:build windows

package agyprovider

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
)

var pinSourceDatabase = platformfs.PinSourceDatabase

func openRegularFileReadOnly(path string) (*platformfs.BoundFile, os.FileInfo, error) {
	if !filepath.IsAbs(path) || strings.Contains(filepath.Base(path), ":") {
		return nil, nil, platformfs.ErrUnsafe
	}
	root, err := platformfs.OpenReadRoot(filepath.Dir(path))
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	opened, err := root.OpenFile(filepath.Base(path), os.O_RDONLY)
	if err != nil {
		return nil, nil, err
	}
	info, err := opened.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = opened.Close()
		return nil, nil, platformfs.ErrUnsafe
	}
	return opened, info, nil
}

func readDirSafe(path string) ([]os.DirEntry, error) {
	if !filepath.IsAbs(path) {
		return nil, platformfs.ErrUnsafe
	}
	root, err := platformfs.OpenReadRoot(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.File.ReadDir(-1)
}
