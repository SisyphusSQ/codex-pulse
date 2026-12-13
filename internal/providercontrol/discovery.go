package providercontrol

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	"github.com/SisyphusSQ/codex-pulse/internal/cursorpaths"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
)

func DefaultProbes(_ PreferencesReader, defaultCodexHome func() string) ProbeSet {
	return ProbeSet{
		Codex: func(ctx context.Context, home *preferences.CodexHomePreferences) ProbeResult {
			if err := ctx.Err(); err != nil {
				return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
			}
			if home != nil {
				return probeConfirmedCodexHome(ctx, home.Source)
			}
			path := ""
			if defaultCodexHome != nil {
				path = strings.TrimSpace(defaultCodexHome())
			}
			if path == "" {
				return ProbeResult{State: DiscoveryMissing, ReasonCode: ReasonNotFound}
			}
			return probeDirectory(path)
		},
		Cursor: func(ctx context.Context) ProbeResult {
			if err := ctx.Err(); err != nil {
				return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
			}
			projectsRoot, stateDatabase, err := cursorProbePaths()
			if err != nil {
				return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
			}
			return firstAvailable(probeDirectory(projectsRoot), probeFile(stateDatabase))
		},
		DSH: func(ctx context.Context) ProbeResult {
			if ctx.Err() != nil {
				return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
			}
			_, root, err := ResolveDSHPaths()
			if err != nil {
				if errors.Is(err, platformfs.ErrUnsafe) {
					return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonUnsafePath}
				}
				return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
			}
			return probeDirectory(root)
		},
		Grok: func(ctx context.Context) ProbeResult {
			if err := ctx.Err(); err != nil {
				return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
			}
			homePath, sessionsRoot, err := ResolveGrokPaths()
			if err != nil {
				if errors.Is(err, platformfs.ErrUnsafe) {
					return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonUnsafePath}
				}
				return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
			}
			home := probeDirectory(homePath)
			sessions := probeDirectory(sessionsRoot)
			if home.State == DiscoveryAvailable && sessions.State == DiscoveryAvailable {
				return ProbeResult{State: DiscoveryAvailable, ReasonCode: ReasonAvailable}
			}
			return worseProbe(home, sessions)
		},
		AGY:      probeAGY,
		OpenCode: probeOpenCode,
	}
}

func probeConfirmedCodexHome(ctx context.Context, source preferences.ConfirmedSource) ProbeResult {
	if result := probeDirectory(source.Path); result.State != DiscoveryAvailable {
		return result
	}
	metadata, err := logsource.NewHomeProbe().ProbeIdentity(ctx, source.Path)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return ProbeResult{State: DiscoveryInaccessible, ReasonCode: ReasonPermissionDenied}
		}
		return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
	}
	if metadata.Path != source.Path || metadata.DeviceID != source.DeviceID || metadata.Inode != source.Inode {
		return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonUnsafePath}
	}
	return ProbeResult{State: DiscoveryAvailable, ReasonCode: ReasonAvailable}
}

func probeDirectory(path string) ProbeResult {
	return probePath(path, true)
}

func probeFile(path string) ProbeResult {
	return probePath(path, false)
}

func probePath(path string, directory bool) ProbeResult {
	if !safeAbsolutePath(path) {
		return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonUnsafePath}
	}
	info, err := probeMetadata(path)
	switch {
	case err == nil:
		if info.Mode()&os.ModeSymlink != 0 {
			return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonUnsafePath}
		}
		if directory && !info.IsDir() {
			return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonInvalidType}
		}
		if !directory && !info.Mode().IsRegular() {
			return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonInvalidType}
		}
		return ProbeResult{State: DiscoveryAvailable, ReasonCode: ReasonAvailable}
	case errors.Is(err, platformfs.ErrUnsafe):
		return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonUnsafePath}
	case errors.Is(err, fs.ErrNotExist):
		return ProbeResult{State: DiscoveryMissing, ReasonCode: ReasonNotFound}
	case errors.Is(err, fs.ErrPermission):
		return ProbeResult{State: DiscoveryInaccessible, ReasonCode: ReasonPermissionDenied}
	default:
		return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
	}
}

func safeAbsolutePath(path string) bool {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	return true
}

func firstAvailable(values ...ProbeResult) ProbeResult {
	missing := 0
	for _, value := range values {
		if value.State == DiscoveryAvailable {
			return ProbeResult{State: DiscoveryAvailable, ReasonCode: ReasonAvailable}
		}
		if value.State == DiscoveryMissing {
			missing++
		}
	}
	if missing == len(values) {
		return ProbeResult{State: DiscoveryMissing, ReasonCode: ReasonNotFound}
	}
	for _, value := range values {
		if value.State == DiscoveryInaccessible {
			return value
		}
	}
	for _, value := range values {
		if value.State == DiscoveryInvalid {
			return value
		}
	}
	return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
}

func worseProbe(left, right ProbeResult) ProbeResult {
	rank := map[DiscoveryState]int{
		DiscoveryAvailable:    0,
		DiscoveryUnchecked:    1,
		DiscoveryMissing:      2,
		DiscoveryInaccessible: 3,
		DiscoveryInvalid:      4,
	}
	if rank[right.State] > rank[left.State] {
		return right
	}
	return left
}

func cursorProbePaths() (projectsRoot, stateDatabase string, err error) {
	locations, err := cursorpaths.Resolve()
	if err != nil {
		return "", "", err
	}
	return locations.ProjectsRoot, locations.StateDatabase, nil
}

// probeAGY 仅对 Antigravity 产品目录及关键数据路径执行 metadata-only lstat 探测，
// 不打开 SQLite、不读正文、不发起任何网络调用。
func probeAGY(ctx context.Context) ProbeResult {
	if ctx.Err() != nil {
		return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
	}
	baseRoot, orcaHome, err := ResolveAGYRoots()
	if err != nil {
		if errors.Is(err, platformfs.ErrUnsafe) {
			return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonUnsafePath}
		}
		return ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
	}
	roots, problem := AGYLocalRoots(ctx, baseRoot, orcaHome)
	if len(roots) != 0 && ctx.Err() == nil {
		return ProbeResult{State: DiscoveryAvailable, ReasonCode: ReasonAvailable}
	}
	return problem
}

// AGYLocalRoot.Key 只用于本机缓存和来源摘要，不参与会话或用量事件身份。
type AGYLocalRoot struct {
	Key  string
	Path string
}

// AGYLocalRoots 按固定产品、Orca 直接子目录的顺序枚举本地轨迹源。
// 另返回未能探测的来源中优先级最高的原因，便于区分缺失与读取失败。
func AGYLocalRoots(ctx context.Context, baseRoot, orcaHome string) ([]AGYLocalRoot, ProbeResult) {
	var roots []AGYLocalRoot
	problem := ProbeResult{State: DiscoveryMissing, ReasonCode: ReasonNotFound}
	add := func(key, path string) {
		result := probeAGYProduct(path)
		if result.State == DiscoveryAvailable {
			roots = append(roots, AGYLocalRoot{Key: key, Path: path})
		} else {
			problem = firstAvailable(problem, result)
		}
	}
	if result := probeDirectory(baseRoot); result.State == DiscoveryAvailable {
		for _, product := range AGYProductDirectories {
			add(product, filepath.Join(baseRoot, product))
		}
	} else {
		problem = result
	}
	if orcaHome == "" {
		return roots, problem
	}
	// 逐级检查，避免通过中间符号链接进入 Orca 之外的目录。
	parent := orcaHome
	for _, part := range []string{"Library", "Application Support", "orca", "agy-sessions"} {
		parent = filepath.Join(parent, part)
		if result := probeDirectory(parent); result.State != DiscoveryAvailable {
			return roots, firstAvailable(problem, result)
		}
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		result := ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
		if errors.Is(err, fs.ErrPermission) {
			result = ProbeResult{State: DiscoveryInaccessible, ReasonCode: ReasonPermissionDenied}
		}
		return roots, firstAvailable(problem, result)
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return nil, ProbeResult{State: DiscoveryInvalid, ReasonCode: ReasonProbeFailed}
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			add("orca/"+entry.Name(), filepath.Join(parent, entry.Name()))
		}
	}
	return roots, problem
}

func probeAGYProduct(productPath string) ProbeResult {
	if dirResult := probeDirectory(productPath); dirResult.State != DiscoveryAvailable {
		return dirResult
	}
	return firstAvailable(
		probeFile(filepath.Join(productPath, "conversation_summaries.db")),
		probeDirectory(filepath.Join(productPath, "conversations")),
		probeDirectory(filepath.Join(productPath, "brain")),
	)
}
