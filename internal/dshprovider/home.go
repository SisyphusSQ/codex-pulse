package dshprovider

import (
	"errors"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
)

var ErrCollector = errors.New("dsh local collector unavailable")

const (
	SourceSummary = "dsh.header"
	SourceUpdates = "dsh.logs"
)

type Config struct {
	Home           string
	SessionsRoot   string
	MinimumRefresh time.Duration
	Now            func() time.Time
}

// ResolveRoot 按 CODEX_PULSE_DSH_HOME -> DSH_HOME -> $HOME/.dsh 及 CODEX_PULSE_DSH_SESSIONS_ROOT 解析目录。
func ResolveRoot() (homePath, sessionsRoot string, err error) {
	homePath, sessionsRoot, err = providercontrol.ResolveDSHPaths()
	if err != nil {
		return "", "", ErrCollector
	}
	return homePath, sessionsRoot, nil
}

func DefaultConfig() (Config, error) {
	home, root, err := ResolveRoot()
	if err != nil {
		return Config{}, err
	}
	return Config{Home: home, SessionsRoot: root, MinimumRefresh: 15 * time.Second, Now: time.Now}, nil
}
