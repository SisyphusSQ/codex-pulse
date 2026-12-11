package opencodeprovider

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"regexp"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

var (
	errUnsupportedSchema = errors.New("unsupported opencode database schema")
	identityPattern      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)
	modelPattern         = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/+@-]{0,127}$`)
)

type session struct {
	forkParent       string
	boundaryType     string
	boundaryID       string
	boundarySequence sql.NullInt64
	cumulative       int64
	recorded         int64
}

// SQLite extracts the metadata at the read boundary. No row payload crosses into Go.
const sessionSQL = `
SELECT s.id,COALESCE(s.fork_session_id,''),
       COALESCE(json_extract(IIF(json_valid(s.fork_boundary),s.fork_boundary,NULL),'$.type'),''),
       COALESCE(json_extract(IIF(json_valid(s.fork_boundary),s.fork_boundary,NULL),'$.messageID'),''),
       boundary.seq,s.tokens_input+s.tokens_output+s.tokens_reasoning+s.tokens_cache_read+s.tokens_cache_write
FROM session_v2 s
LEFT JOIN session_message boundary ON boundary.session_id=s.fork_session_id
 AND boundary.id=json_extract(IIF(json_valid(s.fork_boundary),s.fork_boundary,NULL),'$.messageID')
`

const messageSQL = `
WITH selected AS (
 SELECT id,session_id,seq,type,time_created,time_updated,json_valid(data) AS valid,
        IIF(json_valid(data), data, NULL) AS metadata
 FROM session_message WHERE type IN ('assistant','compaction')
)
SELECT id,session_id,seq,type,time_created,time_updated,valid,
       CASE WHEN json_type(metadata,'$.time.created')='integer' THEN json_extract(metadata,'$.time.created') END,
       json_type(metadata,'$.time.completed')='integer',
       CASE WHEN json_type(metadata,'$.status')='text' THEN json_extract(metadata,'$.status') END,
       CASE WHEN json_type(metadata,'$.model.providerID')='text' THEN json_extract(metadata,'$.model.providerID') END,
       CASE WHEN json_type(metadata,'$.model.id')='text' THEN json_extract(metadata,'$.model.id') END,
       json_type(metadata,'$.tokens')='object' AND %s,
       CASE WHEN json_type(metadata,'$.tokens.input')='integer' THEN json_extract(metadata,'$.tokens.input') END,
       CASE WHEN json_type(metadata,'$.tokens.output')='integer' THEN json_extract(metadata,'$.tokens.output') END,
       CASE WHEN json_type(metadata,'$.tokens.reasoning')='integer' THEN json_extract(metadata,'$.tokens.reasoning') END,
       CASE WHEN json_type(metadata,'$.tokens.cache.read')='integer' THEN json_extract(metadata,'$.tokens.cache.read') END,
       CASE WHEN json_type(metadata,'$.tokens.cache.write')='integer' THEN json_extract(metadata,'$.tokens.cache.write') END
FROM selected
`

func readSource(ctx context.Context, path, sourceID string) ([]store.OpenCodeUsage, int64, bool, error) {
	database, tx, err := platformfs.OpenReadOnlySQLite(ctx, path)
	if err != nil {
		return nil, 0, false, err
	}
	defer database.Close()
	defer tx.Rollback()

	if !platformfs.HasColumns(ctx, tx, "session_v2", "fork_session_id", "fork_boundary", "tokens_cache_write") ||
		!platformfs.HasColumns(ctx, tx, "session_message", "seq", "data", "time_updated") {
		return nil, 0, false, errUnsupportedSchema
	}
	sessions, err := readSessions(ctx, tx)
	if err != nil {
		return nil, 0, false, err
	}
	// V1 forks copied prior usage under new message IDs without a boundary.
	// Keep identifiable V1 imports unknown, including in sessions resumed in V2.
	nativeMessage := "1"
	if platformfs.HasColumns(ctx, tx, "message", "id", "session_id") {
		nativeMessage = `NOT EXISTS (SELECT 1 FROM message v1
			WHERE v1.id = selected.id AND v1.session_id = selected.session_id)`
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(messageSQL, nativeMessage))
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()
	var usage []store.OpenCodeUsage
	authoritative := true
	for rows.Next() {
		var (
			id, sessionID, kind            string
			sequence, written, updated     int64
			valid                          bool
			completed, hasTokens           sql.NullBool
			created                        sql.NullInt64
			status, modelProvider, modelID sql.NullString
			buckets                        [5]sql.NullInt64
		)
		if err := rows.Scan(&id, &sessionID, &sequence, &kind, &written, &updated, &valid, &created, &completed,
			&status, &modelProvider, &modelID, &hasTokens, &buckets[0], &buckets[1], &buckets[2], &buckets[3], &buckets[4]); err != nil {
			return nil, 0, false, err
		}
		parent := sessions[sessionID]
		if parent == nil || !identityPattern.MatchString(id) || !identityPattern.MatchString(sessionID) {
			authoritative = false
			continue
		}
		if parent.forkParent != "" {
			if !parent.boundarySequence.Valid || (parent.boundaryType != "before" && parent.boundaryType != "through") {
				authoritative = false
				continue
			}
			if sequence < parent.boundarySequence.Int64 || (sequence == parent.boundarySequence.Int64 && parent.boundaryType == "through") {
				continue
			}
		}
		if !valid {
			authoritative = false
			continue
		}
		if kind == "assistant" && !completed.Bool || kind == "compaction" && status.String == "running" {
			continue
		}
		fact := store.OpenCodeUsage{
			SourceID: sourceID, SessionID: opaqueID(sessionID), ID: opaqueID(id),
			UpdatedAtMS: updated,
		}
		if created.Valid && created.Int64 > 0 && created.Int64 <= basequery.JavaScriptMaxSafeInteger &&
			(kind != "compaction" || updated > written) {
			fact.OccurredAtMS = created.Int64
		}
		if validModelLabel(modelProvider.String) && validModelLabel(modelID.String) {
			fact.ModelProvider, fact.ModelID = modelProvider.String, modelID.String
		}
		if hasTokens.Bool {
			total, ok := tokenTotal(buckets)
			if !ok {
				authoritative = false
				continue
			}
			fact.Known = fact.OccurredAtMS != 0
			fact.Input, fact.Output, fact.Reasoning = buckets[0].Int64, buckets[1].Int64, buckets[2].Int64
			fact.CacheRead, fact.CacheWrite = buckets[3].Int64, buckets[4].Int64
			if fact.Known {
				parent.recorded += total
			}
		}
		usage = append(usage, fact)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, false, err
	}

	var unassigned int64
	for _, value := range sessions {
		unassigned += max(0, value.cumulative-value.recorded)
	}
	return usage, unassigned, authoritative, nil
}

func readSessions(ctx context.Context, tx *sql.Tx) (map[string]*session, error) {
	rows, err := tx.QueryContext(ctx, sessionSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]*session)
	for rows.Next() {
		var id string
		value := new(session)
		if err := rows.Scan(&id, &value.forkParent, &value.boundaryType, &value.boundaryID,
			&value.boundarySequence, &value.cumulative); err != nil {
			return nil, err
		}
		result[id] = value
	}
	return result, rows.Err()
}

func validModelLabel(value string) bool {
	return modelPattern.MatchString(value) && !reportingv1.OpenCodeModelContainsPath(value)
}

func tokenTotal(buckets [5]sql.NullInt64) (int64, bool) {
	var total int64
	for _, bucket := range buckets {
		if !bucket.Valid || bucket.Int64 < 0 || bucket.Int64 > basequery.JavaScriptMaxSafeInteger-total {
			return 0, false
		}
		total += bucket.Int64
	}
	return total, true
}

func opaqueID(value string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}
