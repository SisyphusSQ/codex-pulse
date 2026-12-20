package source

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenAtNoFollowLongPathRejectsLinkedAncestor(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(".", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	root, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, path := range []string{"link/file.jsonl", "link/" + strings.Repeat("nested/", 170) + "file.jsonl"} {
		_, err := openAtNoFollow(int(root.Fd()), path, false)
		if !errors.Is(classifySourceOpenError(err), ErrUnsafeSource) {
			t.Fatalf("length %d: %v", len(path), err)
		}
	}
}
