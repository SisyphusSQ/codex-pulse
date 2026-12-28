package providercontrol

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
)

// AGYProductDirectories 覆盖 Antigravity 的 4 个固定产品子目录。
var AGYProductDirectories = []string{
	"antigravity",
	"antigravity-ide",
	"antigravity-cli",
	"antigravity-idea",
}

// ResolveAGYRoots 只在 macOS 默认环境附加 Orca。Pulse 的显式覆盖始终隔离。
func ResolveAGYRoots() (baseRoot, orcaUserHome string, err error) {
	userHome, err := os.UserHomeDir()
	defaultRoot := filepath.Join(userHome, ".gemini")
	for _, envKey := range []string{"CODEX_PULSE_AGY_HOME", "ANTIGRAVITY_GEMINI_DIR"} {
		if raw := strings.TrimSpace(os.Getenv(envKey)); raw != "" {
			if !safeAbsolutePath(raw) {
				return "", "", platformfs.ErrUnsafe
			}
			// 从 AGY 启动时可能继承默认目录，和未设置时使用相同的来源。
			if envKey == "ANTIGRAVITY_GEMINI_DIR" && raw == defaultRoot {
				break
			}
			return raw, "", nil
		}
	}
	if err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(userHome) {
		return "", "", platformfs.ErrUnsafe
	}
	if runtime.GOOS == "darwin" {
		orcaUserHome = userHome
	}
	return defaultRoot, orcaUserHome, nil
}

// ResolveGrokPaths 按 CODEX_PULSE_GROK_HOME -> GROK_HOME -> $HOME/.grok 顺序解析目录。
func ResolveGrokPaths() (homePath, sessionsRoot string, err error) {
	for _, envKey := range []string{"CODEX_PULSE_GROK_HOME", "GROK_HOME"} {
		if raw := strings.TrimSpace(os.Getenv(envKey)); raw != "" {
			if !filepath.IsAbs(raw) {
				return "", "", platformfs.ErrUnsafe
			}
			homePath = filepath.Clean(raw)
			return homePath, filepath.Join(homePath, "sessions"), nil
		}
	}
	userHome, homeErr := os.UserHomeDir()
	if homeErr != nil || strings.TrimSpace(userHome) == "" {
		if homeErr != nil {
			return "", "", homeErr
		}
		return "", "", platformfs.ErrUnsafe
	}
	homePath = filepath.Join(userHome, ".grok")
	return homePath, filepath.Join(homePath, "sessions"), nil
}

// ResolveDSHPaths 按 CODEX_PULSE_DSH_HOME -> DSH_HOME -> $HOME/.dsh 及 CODEX_PULSE_DSH_SESSIONS_ROOT 解析目录。
func ResolveDSHPaths() (homePath, sessionsRoot string, err error) {
	home := strings.TrimSpace(os.Getenv("CODEX_PULSE_DSH_HOME"))
	if home == "" {
		home = strings.TrimSpace(os.Getenv("DSH_HOME"))
	}
	if home == "" {
		userHome, homeErr := os.UserHomeDir()
		if homeErr != nil || strings.TrimSpace(userHome) == "" {
			if homeErr != nil {
				return "", "", homeErr
			}
			return "", "", platformfs.ErrUnsafe
		}
		home = filepath.Join(userHome, ".dsh")
	}
	if !filepath.IsAbs(home) {
		return "", "", platformfs.ErrUnsafe
	}
	home = filepath.Clean(home)
	root := strings.TrimSpace(os.Getenv("CODEX_PULSE_DSH_SESSIONS_ROOT"))
	if root == "" {
		root = filepath.Join(home, "sessions")
	}
	if !filepath.IsAbs(root) {
		return "", "", platformfs.ErrUnsafe
	}
	return home, filepath.Clean(root), nil
}
