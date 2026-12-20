package providercontrol

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

var openCodeChannelUnsafe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// OpenCodeConfigured 判断是否显式指定了持久化数据库。空值和内存库会关闭默认路径。
func OpenCodeConfigured(configured []string) bool {
	filename := os.Getenv("OPENCODE_DB")
	return len(configured) > 0 || filename != "" && filename != ":memory:"
}

// OpenCodePaths resolves the inherited default and user-configured databases.
func OpenCodePaths(configured []string) []string {
	paths := slices.Clone(configured)
	filename, overridden := os.LookupEnv("OPENCODE_DB")
	if overridden && (filename == "" || filename == ":memory:") {
		return paths
	}
	if !overridden {
		filename = "opencode.db"
		if channel := os.Getenv("OPENCODE_CHANNEL"); channel != "" {
			switch channel {
			case "latest", "dev", "beta", "next", "prod":
			default:
				if disabled := os.Getenv("OPENCODE_DISABLE_CHANNEL_DB"); disabled != "1" && disabled != "true" {
					filename = "opencode-" + openCodeChannelUnsafe.ReplaceAllString(channel, "-") + ".db"
				}
			}
		}
	}
	if !filepath.IsAbs(filename) {
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return paths
			}
			base = filepath.Join(home, ".local", "share")
		}
		if !filepath.IsAbs(base) {
			return paths
		}
		filename = filepath.Join(base, "opencode", filename)
	}
	return append([]string{filepath.Clean(filename)}, paths...)
}

func probeOpenCode(ctx context.Context, configured []string) ProbeResult {
	if ctx.Err() != nil {
		return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
	}
	paths := OpenCodePaths(configured)
	probes := make([]ProbeResult, 0, len(paths))
	for _, path := range paths {
		probe := probeFile(path)
		if probe.State == DiscoveryAvailable {
			return probe
		}
		probes = append(probes, probe)
	}
	return firstAvailable(probes...)
}
