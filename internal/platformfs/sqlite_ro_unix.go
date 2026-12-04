//go:build !windows

package platformfs

import (
	"os"
	"path/filepath"
)

// PinSourceDatabase 校验本地 SQLite 主库为常规文件（拒绝符号链接与目录）并返回释放函数。
func PinSourceDatabase(path string) (func(), error) {
	if !filepath.IsAbs(path) {
		return nil, ErrUnsafe
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrUnsafe
	}
	return func() {}, nil
}
