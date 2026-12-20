package lightindex

import (
	"context"

	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
	"github.com/SisyphusSQ/codex-pulse/internal/throughput"
)

// compressedScanIdentity 只缓存指纹，绝不跨扫描保留解压正文。
type compressedScanIdentity struct{ path, encoded, decoded string }

func (runtime *Runtime) scanCompressedSession(ctx context.Context, home storelight.LightHomeIdentity, session storelight.LightSessionMetadata, discoverer rolloutInspector, reader *logsource.SnapshotReader, cached *storelight.LightSessionScanSnapshot, budget *scanSliceBudget) (bool, error) {
	previous := runtime.compressedScans[session.SessionID]
	if cached.Pending == nil && cached.Active != nil && session.ScanState == "complete" &&
		cached.Active.ParserVersion == throughput.ScanVersion(session.SpawnedAtMS()) && previous.path == *session.RolloutPath &&
		previous.decoded == cached.Active.Identity.FingerprintSHA256 {
		same, err := discoverer.MatchesFingerprint(ctx, previous.path, previous.encoded)
		if err != nil {
			return false, err
		}
		if same && isPageScan(cached.Active.Identity.SourceFileID) {
			h := runtime.pageHistory[session.SessionID]
			same = h != nil
			if same {
				same, err = h.unchanged(ctx, discoverer)
				if err != nil {
					return false, err
				}
			}
		}
		if same {
			if budget != nil {
				budget.unchanged++
			}
			return false, nil
		}
	}
	physical, err := discoverer.Inspect(ctx, *session.RolloutPath, nil)
	if err != nil {
		return false, err
	}
	view, logical, err := reader.OpenZstdSnapshot(ctx, physical)
	if err != nil {
		return false, err
	}
	defer view.Close()
	// 压缩副本不能按物理字节追加；完整验证流后分批建索引，最后原子发布。
	// 逻辑 offset/size 与普通 JSONL 相同，文件身份核对仍基于压缩源快照。
	published, err := runtime.scanRolloutView(ctx, home, session, discoverer, reader, view, logical, cached, nil)
	if err == nil {
		if runtime.compressedScans == nil {
			runtime.compressedScans = make(map[string]compressedScanIdentity)
		}
		digest := logical.Fingerprint.Digest
		if h := runtime.pageHistory[session.SessionID]; h != nil {
			digest = h.streamDigest
		}
		runtime.compressedScans[session.SessionID] = compressedScanIdentity{physical.Path, physical.Fingerprint.Digest, digest}
	}
	return published, err
}
