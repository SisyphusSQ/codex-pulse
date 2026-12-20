package appserver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	defaultThreadPageSize = 100
	maxThreadNameBytes    = 4096
)

type RPC interface {
	Call(ctx context.Context, method string, params any, result any) error
}

type ThreadListerOptions struct {
	PageSize        int
	DiscoverSpawned bool
}

type ThreadLister struct {
	rpc             RPC
	pageSize        int
	discoverSpawned bool
}

type ThreadMetadata struct {
	Origin      string  `json:"origin,omitempty"`
	SessionID   string  `json:"session_id"`
	ParentID    string  `json:"parent_id,omitempty"`
	Name        *string `json:"name,omitempty"`
	CWD         string  `json:"cwd"`
	CreatedAtMS int64   `json:"created_at_ms"`
	UpdatedAtMS int64   `json:"updated_at_ms"`
	RecencyAtMS *int64  `json:"recency_at_ms,omitempty"`
	RolloutPath *string `json:"rollout_path,omitempty"`
}

type MetadataDiagnostic struct {
	Code          string `json:"code"`
	ThreadOrdinal int    `json:"thread_ordinal"`
}

type ThreadList struct {
	Threads     []ThreadMetadata     `json:"threads"`
	Diagnostics []MetadataDiagnostic `json:"diagnostics,omitempty"`
}

type threadListParams struct {
	Cursor           string `json:"cursor,omitempty"`
	Limit            int    `json:"limit"`
	SortKey          string `json:"sortKey"`
	UseStateDBOnly   bool   `json:"useStateDbOnly"`
	AncestorThreadID string `json:"ancestorThreadId,omitempty"`
	Archived         bool   `json:"archived"`
}

type threadListResult struct {
	Data       []threadRecord `json:"data"`
	NextCursor *string        `json:"nextCursor"`
}

type threadRecord struct {
	ParentID  string  `json:"parentThreadId"`
	ID        string  `json:"id"`
	Name      *string `json:"name"`
	Preview   string  `json:"preview"`
	CWD       string  `json:"cwd"`
	CreatedAt int64   `json:"createdAt"`
	UpdatedAt int64   `json:"updatedAt"`
	RecencyAt *int64  `json:"recencyAt"`
	Path      *string `json:"path"`
}

func NewThreadLister(rpc RPC, options ThreadListerOptions) *ThreadLister {
	pageSize := options.PageSize
	if pageSize <= 0 {
		pageSize = defaultThreadPageSize
	}
	return &ThreadLister{rpc: rpc, pageSize: pageSize, discoverSpawned: options.DiscoverSpawned}
}

func (lister *ThreadLister) List(ctx context.Context, confirmedHome string) (ThreadList, error) {
	if lister == nil || lister.rpc == nil || lister.pageSize <= 0 {
		return ThreadList{}, errors.New("invalid thread lister")
	}
	canonicalHome, err := canonicalConfirmedHome(confirmedHome)
	if err != nil {
		return ThreadList{}, err
	}

	var output ThreadList
	threadIndexes := make(map[string]int)
	for _, archived := range []bool{false, true} {
		if err := lister.list(ctx, canonicalHome, archived, "", &output, threadIndexes); err != nil {
			return ThreadList{}, err
		}
	}
	if lister.discoverSpawned {
		rootCount := len(output.Threads)
		found, err := listSpawned(ctx, canonicalHome, &output, threadIndexes)
		if err != nil {
			return ThreadList{}, err
		}
		if !found {
			roots := output.Threads[:rootCount]
			for _, root := range roots {
				for _, archived := range []bool{false, true} {
					if err := lister.list(ctx, canonicalHome, archived, root.SessionID, &output, threadIndexes); err != nil {
						return ThreadList{}, err
					}
				}
			}
		}
	}
	if lister.discoverSpawned {
		visited := map[string]bool{}
		for _, t := range output.Threads {
			var path []string
			for id := t.SessionID; id != ""; {
				if done, ok := visited[id]; ok {
					if !done {
						return ThreadList{}, errors.New("cyclic Codex spawn relation")
					}
					break
				}
				index, ok := threadIndexes[id]
				if !ok {
					output.Diagnostics = append(output.Diagnostics, MetadataDiagnostic{Code: "spawn_parent_unresolved", ThreadOrdinal: threadIndexes[t.SessionID]})
					break
				}
				visited[id] = false
				path = append(path, id)
				id = output.Threads[index].ParentID
			}
			for _, id := range path {
				visited[id] = true
			}
		}
	}
	return output, nil
}

func (lister *ThreadLister) list(ctx context.Context, canonicalHome string, archived bool, ancestor string, output *ThreadList, threadIndexes map[string]int) error {
	cursor := ""
	seenCursors := make(map[string]struct{})
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var response threadListResult
		err := lister.rpc.Call(ctx, "thread/list", threadListParams{
			Cursor: cursor, Limit: lister.pageSize, SortKey: "recency_at", UseStateDBOnly: true, Archived: archived, AncestorThreadID: ancestor,
		}, &response)
		if err != nil {
			return fmt.Errorf("list App Server threads (archived=%t): %w", archived, err)
		}
		for _, thread := range response.Data {
			if ancestor != "" && thread.ParentID == "" {
				return errors.New("App Server did not return a descendant")
			}
			if ancestor == "" {
				thread.ParentID = ""
			} // Ordinary forks can also have a parent thread.
			addThread(canonicalHome, thread, output, threadIndexes)
		}
		if response.NextCursor == nil || *response.NextCursor == "" {
			return nil
		}
		if _, exists := seenCursors[*response.NextCursor]; exists {
			return errors.New("thread/list returned a repeated cursor")
		}
		seenCursors[*response.NextCursor] = struct{}{}
		cursor = *response.NextCursor
	}
}

func canonicalConfirmedHome(confirmedHome string) (string, error) {
	confirmedHome, err := normalizeMetadataPath(confirmedHome)
	if err != nil {
		return "", err
	}
	canonicalHome, err := filepath.EvalSymlinks(confirmedHome)
	if err != nil {
		return "", fmt.Errorf("confirm Codex Home: %w", err)
	}
	canonicalHome, err = filepath.Abs(canonicalHome)
	if err != nil {
		return "", fmt.Errorf("canonicalize Codex Home: %w", err)
	}
	return normalizeMetadataPath(canonicalHome)
}

func normalizeThread(thread threadRecord, canonicalHome string, ordinal int) (ThreadMetadata, []MetadataDiagnostic, bool) {
	if thread.ID == "" || len(thread.ID) > 4096 || !utf8.ValidString(thread.ID) ||
		thread.CreatedAt <= 0 || thread.UpdatedAt <= 0 ||
		thread.CreatedAt > math.MaxInt64/1000 || thread.UpdatedAt > math.MaxInt64/1000 {
		return ThreadMetadata{}, []MetadataDiagnostic{{Code: "invalid_thread_metadata", ThreadOrdinal: ordinal}}, false
	}
	metadata := ThreadMetadata{
		SessionID: thread.ID, ParentID: thread.ParentID,
		CWD:         thread.CWD,
		CreatedAtMS: thread.CreatedAt * 1000,
		UpdatedAtMS: thread.UpdatedAt * 1000,
	}
	var diagnostics []MetadataDiagnostic
	if thread.Name != nil {
		trimmed := strings.TrimSpace(*thread.Name)
		if trimmed != "" && len(trimmed) <= maxThreadNameBytes && utf8.ValidString(trimmed) {
			metadata.Name = &trimmed
		} else {
			diagnostics = append(diagnostics, MetadataDiagnostic{Code: "invalid_thread_name", ThreadOrdinal: ordinal})
		}
	}
	if thread.RecencyAt != nil {
		if *thread.RecencyAt > 0 && *thread.RecencyAt <= math.MaxInt64/1000 {
			value := *thread.RecencyAt * 1000
			metadata.RecencyAtMS = &value
		} else {
			diagnostics = append(diagnostics, MetadataDiagnostic{Code: "invalid_thread_recency", ThreadOrdinal: ordinal})
		}
	}
	if thread.Path != nil && *thread.Path != "" {
		path, code := validatedRolloutPath(canonicalHome, *thread.Path)
		if code == "" {
			metadata.RolloutPath = &path
		} else {
			diagnostics = append(diagnostics, MetadataDiagnostic{Code: code, ThreadOrdinal: ordinal})
		}
	}
	return metadata, diagnostics, true
}

func validatedRolloutPath(canonicalHome, candidate string) (string, string) {
	canonicalHome, err := normalizeMetadataPath(canonicalHome)
	if err != nil {
		return "", "rollout_path_invalid"
	}
	candidate, err = normalizeMetadataPath(candidate)
	if err != nil {
		return "", "rollout_path_invalid"
	}
	if !filepath.IsAbs(candidate) || !(strings.HasSuffix(candidate, ".jsonl") || strings.HasSuffix(candidate, ".jsonl.zst")) {
		return "", "rollout_path_invalid"
	}
	canonicalCandidate, err := filepath.EvalSymlinks(candidate)
	if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(candidate, ".jsonl") {
		// 先核对现存父目录的物理身份，兼容 macOS /var -> /private/var，
		// 但不在 Home 外探测同名压缩副本。
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(candidate))
		if parentErr != nil {
			return "", "rollout_path_unavailable"
		}
		relative, relErr := filepath.Rel(canonicalHome, parent)
		if relErr != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return "", "rollout_path_outside_home"
		}
		canonicalCandidate, err = filepath.EvalSymlinks(candidate + ".zst")
	}
	if err != nil {
		return "", "rollout_path_unavailable"
	}
	canonicalCandidate, err = filepath.Abs(canonicalCandidate)
	if err != nil {
		return "", "rollout_path_invalid"
	}
	canonicalCandidate, err = normalizeMetadataPath(canonicalCandidate)
	if err != nil {
		return "", "rollout_path_invalid"
	}
	relative, err := filepath.Rel(canonicalHome, canonicalCandidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "rollout_path_outside_home"
	}
	return canonicalCandidate, ""
}

func addThread(canonicalHome string, thread threadRecord, output *ThreadList, threadIndexes map[string]int) {
	ordinal := len(output.Threads)
	index, seen := threadIndexes[thread.ID]
	if seen {
		ordinal = index
	}
	metadata, diagnostics, ok := normalizeThread(thread, canonicalHome, ordinal)
	output.Diagnostics = append(output.Diagnostics, diagnostics...)
	if !ok {
		return
	}
	// 归档发生在两次分页之间时，同一会话可同时出现，后读到的可用路径优先。
	if seen {
		if metadata.ParentID != "" {
			output.Threads[index].ParentID = metadata.ParentID
		}
		if metadata.RolloutPath != nil {
			metadata.ParentID = output.Threads[index].ParentID
			output.Threads[index] = metadata
		}
		return
	}
	threadIndexes[thread.ID] = ordinal
	output.Threads = append(output.Threads, metadata)
}
