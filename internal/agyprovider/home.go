package agyprovider

import (
	"errors"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
)

const (
	SourceSummaries    = "agy.summaries"
	SourceTrajectories = "agy.trajectories"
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
	MinimumRefresh time.Duration
	Now            func() time.Time
}

// ResolveRoot 按 CODEX_PULSE_AGY_HOME -> ANTIGRAVITY_GEMINI_DIR -> $HOME/.gemini 顺序解析根目录。
func ResolveRoot() (string, error) {
	baseRoot, err := providercontrol.ResolveAGYRoot()
	if err != nil {
		return "", ErrCollector
	}
	return baseRoot, nil
}

// DefaultConfig 按 CODEX_PULSE_AGY_HOME -> ANTIGRAVITY_GEMINI_DIR -> $HOME/.gemini 顺序解析根目录。
func DefaultConfig() (Config, error) {
	baseRoot, err := ResolveRoot()
	if err != nil {
		return Config{}, err
	}
	return Config{
		BaseRoot:       baseRoot,
		MinimumRefresh: 15 * time.Second,
		Now:            time.Now,
	}, nil
}
