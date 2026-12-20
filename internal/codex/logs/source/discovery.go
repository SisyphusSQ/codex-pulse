package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

type Discoverer struct {
	home         string
	rootIdentity rootIdentity
	filesystem   fileSystem
}

// BatchInspector reuses one confirmed Home descriptor for unchanged checks
// within a bounded refresh slice. Content reads still reopen and verify the
// exact source snapshot through SnapshotReader.
type BatchInspector struct {
	discoverer *Discoverer
	root       scanRoot
}

func (discoverer *Discoverer) OpenBatchInspector() (*BatchInspector, error) {
	if discoverer == nil || discoverer.filesystem == nil {
		return nil, ErrInvalidHome
	}
	root, err := discoverer.filesystem.OpenRoot(discoverer.home, true)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHomeChanged, err)
	}
	if !samePersistentRootIdentity(root.Identity(), discoverer.rootIdentity) {
		_ = root.Close()
		return nil, ErrHomeChanged
	}
	return &BatchInspector{discoverer: discoverer, root: root}, nil
}

func (batch *BatchInspector) Inspect(ctx context.Context, absolutePath string, previous *Snapshot) (Snapshot, error) {
	if batch == nil || batch.root == nil {
		return Snapshot{}, ErrInvalidHome
	}
	return batch.discoverer.Inspect(ctx, absolutePath, previous)
}

// MatchesFingerprint 在批次内复核未变来源，包含物理前缀。只返回是否
// 命中，不能用于发布新快照。调用方仍须在批次结束时 VerifyHome。
func (batch *BatchInspector) MatchesFingerprint(ctx context.Context, path, digest string) (bool, error) {
	if batch == nil || batch.root == nil {
		return false, ErrInvalidHome
	}
	return batch.discoverer.matchesFingerprint(ctx, path, digest, batch.root)
}

func (discoverer *Discoverer) MatchesFingerprint(ctx context.Context, path, digest string) (bool, error) {
	return discoverer.matchesFingerprint(ctx, path, digest, nil)
}

func (discoverer *Discoverer) matchesFingerprint(ctx context.Context, path, digest string, root scanRoot) (bool, error) {
	current, err := discoverer.inspect(ctx, path, nil, root)
	if err != nil {
		return false, err
	}
	return current.Fingerprint.Digest == digest, nil
}

func (batch *BatchInspector) Unchanged(ctx context.Context, absolutePath string, previous Snapshot) (bool, error) {
	if batch == nil || batch.root == nil || ctx == nil {
		return false, ErrInvalidHome
	}
	return batch.discoverer.unchangedWithRoot(ctx, absolutePath, previous, batch.root)
}

// VerifyHome catches a path replacement while the batch held the original fd.
func (batch *BatchInspector) VerifyHome() error {
	if batch == nil || batch.root == nil {
		return ErrInvalidHome
	}
	identity, err := batch.discoverer.filesystem.ConfirmRoot(batch.discoverer.home, true)
	if err != nil || !samePersistentRootIdentity(identity, batch.discoverer.rootIdentity) {
		return ErrHomeChanged
	}
	return nil
}

func (batch *BatchInspector) Close() error {
	if batch == nil || batch.root == nil {
		return nil
	}
	err := batch.root.Close()
	batch.root = nil
	return err
}

func NewDiscoverer(home string) (*Discoverer, error) {
	return newDiscovererWithIdentity(home, osFileSystem{}, nil)
}

// NewConfirmedDiscoverer binds discovery to a previously confirmed physical
// Codex Home identity instead of trusting whichever directory currently owns
// the path.
func NewConfirmedDiscoverer(home, deviceID string, inode int64) (*Discoverer, error) {
	if deviceID == "" || inode <= 0 {
		return nil, ErrInvalidHome
	}
	expected := rootIdentity{deviceID: deviceID, inode: inode}
	return newDiscovererWithIdentity(home, osFileSystem{}, &expected)
}

func newDiscovererWithIdentity(
	home string,
	filesystem fileSystem,
	expected *rootIdentity,
) (*Discoverer, error) {
	if filesystem == nil || !filepath.IsAbs(home) {
		return nil, ErrInvalidHome
	}
	home = filepath.Clean(home)
	identity, err := filesystem.ConfirmRoot(home, true)
	if err != nil {
		return nil, err
	}
	if expected != nil && !samePersistentRootIdentity(identity, *expected) {
		return nil, ErrHomeChanged
	}
	return &Discoverer{home: home, rootIdentity: identity, filesystem: filesystem}, nil
}

func (discoverer *Discoverer) Discover(ctx context.Context) (DiscoveryResult, error) {
	return discoverer.discover(ctx, nil)
}

// Inspect snapshots one App Server-selected rollout without walking sibling
// directories. The same confirmed-root fd and O_NOFOLLOW probe used by full
// discovery protects the exact path. A prior snapshot is optional and only
// contributes an append-prefix comparison proof.
func (discoverer *Discoverer) Inspect(
	ctx context.Context,
	absolutePath string,
	previous *Snapshot,
) (Snapshot, error) {
	return discoverer.inspect(ctx, absolutePath, previous, nil)
}

func (discoverer *Discoverer) inspect(ctx context.Context, absolutePath string, previous *Snapshot, root scanRoot) (Snapshot, error) {
	if discoverer == nil || discoverer.filesystem == nil || ctx == nil {
		return Snapshot{}, ErrInvalidHome
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	absolutePath = filepath.Clean(absolutePath)
	if !filepath.IsAbs(absolutePath) || !(filepath.Ext(absolutePath) == ".jsonl" || strings.HasSuffix(absolutePath, ".jsonl.zst")) ||
		!pathWithin(discoverer.home, absolutePath) {
		return Snapshot{}, ErrUnsafeSource
	}
	relativePath, err := filepath.Rel(discoverer.home, absolutePath)
	if err != nil || filepath.IsAbs(relativePath) {
		return Snapshot{}, ErrUnsafeSource
	}
	var kind SourceKind
	switch {
	case relativePath == "sessions" || strings.HasPrefix(relativePath, "sessions"+string(filepath.Separator)):
		kind = SourceKindSession
	case relativePath == "archived_sessions" || strings.HasPrefix(relativePath, "archived_sessions"+string(filepath.Separator)):
		kind = SourceKindArchivedSession
	default:
		return Snapshot{}, ErrUnsafeSource
	}

	if root == nil {
		root, err = discoverer.filesystem.OpenRoot(discoverer.home, true)
		if err != nil {
			return Snapshot{}, fmt.Errorf("%w: %v", ErrHomeChanged, err)
		}
		defer func() { _ = root.Close() }()
		if !samePersistentRootIdentity(root.Identity(), discoverer.rootIdentity) {
			return Snapshot{}, ErrHomeChanged
		}
	}
	previousByID := make(map[string]Snapshot)
	if previous != nil {
		if err := validateSnapshotForHome(discoverer.home, *previous); err != nil || previous.Path != absolutePath {
			return Snapshot{}, ErrInvalidSnapshot
		}
		previousByID[previous.SourceFileID] = *previous
	}
	result := DiscoveryResult{}
	if err := discoverer.probePath(root, relativePath, absolutePath, kind, previousByID, &result); err != nil {
		return Snapshot{}, err
	}
	if len(result.Snapshots) != 1 {
		return Snapshot{}, ErrChangedDuringScan
	}
	return result.Snapshots[0], nil
}

// Unchanged performs a metadata-only identity check for the zero-content-read
// refresh fast path. Any metadata difference returns false so callers can fall
// back to Inspect and its bounded prefix proof.
func (discoverer *Discoverer) Unchanged(
	ctx context.Context,
	absolutePath string,
	previous Snapshot,
) (bool, error) {
	if discoverer == nil || discoverer.filesystem == nil || ctx == nil {
		return false, ErrInvalidHome
	}
	root, err := discoverer.filesystem.OpenRoot(discoverer.home, true)
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrHomeChanged, err)
	}
	defer func() { _ = root.Close() }()
	if !samePersistentRootIdentity(root.Identity(), discoverer.rootIdentity) {
		return false, ErrHomeChanged
	}
	return discoverer.unchangedWithRoot(ctx, absolutePath, previous, root)
}

func (discoverer *Discoverer) unchangedWithRoot(
	ctx context.Context,
	absolutePath string,
	previous Snapshot,
	root scanRoot,
) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	absolutePath = filepath.Clean(absolutePath)
	if err := validateSnapshotForHome(discoverer.home, previous); err != nil ||
		previous.Path != absolutePath || !pathWithin(discoverer.home, absolutePath) {
		return false, ErrInvalidSnapshot
	}
	relativePath, err := filepath.Rel(discoverer.home, absolutePath)
	if err != nil || filepath.IsAbs(relativePath) {
		return false, ErrUnsafeSource
	}
	metadata, err := root.Metadata(relativePath)
	if err != nil {
		return false, err
	}
	fingerprint := previous.Fingerprint
	return metadata.regular && metadata.deviceID == fingerprint.DeviceID && metadata.inode == fingerprint.Inode &&
		metadata.sizeBytes == fingerprint.SizeBytes && metadata.mtimeNS == fingerprint.MTimeNS, nil
}

// DiscoverAgainst additionally proves the current prefix at each prior
// snapshot's prefix length. The proof lets reconcile distinguish a short-file
// append from a rewrite followed by growth without retaining source bytes.
func (discoverer *Discoverer) DiscoverAgainst(
	ctx context.Context,
	previous []Snapshot,
) (DiscoveryResult, error) {
	if discoverer == nil || discoverer.filesystem == nil {
		return DiscoveryResult{}, ErrInvalidHome
	}
	previousByID, _, err := indexSnapshots(discoverer.home, previous)
	if err != nil {
		return DiscoveryResult{}, err
	}
	return discoverer.discover(ctx, previousByID)
}

func (discoverer *Discoverer) discover(
	ctx context.Context,
	previousByID map[string]Snapshot,
) (DiscoveryResult, error) {
	if discoverer == nil || discoverer.filesystem == nil {
		return DiscoveryResult{}, ErrInvalidHome
	}
	if err := ctx.Err(); err != nil {
		return DiscoveryResult{}, err
	}
	root, err := discoverer.filesystem.OpenRoot(discoverer.home, true)
	if err != nil {
		return DiscoveryResult{}, fmt.Errorf("%w: %v", ErrHomeChanged, err)
	}
	defer func() { _ = root.Close() }()
	if !samePersistentRootIdentity(root.Identity(), discoverer.rootIdentity) {
		return DiscoveryResult{}, ErrHomeChanged
	}

	result := DiscoveryResult{}
	roots := []struct {
		relativePath string
		kind         SourceKind
	}{
		{relativePath: "sessions", kind: SourceKindSession},
		{relativePath: "archived_sessions", kind: SourceKindArchivedSession},
	}
	for _, sourceRoot := range roots {
		if err := discoverer.scanDirectory(
			ctx, root, sourceRoot.relativePath, sourceRoot.kind, previousByID, &result, true,
		); err != nil {
			return DiscoveryResult{}, err
		}
	}
	if err := discoverer.scanRootFile(
		ctx, root, "session_index.jsonl", SourceKindSessionIndex, previousByID, &result,
	); err != nil {
		return DiscoveryResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return DiscoveryResult{}, err
	}

	result = removeDuplicateIdentities(result)
	sort.Slice(result.Snapshots, func(left, right int) bool {
		return result.Snapshots[left].Path < result.Snapshots[right].Path
	})
	sort.Slice(result.Issues, func(left, right int) bool {
		if result.Issues[left].Path != result.Issues[right].Path {
			return result.Issues[left].Path < result.Issues[right].Path
		}
		return result.Issues[left].Code < result.Issues[right].Code
	})
	return result, nil
}

func (discoverer *Discoverer) scanDirectory(
	ctx context.Context,
	root scanRoot,
	relativeRoot string,
	kind SourceKind,
	previousByID map[string]Snapshot,
	result *DiscoveryResult,
	allowMissing bool,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := discoverer.safePath(relativeRoot)
	if err != nil {
		return err
	}
	entries, err := root.ReadDir(relativeRoot)
	if errors.Is(err, fs.ErrNotExist) {
		if allowMissing {
			return nil
		}
		result.Issues = append(result.Issues, issueFromError(path, IssueScopeSubtree, err))
		return nil
	}
	if err != nil {
		result.Issues = append(result.Issues, issueFromError(path, IssueScopeSubtree, err))
		return nil
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		childRelative := filepath.Join(relativeRoot, entry.Name())
		childPath, err := discoverer.safePath(childRelative)
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			result.Issues = append(result.Issues, DiscoveryIssue{
				Path: childPath, Code: DiscoveryIssueUnsafeSymlink, Scope: IssueScopeSubtree,
			})
			continue
		}
		if entry.IsDir() {
			if err := discoverer.scanDirectory(
				ctx, root, childRelative, kind, previousByID, result, false,
			); err != nil {
				return err
			}
			continue
		}
		if filepath.Ext(entry.Name()) != ".jsonl" {
			continue
		}
		_ = discoverer.probePath(root, childRelative, childPath, kind, previousByID, result)
	}
	return nil
}

func (discoverer *Discoverer) scanRootFile(
	ctx context.Context,
	root scanRoot,
	relativePath string,
	kind SourceKind,
	previousByID map[string]Snapshot,
	result *DiscoveryResult,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := discoverer.safePath(relativePath)
	if err != nil {
		return err
	}
	issueCount := len(result.Issues)
	probeErr := discoverer.probePath(root, relativePath, path, kind, previousByID, result)
	if errors.Is(probeErr, fs.ErrNotExist) {
		result.Issues = result.Issues[:issueCount]
	}
	return nil
}

func (discoverer *Discoverer) probePath(
	root scanRoot,
	relativePath string,
	absolutePath string,
	kind SourceKind,
	previousByID map[string]Snapshot,
	result *DiscoveryResult,
) error {
	probe, err := root.Probe(relativePath, PrefixLimitBytes)
	if err != nil {
		result.Issues = append(result.Issues, issueFromError(absolutePath, IssueScopeExact, err))
		return err
	}
	defer clear(probe.prefix)
	prefixHash := sha256.Sum256(probe.prefix)
	fingerprint := buildFingerprint(
		probe.deviceID, probe.inode, probe.sizeBytes, probe.mtimeNS,
		int64(len(probe.prefix)), hex.EncodeToString(prefixHash[:]),
	)
	sourceID := sourceFileID(ProviderCodex, probe.deviceID, probe.inode)
	snapshot := Snapshot{
		SourceFileID: sourceID, Provider: ProviderCodex, Kind: kind,
		Path: absolutePath, Fingerprint: fingerprint,
	}
	if previous, found := previousByID[sourceID]; found &&
		previous.Fingerprint.PrefixBytes <= int64(len(probe.prefix)) {
		comparisonHash := sha256.Sum256(probe.prefix[:previous.Fingerprint.PrefixBytes])
		snapshot.Comparison = &PrefixComparison{
			PrefixBytes:  previous.Fingerprint.PrefixBytes,
			PrefixSHA256: hex.EncodeToString(comparisonHash[:]),
		}
	}
	result.Snapshots = append(result.Snapshots, snapshot)
	return nil
}

func (discoverer *Discoverer) safePath(relativePath string) (string, error) {
	if filepath.IsAbs(relativePath) {
		return "", ErrUnsafeHome
	}
	path := filepath.Clean(filepath.Join(discoverer.home, relativePath))
	if !pathWithin(discoverer.home, path) {
		return "", ErrUnsafeHome
	}
	return path, nil
}

func pathWithin(root, candidate string) bool {
	relativePath, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return relativePath == "." || (relativePath != ".." && !filepath.IsAbs(relativePath) &&
		len(relativePath) > 0 && relativePath[:1] != string(filepath.Separator) &&
		!(len(relativePath) >= 3 && relativePath[:3] == ".."+string(filepath.Separator)))
}

func removeDuplicateIdentities(result DiscoveryResult) DiscoveryResult {
	indicesByID := make(map[string][]int, len(result.Snapshots))
	for index, snapshot := range result.Snapshots {
		indicesByID[snapshot.SourceFileID] = append(indicesByID[snapshot.SourceFileID], index)
	}
	duplicate := make(map[int]struct{})
	for _, indices := range indicesByID {
		if len(indices) < 2 {
			continue
		}
		for _, index := range indices {
			duplicate[index] = struct{}{}
			result.Issues = append(result.Issues, DiscoveryIssue{
				Path: result.Snapshots[index].Path, SourceFileID: result.Snapshots[index].SourceFileID,
				Code: DiscoveryIssueDuplicateIdentity, Scope: IssueScopeExact, Retryable: true,
			})
		}
	}
	if len(duplicate) == 0 {
		return result
	}
	filtered := make([]Snapshot, 0, len(result.Snapshots)-len(duplicate))
	for index, snapshot := range result.Snapshots {
		if _, found := duplicate[index]; !found {
			filtered = append(filtered, snapshot)
		}
	}
	result.Snapshots = filtered
	return result
}

func issueFromError(path string, scope IssueScope, err error) DiscoveryIssue {
	issue := DiscoveryIssue{Path: filepath.Clean(path), Scope: scope, Retryable: true}
	switch {
	case errors.Is(err, fs.ErrPermission):
		issue.Code = DiscoveryIssuePermission
	case errors.Is(err, ErrUnsafeSource):
		issue.Code = DiscoveryIssueUnsafeSymlink
		issue.Retryable = false
	case errors.Is(err, ErrChangedDuringScan), errors.Is(err, fs.ErrNotExist):
		issue.Code = DiscoveryIssueChangedDuringScan
	case errors.Is(err, ErrUnsupportedFile):
		issue.Code = DiscoveryIssueUnsupportedFile
	default:
		issue.Code = DiscoveryIssueIO
	}
	return issue
}
