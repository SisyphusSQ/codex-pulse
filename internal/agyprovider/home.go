package agyprovider

import (
	"errors"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

const (
	SourceSummaries    = "agy.summaries"
	SourceTrajectories = store.AGYTrajectorySource
	SourceTranscripts  = "agy.transcripts"
	SourceLSRPC        = "agy.ls_rpc"
)

var (
	ErrCollector = errors.New("agy provider collector is unavailable")

	// ProductDirectories 覆盖 Antigravity 的 4 个固定产品子目录。
	ProductDirectories = providercontrol.AGYProductDirectories
)

// Config 控制 Antigravity 本地只读轨迹采集器的根目录与刷新节流。
type Config struct {
	BaseRoot       string
	OrcaUserHome   string // 仅 macOS 默认配置设置，空值不扫描 Orca。
	MinimumRefresh time.Duration
	Now            func() time.Time
}

// DefaultConfig 与控制面共享根目录解析，会话列表在每次刷新时重新发现。
func DefaultConfig() (Config, error) {
	baseRoot, orcaHome, err := providercontrol.ResolveAGYRoots()
	if err != nil {
		return Config{}, ErrCollector
	}
	return Config{
		BaseRoot:       baseRoot,
		OrcaUserHome:   orcaHome,
		MinimumRefresh: 15 * time.Second,
		Now:            time.Now,
	}, nil
}
