//go:build windows

package cursorprovider

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
)

var pinSourceDatabase = platformfs.PinSourceDatabase

func walkTranscriptFiles(ctx context.Context, path string, visit func(string, *os.File) error) (bool, error) {
	root, err := platformfs.OpenReadRoot(path)
	if err != nil {
		return false, err
	}
	defer root.Close()
	var walk func(*os.File, string) error
	walk = func(directory *os.File, relative string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		entries, err := directory.ReadDir(-1)
		if err != nil {
			return err
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		var failure error
		for _, entry := range entries {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			name := filepath.Join(relative, entry.Name())
			if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				failure = platformfs.ErrUnsafe
				continue
			}
			if entry.IsDir() {
				child, err := root.OpenDirectory(name)
				if err != nil {
					failure = err
					continue
				}
				err = walk(child.File, name)
				_ = child.Close()
				if err != nil {
					failure = err
				}
				continue
			}
			if filepath.Ext(entry.Name()) != ".jsonl" || !strings.Contains("/"+filepath.ToSlash(name), "/agent-transcripts/") {
				continue
			}
			file, err := root.OpenFile(name, os.O_RDONLY)
			if err != nil {
				failure = err
				continue
			}
			err = visit(filepath.Join(path, name), file.File)
			_ = file.Close()
			if err != nil {
				failure = err
			}
		}
		return failure
	}
	return true, walk(root.File, "")
}
