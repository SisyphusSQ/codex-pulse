package grokprovider

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
)

var ErrCollector = errors.New("grok provider collector is unavailable")

const (
	SourceSummary       = "grok.summary"
	SourceUpdates       = "grok.updates"
	SourceSessionSearch = "grok.session_search"
	SourceBilling       = "grok.billing"

	DefaultBillingBaseURL = "https://cli-chat-proxy.grok.com/v1"
	envBillingBaseURL     = "GROK_CLI_CHAT_PROXY_BASE_URL"
)

type Config struct {
	Home           string
	SessionsRoot   string
	AuthPath       string
	BillingBaseURL string
	MinimumRefresh time.Duration
	Now            func() time.Time
}

// ResolveRoot 返回 Grok 数据根目录，复用 providercontrol 规范解析。
func ResolveRoot() (string, error) {
	home, _, err := providercontrol.ResolveGrokPaths()
	if err != nil {
		return "", ErrCollector
	}
	return home, nil
}

func DefaultConfig() (Config, error) {
	home, sessionsRoot, err := providercontrol.ResolveGrokPaths()
	if err != nil {
		return Config{}, ErrCollector
	}
	billing := strings.TrimSpace(os.Getenv(envBillingBaseURL))
	if billing == "" {
		billing = DefaultBillingBaseURL
	}
	return Config{
		Home:           home,
		SessionsRoot:   sessionsRoot,
		AuthPath:       filepath.Join(home, "auth.json"),
		BillingBaseURL: billing,
		MinimumRefresh: 15 * time.Second,
		Now:            time.Now,
	}, nil
}
