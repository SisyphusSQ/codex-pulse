package platformfs

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// PinnedSQLite 包装只读 SQLite 连接及其底层句柄释放函数（Windows 上钉住主库与 WAL 伴生文件）。
type PinnedSQLite struct {
	*sql.DB
	release func()
}

// Close 关闭 SQLite 连接并释放底层文件句柄。
func (p *PinnedSQLite) Close() error {
	if p == nil {
		return nil
	}
	var err error
	if p.DB != nil {
		err = p.DB.Close()
	}
	if p.release != nil {
		p.release()
		p.release = nil
	}
	return err
}

// OpenReadOnlySQLite 钉住本地 SQLite 文件并以只读事务打开，确保读取期间不破坏或阻塞外部写端。
func OpenReadOnlySQLite(ctx context.Context, path string) (*PinnedSQLite, *sql.Tx, error) {
	release, err := PinSourceDatabase(path)
	if err != nil {
		return nil, nil, err
	}
	uriPath := filepath.ToSlash(path)
	if filepath.VolumeName(path) != "" && !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath}).String() + "?mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(3000)"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		release()
		return nil, nil, err
	}
	pinned := &PinnedSQLite{DB: db, release: release}
	pinned.SetMaxOpenConns(1)
	if err := pinned.PingContext(ctx); err != nil {
		_ = pinned.Close()
		return nil, nil, err
	}
	tx, err := pinned.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		_ = pinned.Close()
		return nil, nil, err
	}
	return pinned, tx, nil
}

// SQLiteWALSignature 计算 SQLite 主文件与 -wal 文件的 (size, mtime) 聚合指纹，
// 用于无变更跳过与缓存命中判定；不打开数据库内容。
func SQLiteWALSignature(dbPath string) (string, bool) {
	mainInfo, err := os.Lstat(dbPath)
	if err != nil || !mainInfo.Mode().IsRegular() {
		return "", false
	}
	var walSize int64
	var walMtime int64
	// 只读连接也可能创建空 WAL。它没有提交帧，与缺失时的数据库内容相同。
	// 非空 WAL 截断时签名仍会变化，checkpoint 写回则由主库的签名覆盖。
	if walInfo, err := os.Lstat(dbPath + "-wal"); err == nil && walInfo.Mode().IsRegular() && walInfo.Size() > 0 {
		walSize = walInfo.Size()
		walMtime = walInfo.ModTime().UnixNano()
	}
	return fmt.Sprintf("%d:%d|%d:%d", mainInfo.Size(), mainInfo.ModTime().UnixNano(), walSize, walMtime), true
}

// TableColumns 读取只读事务中指定表的列名集合（统一小写）。
func TableColumns(ctx context.Context, tx *sql.Tx, table string) map[string]bool {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return nil
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var def any
		if rows.Scan(&cid, &name, &colType, &notNull, &def, &pk) == nil {
			cols[strings.ToLower(name)] = true
		}
	}
	return cols
}

// HasColumns 检查表中是否同时包含指定列名（不区分大小写）。
func HasColumns(ctx context.Context, tx *sql.Tx, table string, columns ...string) bool {
	found := TableColumns(ctx, tx, table)
	if len(found) == 0 {
		return false
	}
	for _, column := range columns {
		if !found[strings.ToLower(column)] {
			return false
		}
	}
	return true
}
