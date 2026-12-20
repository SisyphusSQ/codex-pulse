package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"gorm.io/gorm"

	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

// 测试 EnsureApplicationSchema 在空库中原子创建全部 core/runtime STRICT 表。
func TestEnsureApplicationSchemaCreatesStrictRuntimeTables(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	if err := NewRepository(database).EnsureApplicationSchema(context.Background()); err != nil {
		t.Fatalf("EnsureApplicationSchema() error = %v", err)
	}

	wantTables := []string{
		"agent_provider_snapshots",
		"agent_provider_sources",
		"agy_capacity_catalogs",
		"agy_quota_observations",
		"agy_quota_snapshots",
		"agy_session_lineage",
		"agy_sessions",
		"agy_usage_events",
		"api_subscription_balance_observations",
		"api_subscription_quota_observations",
		"app_runtime_samples",
		"bootstrap_jobs",
		"bootstrap_plan_items",
		"codex_account_binding",
		"codex_account_scope_key",
		"codex_account_scopes",
		"codex_export_changes",
		"codex_paid_credits",
		"codex_quota_history_association_generations",
		"codex_quota_history_associations",
		"codex_subscription_detected_accounts",
		"codex_subscription_links",
		"codex_subscription_manual_entries",
		"cost_rollup_generations",
		"cursor_ai_edit_events",
		"cursor_dashboard_quota_observations",
		"cursor_dashboard_snapshots",
		"cursor_dashboard_usage_events",
		"cursor_request_events",
		"cursor_session_lineage",
		"cursor_sessions",
		"cursor_tool_events",
		"cursor_usage_events",
		"dsh_missing_usage_requests",
		"dsh_session_lineage",
		"dsh_sessions",
		"dsh_tool_events",
		"dsh_usage_events",
		"grok_billing_quota_observations",
		"grok_billing_snapshots",
		"grok_session_lineage",
		"grok_sessions",
		"grok_tool_events",
		"grok_usage_events",
		"health_events",
		"job_runs",
		"light_index_state",
		"light_invocation_events",
		"light_sessions",
		"light_token_append_targets",
		"light_token_daily",
		"light_token_scans",
		"light_token_timed",
		"light_turn_events",
		"live_scan_jobs",
		"model_prices",
		"model_usage_daily",
		"opencode_sources",
		"opencode_usage",
		"parser_checkpoints",
		"parser_diagnostics",
		"pricing_catalog_metadata",
		"pricing_versions",
		"project_usage_daily",
		"projects",
		"quota_arbitration_evidence",
		"quota_current",
		"quota_observation_receipts",
		"quota_observations",
		"quota_revisions",
		"reset_credit_snapshots",
		"reset_credits",
		"scheduler_cycles",
		"scheduler_lifecycle",
		"scheduler_retry_states",
		"scheduler_tasks",
		"schema_migrations",
		"session_attributions",
		"session_current",
		"session_usage_current",
		"session_usage_rollups",
		"sessions",
		"source_attempts",
		"source_files",
		"source_generation_batches",
		"source_generations",
		"source_refresh_claims",
		"source_refresh_global_fences",
		"source_refresh_schedules",
		"source_state",
		"turn_attributions",
		"turn_costs",
		"turn_usage",
		"turns",
		"usage_daily",
	}
	gotTables, strictByTable, err := applicationTableContract(context.Background(), database)
	if err != nil {
		t.Fatalf("inspect application schema: %v", err)
	}
	if !equalStrings(gotTables, wantTables) {
		t.Fatalf("tables = %v, want %v", gotTables, wantTables)
	}
	for _, table := range wantTables {
		if !strictByTable[table] {
			t.Errorf("table %q is not STRICT", table)
		}
	}
}

// 测试 Runtime Schema 的列、外键、整数价格和索引与冻结 contract 一致。
func TestRuntimeSchemaColumnsForeignKeysAndIndexes(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	if err := NewRepository(database).EnsureApplicationSchema(context.Background()); err != nil {
		t.Fatalf("EnsureApplicationSchema() error = %v", err)
	}

	wantColumns := map[string][]string{
		"agent_provider_snapshots": {
			"provider", "generation", "collected_at_ms",
		},
		"agy_quota_observations": {
			"account_scope", "limit_id", "window_kind", "observed_at_ms", "used_percent", "resets_at_ms",
		},
		"agy_quota_snapshots": {
			"account_scope", "generation", "plan_type", "limit_id", "limit_name", "window_kind",
			"window_minutes", "used_percent", "resets_at_ms", "data_as_of_ms", "updated_at_ms",
		},
		"agy_session_lineage": {
			"session_id", "source_key", "lineage_key", "content_digest", "observed_at_ms",
		},
		"agy_sessions": {
			"id", "provider", "external_session_id", "display_title", "title_source",
			"parent_external_session_id", "session_role", "project_key", "project_display_name",
			"project_source", "created_at_ms", "last_activity_at_ms", "model_key", "request_count",
			"lineage_conflict", "coverage_state", "throughput", "updated_at_ms",
		},
		"agy_usage_events": {
			"event_id", "external_session_id", "step_index", "occurred_at_ms", "model_key",
			"uncached_input_tokens", "cache_read_tokens", "output_tokens", "reasoning_tokens",
			"total_tokens", "cache_read_known", "reasoning_known", "total_known",
			"started_at_ms", "ended_at_ms", "provenance", "updated_at_ms",
		},
		"api_subscription_balance_observations": {
			"service", "credential_epoch", "observed_at_ms", "currency", "is_available",
			"total_balance", "granted_balance", "topped_up_balance",
		},
		"api_subscription_quota_observations": {
			"service", "credential_epoch", "observed_at_ms", "window_kind", "status",
			"used_percent", "remaining_percent", "resets_at_ms",
		},
		"agent_provider_sources": {
			"provider", "source_key", "source_type", "state", "coverage_state", "schema_version",
			"checkpoint_kind", "checkpoint_value", "row_count", "last_attempt_at_ms",
			"last_success_at_ms", "failure_code", "updated_at_ms",
		},
		"app_runtime_samples": {
			"captured_at_ms", "cpu_percent", "cpu_user_ms", "cpu_system_ms", "rss_bytes",
			"peak_rss_bytes", "goroutine_count", "db_bytes", "wal_bytes", "disk_free_bytes",
			"live_queue_depth", "backfill_queue_depth", "oldest_live_wait_ms",
			"oldest_backfill_wait_ms", "query_count", "query_total_micros", "query_max_micros",
			"collector_duration_micros", "dropped_samples",
		},
		"bootstrap_jobs": {
			"job_id", "switch_id", "home_generation", "home_path", "home_device_id", "home_inode",
			"data_store_key", "strategy", "plan_state", "plan_sha256", "phase_progress_current",
			"phase_progress_total", "eta_state", "eta_remaining_ms", "pause_reason",
			"first_screen_ready_at_ms", "reconcile_pass", "reconcile_plan_at_ms",
			"full_history_ready_at_ms", "reconciled_at_ms",
			"reconcile_change_count", "reconcile_issue_count", "updated_at_ms",
		},
		"bootstrap_plan_items": {
			"job_id", "ordinal", "pass", "lane", "tier", "action_kind",
			"previous_source_file_id", "previous_source_kind", "previous_path", "previous_device_id",
			"previous_inode", "previous_size_bytes", "previous_mtime_ns", "previous_prefix_bytes",
			"previous_prefix_sha256", "previous_fingerprint_sha256", "current_source_file_id",
			"current_source_kind", "current_path", "current_device_id", "current_inode",
			"current_size_bytes", "current_mtime_ns", "current_prefix_bytes", "current_prefix_sha256",
			"current_fingerprint_sha256", "state", "source_generation", "progress_current",
			"progress_total", "updated_at_ms",
		},
		"cursor_ai_edit_events": {
			"event_id", "external_session_id", "occurred_at_ms", "model_key", "edit_count",
			"provenance", "updated_at_ms",
		},
		"cursor_dashboard_quota_observations": {
			"provider", "generation", "limit_id", "used_percent", "cycle_start_at_ms",
			"cycle_end_at_ms", "observed_at_ms",
		},
		"cursor_dashboard_snapshots": {
			"provider", "generation", "collected_at_ms", "window_start_ms", "window_end_ms", "billing_cycle_end_ms",
			"plan_total_spend_micros", "plan_included_spend_micros", "plan_bonus_spend_micros",
			"plan_remaining_micros", "plan_limit_micros", "event_count",
		},
		"cursor_dashboard_usage_events": {
			"event_fingerprint", "occurrence_count", "external_session_id", "occurred_at_ms", "model_key",
			"kind", "token_based", "input_tokens", "output_tokens", "cache_write_tokens", "cache_read_tokens",
			"reported_charge_micros", "cursor_token_fee_micros", "updated_at_ms",
		},
		"cursor_request_events": {
			"event_id", "external_session_id", "occurred_at_ms", "provenance", "updated_at_ms",
		},
		"cursor_session_lineage": {
			"session_id", "source_key", "lineage_key", "content_digest", "observed_at_ms",
		},
		"cursor_sessions": {
			"id", "provider", "external_session_id", "project_key", "project_display_name",
			"created_at_ms", "last_activity_at_ms", "model_key", "request_count", "tool_call_count",
			"ai_edit_count", "ai_lines_added", "ai_lines_removed", "lineage_conflict", "coverage_state", "updated_at_ms",
			"display_title", "title_source",
		},
		"cursor_tool_events": {
			"event_id", "external_session_id", "occurred_at_ms", "tool_name", "outcome", "provenance", "updated_at_ms",
		},
		"cursor_usage_events": {
			"event_id", "external_session_id", "occurred_at_ms", "model_key", "input_tokens", "output_tokens",
			"provenance", "updated_at_ms",
		},
		"grok_billing_quota_observations": {
			"provider", "generation", "limit_id", "used_percent", "cycle_start_at_ms",
			"cycle_end_at_ms", "observed_at_ms",
		},
		"grok_billing_snapshots": {
			"provider", "generation", "collected_at_ms", "period_type", "period_start_ms", "period_end_ms",
			"used_percent", "on_demand_used", "on_demand_cap", "prepaid_balance", "subscription_tier",
			"is_unified_billing",
		},
		"dsh_missing_usage_requests": {"session_id", "request_index", "occurred_at_ms"},
		"dsh_session_lineage":        {"session_id", "source_key", "lineage_key", "content_digest", "observed_at_ms"},
		"dsh_sessions":               {"id", "provider", "external_session_id", "throughput", "display_title", "title_source", "project_key", "project_display_name", "created_at_ms", "last_activity_at_ms", "model_key", "request_count", "tool_call_count", "lineage_conflict", "coverage_state", "updated_at_ms"},
		"dsh_tool_events":            {"event_id", "external_session_id", "occurred_at_ms", "tool_name", "outcome", "provenance", "updated_at_ms"},
		"dsh_usage_events":           {"event_id", "external_session_id", "occurred_at_ms", "model_key", "model_provider", "cache_read_known", "cache_write_known", "reasoning_known", "total_known", "started_at_ms", "ended_at_ms", "input_tokens", "output_tokens", "cached_read_tokens", "cache_creation_tokens", "reasoning_tokens", "total_tokens", "reported_cost_micros", "provenance", "updated_at_ms"},
		"grok_session_lineage": {
			"session_id", "source_key", "lineage_key", "content_digest", "observed_at_ms",
		},
		"grok_sessions": {
			"id", "provider", "external_session_id", "display_title", "title_source", "project_key",
			"project_display_name", "created_at_ms", "last_activity_at_ms", "model_key", "request_count",
			"tool_call_count", "lineage_conflict", "coverage_state", "updated_at_ms",
		},
		"grok_tool_events": {
			"event_id", "external_session_id", "occurred_at_ms", "tool_name", "outcome", "provenance", "updated_at_ms",
		},
		"grok_usage_events": {
			"event_id", "external_session_id", "occurred_at_ms", "model_key", "input_tokens", "output_tokens",
			"cached_read_tokens", "cache_creation_tokens", "reasoning_tokens", "total_tokens",
			"reported_cost_micros", "provenance", "updated_at_ms",
		},
		"light_index_state": {
			"state_id", "home_path", "home_device_id", "home_inode", "metadata_generation",
			"metadata_ready_at_ms", "token_scan_generation", "token_scan_state",
			"token_scan_started_at_ms", "token_scan_finished_at_ms", "updated_at_ms",
		},
		"light_invocation_events": {
			"session_id", "generation", "source_offset", "event_ordinal", "observed_at_ms",
			"kind", "name", "source", "outcome", "duration_ms",
		},
		"light_sessions": {
			"session_id", "thread_name", "cwd", "rollout_path", "created_at_ms", "updated_at_ms",
			"recency_at_ms", "metadata_generation", "active_token_generation",
			"pending_token_generation", "scan_state", "row_updated_at_ms", "parent_session_id", "origin",
		},
		"light_token_scans": {
			"session_id", "generation", "rollout_path", "source_file_id", "home_path", "home_device_id", "home_inode",
			"file_device_id", "file_inode", "file_size_bytes", "file_mtime_ns", "prefix_bytes",
			"prefix_sha256", "fingerprint_sha256", "parser_version", "durable_offset", "complete", "input_tokens",
			"cached_input_tokens", "output_tokens", "reasoning_tokens", "latest_event_at_ms",
			"physical_bytes_read", "lines_seen", "candidate_lines", "json_decoded", "state", "updated_at_ms",
			"current_model_key", "current_model_source",
			"last_raw_input_tokens", "last_raw_input_present",
			"last_raw_cached_input_tokens", "last_raw_cached_input_present",
			"last_raw_output_tokens", "last_raw_output_present",
			"last_raw_reasoning_tokens", "last_raw_reasoning_present", "counter_epoch",
		},
		"light_token_daily": {
			"session_id", "generation", "day_start_ms", "input_tokens", "cached_input_tokens",
			"output_tokens", "reasoning_tokens",
		},
		"light_token_timed": {
			"session_id", "generation", "source_offset", "observed_at_ms", "input_tokens",
			"cached_input_tokens", "output_tokens", "reasoning_tokens", "model_key", "model_source", "inclusive_reasoning", "prior_usage",
		},
		"light_turn_events": {
			"session_id", "generation", "source_offset", "kind", "turn_id", "at_ms", "time_source", "started_at_ms", "duration_ms", "output_delta", "output_observed",
		},
		"live_scan_jobs": {
			"job_id", "request_id", "home_generation", "home_path", "home_device_id", "home_inode",
			"action_kind", "previous_source_file_id", "previous_source_kind", "previous_path",
			"previous_device_id", "previous_inode", "previous_size_bytes", "previous_mtime_ns",
			"previous_prefix_bytes", "previous_prefix_sha256", "previous_fingerprint_sha256",
			"current_source_file_id", "current_source_kind", "current_path", "current_device_id",
			"current_inode", "current_size_bytes", "current_mtime_ns", "current_prefix_bytes",
			"current_prefix_sha256", "current_fingerprint_sha256", "updated_at_ms",
		},
		"scheduler_tasks": {
			"task_id", "dedupe_key", "target_kind", "admission_target_id", "target_id",
			"home_generation", "lane", "admission_service_class", "service_class", "state",
			"queue_order_ms", "enqueued_at_ms", "first_started_at_ms",
			"last_started_at_ms", "finished_at_ms", "files_processed", "bytes_processed",
			"slice_count", "last_error_class", "updated_at_ms",
		},
		"scheduler_cycles": {
			"commit_order", "cycle_id", "task_id", "lane", "selection_reason", "stop_reason", "outcome",
			"budget_files", "budget_bytes", "budget_active_ms", "consumed_files", "consumed_bytes",
			"active_ms", "live_depth", "backfill_depth", "oldest_live_wait_ms",
			"oldest_backfill_wait_ms", "started_at_ms", "finished_at_ms",
		},
		"scheduler_lifecycle": {
			"control_key", "home_generation", "user_pause_scope", "system_state", "transition",
			"source_state", "last_event_id", "revision", "updated_at_ms",
		},
		"scheduler_retry_states": {
			"task_id", "disposition", "failure_count", "last_error_class", "next_retry_at_ms",
			"recovery_action", "revision", "updated_at_ms",
		},
		"source_files": {
			"source_file_id", "provider", "session_id", "current_path", "device_id",
			"inode", "size_bytes", "mtime_ns", "parsed_offset", "parser_version",
			"active_generation", "state", "last_scanned_at_ms", "last_error_class", "updated_at_ms",
		},
		"source_state": {
			"source_instance_id", "source_type", "scope_key", "last_attempt_at_ms",
			"last_success_at_ms", "next_due_at_ms", "consecutive_failures",
			"last_error_class", "freshness_state", "cursor_version", "updated_at_ms", "last_failure_code",
		},
		"source_attempts": {
			"request_id", "source_instance_id", "started_at_ms", "finished_at_ms",
			"outcome", "http_status", "error_class", "payload_sha256", "failure_code",
			"attempt_count", "response_bytes", "retry_at_ms", "binding_generation",
		},
		"light_token_append_targets": {
			"session_id", "generation", "file_size_bytes", "file_mtime_ns",
			"prefix_bytes", "prefix_sha256", "fingerprint_sha256", "updated_at_ms",
		},
		"job_runs": {
			"job_id", "job_type", "requested_by", "priority", "state", "phase",
			"source_file_id", "resume_of_job_id", "created_at_ms", "started_at_ms",
			"finished_at_ms", "progress_current", "progress_total", "resume_generation", "resume_offset",
			"error_class", "updated_at_ms", "resume_consumed_by_job_id",
		},
		"health_events": {
			"event_id", "fingerprint", "domain", "severity", "code", "source_file_id",
			"job_id", "error_class", "first_seen_at_ms", "last_seen_at_ms",
			"resolved_at_ms", "occurrence_count", "updated_at_ms",
		},
		"pricing_versions": {
			"pricing_version", "source", "currency", "effective_from_ms", "created_at_ms",
		},
		"model_prices": {
			"pricing_version", "match_kind", "model_pattern", "priority",
			"input_micros_per_million", "cached_input_micros_per_million",
			"output_micros_per_million",
		},
		"quota_observations": {
			"observation_id", "account_scope", "source", "limit_id", "limit_name", "window_kind",
			"used_percent", "window_minutes", "resets_at_ms", "plan_type", "validity",
			"rejection_reason", "first_observed_at_ms", "last_observed_at_ms", "sample_count",
			"request_id", "session_id", "source_file_id", "first_source_generation", "first_source_offset",
			"source_generation", "source_offset",
		},
		"quota_observation_receipts": {
			"observation_id", "segment_observation_id", "sample_sha256",
		},
		"codex_export_changes": {"revision", "session_id"},
		"quota_revisions":      {"domain", "revision"},
		"quota_current": {
			"account_scope", "window_kind", "limit_id", "observation_id", "effective_used_percent",
			"window_minutes", "resets_at_ms", "window_generation", "selected_source", "freshness_state",
			"conflict_state", "fresh_until_ms", "last_success_at_ms", "last_attempt_at_ms",
			"rule_version", "explanation_code", "evaluated_at_ms",
		},
		"quota_arbitration_evidence": {
			"account_scope", "window_kind", "limit_id", "observation_id", "window_generation",
			"disposition", "reason", "explanation_code",
		},
		"reset_credit_snapshots": {
			"snapshot_id", "request_id", "account_scope", "available_count", "observed_at_ms",
		},
		"reset_credits": {
			"snapshot_id", "credit_id_hash", "status", "reset_type", "granted_at_ms",
			"expires_at_ms", "redeemed_at_ms",
		},
		"source_refresh_schedules": {
			"source_instance_id", "source_type", "scope_key", "binding_generation", "next_due_at_ms", "reason",
			"last_manual_at_ms", "active_claim_id", "active_trigger", "claim_started_at_ms",
			"claim_expires_at_ms", "revision", "updated_at_ms",
		},
		"source_refresh_claims": {
			"claim_id", "source_instance_id", "schedule_revision", "binding_generation", "trigger", "started_at_ms",
			"expires_at_ms", "state", "finalized_at_ms",
		},
		"source_refresh_global_fences": {
			"source_group", "not_before_ms", "reason", "updated_at_ms",
		},
		"codex_account_scope_key": {
			"singleton_id", "key_bytes", "created_at_ms",
		},
		"codex_account_scopes": {
			"account_scope", "first_seen_at_ms", "last_seen_at_ms",
		},
		"codex_account_binding": {
			"singleton_id", "state", "account_scope", "last_confirmed_scope",
			"binding_generation", "observed_at_ms", "reason",
		},
		"codex_quota_history_association_generations": {
			"legacy_account_scope", "revision", "updated_at_ms",
		},
		"codex_quota_history_associations": {
			"legacy_account_scope", "account_scope", "revision", "linked_at_ms", "updated_at_ms",
		},
		"codex_subscription_detected_accounts": {
			"account_scope", "detected_account_id", "detected_email", "email_match_key",
			"detected_email_observed_at_ms", "automatic_plan", "automatic_plan_state",
			"automatic_plan_observed_at_ms", "revision",
		},
		"codex_subscription_manual_entries": {
			"manual_entry_id", "email", "email_match_key", "alias", "manual_plan",
			"membership_date", "date_kind", "revision", "created_at_ms", "updated_at_ms",
		},
		"codex_subscription_links": {
			"account_scope", "manual_entry_id", "revision", "linked_at_ms", "updated_at_ms",
		},
	}
	wantForeignKeys := []string{
		"agy_session_lineage.session_id->agy_sessions.id/CASCADE",
		"bootstrap_jobs.job_id->job_runs.job_id/CASCADE",
		"bootstrap_plan_items.job_id->bootstrap_jobs.job_id/CASCADE",
		"codex_account_binding.account_scope->codex_account_scopes.account_scope/RESTRICT",
		"codex_account_binding.last_confirmed_scope->codex_account_scopes.account_scope/RESTRICT",
		"codex_quota_history_associations.account_scope->codex_account_scopes.account_scope/RESTRICT",
		"codex_subscription_detected_accounts.account_scope->codex_account_scopes.account_scope/RESTRICT",
		"codex_subscription_links.account_scope->codex_subscription_detected_accounts.account_scope/RESTRICT",
		"codex_subscription_links.manual_entry_id->codex_subscription_manual_entries.manual_entry_id/RESTRICT",
		"cursor_session_lineage.session_id->cursor_sessions.id/CASCADE",
		"dsh_missing_usage_requests.session_id->dsh_sessions.id/CASCADE",
		"dsh_session_lineage.session_id->dsh_sessions.id/CASCADE",
		"grok_session_lineage.session_id->grok_sessions.id/CASCADE",
		"health_events.job_id->job_runs.job_id/SET NULL",
		"health_events.source_file_id->source_files.source_file_id/SET NULL",
		"job_runs.resume_of_job_id->job_runs.job_id/SET NULL",
		"job_runs.source_file_id->source_files.source_file_id/SET NULL",
		"light_invocation_events.generation->light_token_scans.generation/CASCADE",
		"light_invocation_events.session_id->light_token_scans.session_id/CASCADE",
		"light_token_append_targets.generation->light_token_scans.generation/CASCADE",
		"light_token_append_targets.session_id->light_token_scans.session_id/CASCADE",
		"light_token_daily.generation->light_token_scans.generation/CASCADE",
		"light_token_daily.session_id->light_token_scans.session_id/CASCADE",
		"light_token_scans.session_id->light_sessions.session_id/CASCADE",
		"light_token_timed.generation->light_token_scans.generation/CASCADE",
		"light_token_timed.session_id->light_token_scans.session_id/CASCADE",
		"light_turn_events.generation->light_token_scans.generation/CASCADE",
		"light_turn_events.session_id->light_token_scans.session_id/CASCADE",
		"live_scan_jobs.job_id->job_runs.job_id/CASCADE",
		"model_prices.pricing_version->pricing_versions.pricing_version/CASCADE",
		"quota_arbitration_evidence.account_scope->quota_current.account_scope/CASCADE",
		"quota_arbitration_evidence.limit_id->quota_current.limit_id/CASCADE",
		"quota_arbitration_evidence.observation_id->quota_observations.observation_id/RESTRICT",
		"quota_arbitration_evidence.window_kind->quota_current.window_kind/CASCADE",
		"quota_current.observation_id->quota_observations.observation_id/RESTRICT",
		"quota_observation_receipts.segment_observation_id->quota_observations.observation_id/CASCADE",
		"quota_observations.session_id->sessions.session_id/SET NULL",
		"quota_observations.source_file_id->source_files.source_file_id/RESTRICT",
		"reset_credit_snapshots.request_id->source_attempts.request_id/RESTRICT",
		"reset_credits.snapshot_id->reset_credit_snapshots.snapshot_id/CASCADE",
		"scheduler_cycles.task_id->scheduler_tasks.task_id/CASCADE",
		"scheduler_retry_states.task_id->scheduler_tasks.task_id/CASCADE",
		"scheduler_tasks.target_id->job_runs.job_id/CASCADE",
		"source_attempts.source_instance_id->source_state.source_instance_id/CASCADE",
		"source_files.session_id->sessions.session_id/SET NULL",
		"source_refresh_claims.source_instance_id->source_refresh_schedules.source_instance_id/CASCADE",
	}
	wantIndexes := []string{
		"idx_agy_quota_observations_window",
		"idx_agy_sessions_activity",
		"idx_agy_sessions_project",
		"idx_agy_usage_session_time",
		"idx_agy_usage_time",
		"idx_api_subscription_balance_period",
		"idx_api_subscription_quota_period",
		"idx_app_runtime_samples_retention",
		"idx_bootstrap_jobs_generation_status",
		"idx_bootstrap_plan_items_pending",
		"idx_codex_subscription_detected_email_match",
		"idx_codex_subscription_manual_email_match",
		"idx_codex_subscription_manual_updated",
		"idx_cursor_ai_edits_time",
		"idx_cursor_dashboard_quota_history",
		"idx_cursor_dashboard_usage_session",
		"idx_cursor_dashboard_usage_time",
		"idx_cursor_requests_time",
		"idx_cursor_sessions_activity",
		"idx_cursor_sessions_project",
		"idx_cursor_tools_time",
		"idx_cursor_usage_time",
		"idx_dsh_sessions_activity",
		"idx_dsh_sessions_project",
		"idx_dsh_tools_time",
		"idx_dsh_usage_time",
		"idx_grok_sessions_activity",
		"idx_grok_sessions_project",
		"idx_grok_tools_time",
		"idx_grok_usage_time",
		"idx_health_events_active",
		"idx_health_events_history",
		"idx_health_events_job",
		"idx_health_events_relation",
		"idx_health_events_retention",
		"idx_health_events_severity",
		"idx_job_runs_all",
		"idx_job_runs_resume_lineage",
		"idx_job_runs_retention",
		"idx_job_runs_source_history",
		"idx_job_runs_state_queue",
		"idx_light_invocation_kind_name",
		"idx_light_invocation_observed",
		"idx_light_sessions_cwd",
		"idx_light_sessions_parent",
		"idx_light_sessions_updated",
		"idx_light_token_daily_day",
		"idx_light_token_timed_usage_summary",
		"idx_live_scan_jobs_generation",
		"idx_model_prices_match",
		"idx_opencode_unknown_usage",
		"idx_paid_credits_scope_time",
		"idx_pricing_versions_effective",
		"idx_quota_arbitration_evidence_observation",
		"idx_quota_current_freshness",
		"idx_quota_observation_receipts_segment",
		"idx_quota_observations_capacity",
		"idx_quota_observations_current",
		"idx_quota_observations_projection",
		"idx_quota_observations_reporting",
		"idx_quota_observations_request",
		"idx_quota_observations_source_position",
		"idx_reset_credit_snapshots_current",
		"idx_reset_credit_snapshots_reporting",
		"idx_reset_credits_expiry",
		"idx_scheduler_cycles_recent",
		"idx_scheduler_cycles_task",
		"idx_scheduler_retry_due",
		"idx_scheduler_tasks_active",
		"idx_scheduler_tasks_generation",
		"idx_source_attempts_history",
		"idx_source_attempts_retention",
		"idx_source_files_session_state",
		"idx_source_refresh_claims_source",
		"idx_source_refresh_schedules_claim",
		"idx_source_refresh_schedules_due",
		"idx_source_state_due",
	}

	gotColumns := make(map[string][]string)
	var gotForeignKeys []string
	var gotIndexes []string
	columnTypes := make(map[string]string)
	err := database.View(context.Background(), func(ctx context.Context, connection *gorm.DB) error {
		for table := range wantColumns {
			rows, err := rawQueryRows(ctx, connection, `
				SELECT name, type FROM pragma_table_info(?) ORDER BY cid
			`, table)
			if err != nil {
				return err
			}
			for rows.Next() {
				var name, columnType string
				if err := rows.Scan(&name, &columnType); err != nil {
					rows.Close()
					return err
				}
				gotColumns[table] = append(gotColumns[table], name)
				columnTypes[table+"."+name] = columnType
			}
			if err := rows.Close(); err != nil {
				return err
			}
			if err := rows.Err(); err != nil {
				return err
			}

			foreignRows, err := rawQueryRows(ctx, connection, `
				SELECT "from", "table", "to", on_delete FROM pragma_foreign_key_list(?)
			`, table)
			if err != nil {
				return err
			}
			for foreignRows.Next() {
				var fromColumn, parentTable, parentColumn, onDelete string
				if err := foreignRows.Scan(&fromColumn, &parentTable, &parentColumn, &onDelete); err != nil {
					foreignRows.Close()
					return err
				}
				gotForeignKeys = append(gotForeignKeys, fmt.Sprintf(
					"%s.%s->%s.%s/%s", table, fromColumn, parentTable, parentColumn, onDelete,
				))
			}
			if err := foreignRows.Close(); err != nil {
				return err
			}
			if err := foreignRows.Err(); err != nil {
				return err
			}
		}

		rows, err := rawQueryRows(ctx, connection, `
			SELECT name FROM sqlite_schema
			WHERE type = 'index' AND name LIKE 'idx_%'
			  AND name NOT IN (
				'idx_turns_source_position', 'idx_turns_session_lifecycle',
				'idx_turns_project_time', 'idx_turns_model_time',
				'idx_session_current_activity', 'idx_turn_usage_observed_final',
				'idx_generation_batches_replay', 'idx_parser_diagnostics_source',
				'idx_source_generations_active', 'idx_source_generations_active_session',
				'idx_source_generations_building',
				'idx_source_generations_snapshot',
				'idx_session_attributions_model', 'idx_session_attributions_project',
				'idx_turn_attributions_model', 'idx_turn_attributions_project',
				'idx_cost_rollup_generations_active', 'idx_turn_costs_turn',
				'idx_session_usage_rollups_session', 'idx_usage_daily_bucket',
				'idx_project_usage_daily_dimension', 'idx_model_usage_daily_dimension'
			  )
			ORDER BY name
		`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			gotIndexes = append(gotIndexes, name)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("inspect runtime schema: %v", err)
	}

	for table, want := range wantColumns {
		if got := gotColumns[table]; !equalStrings(got, want) {
			t.Errorf("%s columns = %v, want %v", table, got, want)
		}
	}
	sort.Strings(gotForeignKeys)
	if !equalStrings(gotForeignKeys, wantForeignKeys) {
		t.Errorf("foreign keys = %v, want %v", gotForeignKeys, wantForeignKeys)
	}
	if !equalStrings(gotIndexes, wantIndexes) {
		t.Errorf("indexes = %v, want %v", gotIndexes, wantIndexes)
	}
	for _, column := range []string{
		"model_prices.priority",
		"model_prices.input_micros_per_million",
		"model_prices.cached_input_micros_per_million",
		"model_prices.output_micros_per_million",
		"pricing_versions.effective_from_ms",
	} {
		if columnTypes[column] != "INTEGER" {
			t.Errorf("%s type = %q, want INTEGER", column, columnTypes[column])
		}
	}
}

// 测试 required indexes 被真实运行查询的 SQLite query planner 选中。
func TestRuntimeSchemaRequiredIndexesServeQueries(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	if err := NewRepository(database).EnsureApplicationSchema(context.Background()); err != nil {
		t.Fatalf("EnsureApplicationSchema() error = %v", err)
	}

	type queryPlanCase struct {
		index     string
		statement string
		arguments []any
	}
	queued := JobQueued
	sourceFileID := "file-a"
	jobID := "job-a"
	active := true
	inactive := false
	warning := HealthWarning
	jobStateQuery, jobStateArguments := buildJobRunsQuery(JobRunFilter{State: &queued}, 10)
	jobSourceQuery, jobSourceArguments := buildJobRunsQuery(JobRunFilter{SourceFileID: &sourceFileID}, 10)
	jobAllQuery, jobAllArguments := buildJobRunsQuery(JobRunFilter{}, 10)
	healthActiveQuery, healthActiveArguments := buildHealthEventsQuery(HealthEventFilter{Active: &active}, 10)
	healthInactiveQuery, healthInactiveArguments := buildHealthEventsQuery(HealthEventFilter{Active: &inactive}, 10)
	healthSeverityQuery, healthSeverityArguments := buildHealthEventsQuery(HealthEventFilter{Severity: &warning}, 10)
	healthSourceQuery, healthSourceArguments := buildHealthEventsQuery(
		HealthEventFilter{SourceFileID: &sourceFileID}, 10,
	)
	healthJobQuery, healthJobArguments := buildHealthEventsQuery(HealthEventFilter{JobID: &jobID}, 10)
	queries := []queryPlanCase{
		{"SEARCH codex_export_changes USING INTEGER PRIMARY KEY", "SELECT session_id FROM codex_export_changes WHERE revision>=?", []any{1}},
		{"idx_agy_usage_session_time", "SELECT * FROM agy_usage_events WHERE external_session_id=? ORDER BY occurred_at_ms,event_id", []any{"session"}},
		{"idx_quota_observations_capacity", "SELECT * FROM quota_observations WHERE account_scope=? AND source='app_server' AND first_observed_at_ms BETWEEN ? AND ? ORDER BY first_observed_at_ms,observation_id", []any{"default", 1, 42}},
		{"idx_quota_observations_request", "SELECT * FROM quota_observations WHERE account_scope=? AND source=? AND source_file_id IS NULL AND window_kind=? AND limit_id=? AND session_id IS NULL AND source_generation=? AND request_id=? ORDER BY source_offset DESC, observation_id DESC LIMIT 1", []any{"default", "wham", "primary", "codex", 0, "request"}},
		{"idx_quota_observations_reporting", "SELECT * FROM quota_observations WHERE last_observed_at_ms >= ? AND (last_observed_at_ms, observation_id) > (?, ?) ORDER BY last_observed_at_ms, observation_id LIMIT 100", []any{0, 100, "a"}},
		{"idx_reset_credit_snapshots_reporting", "SELECT * FROM reset_credit_snapshots WHERE observed_at_ms >= ? AND (observed_at_ms, snapshot_id) > (?, ?) ORDER BY observed_at_ms, snapshot_id LIMIT 50", []any{0, 100, "a"}},
		{"idx_opencode_unknown_usage", "SELECT EXISTS(SELECT 1 FROM opencode_usage WHERE source_id IN (?,?) AND (occurred_at_ms >= ? OR occurred_at_ms=0) AND known=0)", []any{"a", "b", 100}},
		{"idx_source_files_session_state", listSourceFilesBySessionStateQuery, []any{"session-a", "active", 10}},
		{"codex_account_binding", currentCodexAccountBindingQuery, []any{1}},
		{"codex_account_scopes", currentCodexAccountScopeQuery, []any{strings.Repeat("a", 64)}},
		{"idx_source_state_due", listDueSourcesQuery, []any{100, 10}},
		{"idx_source_attempts_history", listSourceAttemptsQuery, []any{"source-a", 10}},
		{"idx_quota_observations_projection", quotaProjectionObservationsQuery, []any{"default", "primary", "codex"}},
		{"idx_job_runs_state_queue", jobStateQuery, jobStateArguments},
		{"idx_job_runs_source_history", jobSourceQuery, jobSourceArguments},
		{"idx_job_runs_all", jobAllQuery, jobAllArguments},
		{"idx_health_events_active", healthActiveQuery, healthActiveArguments},
		{"idx_health_events_history", healthInactiveQuery, healthInactiveArguments},
		{"idx_health_events_severity", healthSeverityQuery, healthSeverityArguments},
		{"idx_health_events_relation", healthSourceQuery, healthSourceArguments},
		{"idx_health_events_job", healthJobQuery, healthJobArguments},
		{"idx_pricing_versions_effective", effectivePricingVersionQuery, []any{"builtin", "USD", 100}},
		{"idx_model_prices_match", pricingVersionModelsQuery, []any{"pricing-a"}},
	}

	err := database.View(context.Background(), func(ctx context.Context, connection *gorm.DB) error {
		for _, query := range queries {
			rows, err := rawQueryRows(ctx, connection, "EXPLAIN QUERY PLAN "+query.statement, query.arguments...)
			if err != nil {
				return err
			}
			var details []string
			for rows.Next() {
				var detail string
				if err := rows.Scan(new(int), new(int), new(int), &detail); err != nil {
					rows.Close()
					return err
				}
				details = append(details, detail)
			}
			if err := rows.Close(); err != nil {
				return err
			}
			plan := strings.Join(details, "; ")
			if !strings.Contains(plan, query.index) {
				t.Errorf("query plan = %q, want %s", plan, query.index)
			}
			if strings.Contains(plan, "USE TEMP B-TREE") {
				t.Errorf("query plan = %q, want no temporary ordering for %s", plan, query.index)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("inspect runtime query plans: %v", err)
	}
}

// 测试 Runtime Schema 不提供原始错误、鉴权材料或会话正文列。
func TestRuntimeSchemaExcludesSensitiveContentColumns(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	if err := NewRepository(database).EnsureApplicationSchema(context.Background()); err != nil {
		t.Fatalf("EnsureApplicationSchema() error = %v", err)
	}

	forbiddenFragments := []string{
		"token", "cookie", "authorization", "raw_error", "error_message", "error_detail",
		"stack", "prompt", "response_body", "tool_output", "jsonl", "payload_body",
		"account_id", "email", "jwt",
	}
	err := database.View(context.Background(), func(ctx context.Context, connection *gorm.DB) error {
		rows, err := rawQueryRows(ctx, connection, `
			SELECT m.name, p.name
			FROM sqlite_schema AS m
			JOIN pragma_table_info(m.name) AS p
			WHERE m.type = 'table' AND m.name IN (
				'source_files', 'source_state', 'source_attempts', 'job_runs',
				'health_events', 'pricing_versions', 'model_prices',
				'codex_account_scope_key', 'codex_account_scopes', 'codex_account_binding',
				'source_refresh_global_fences'
			)
		`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var table, column string
			if err := rows.Scan(&table, &column); err != nil {
				return err
			}
			for _, fragment := range forbiddenFragments {
				if strings.Contains(strings.ToLower(column), fragment) {
					t.Errorf("sensitive content column found: %s.%s matches %q", table, column, fragment)
				}
			}
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("inspect runtime privacy columns: %v", err)
	}
}

// 测试 Runtime Schema 在绕过 Repository 时仍拒绝非 allowlisted class 与 REAL 价格。
func TestRuntimeSchemaRejectsInvalidClassesAndPriceTypesWithoutRepository(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	if err := NewRepository(database).EnsureApplicationSchema(context.Background()); err != nil {
		t.Fatalf("EnsureApplicationSchema() error = %v", err)
	}
	err := database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
		if _, err := rawExec(ctx, transaction, `
			INSERT INTO source_state (
				source_instance_id, source_type, scope_key, last_attempt_at_ms, last_success_at_ms,
				next_due_at_ms, consecutive_failures, last_error_class, freshness_state,
				cursor_version, updated_at_ms
			) VALUES (
				'source-valid', 'quota', 'default', NULL, NULL, NULL, 0, NULL, 'unknown', 0, 0
			)
		`); err != nil {
			return err
		}
		_, err := rawExec(ctx, transaction, `
			INSERT INTO pricing_versions VALUES ('pricing-valid', 'builtin', 'USD', 0, 0)
		`)
		return err
	})
	if err != nil {
		t.Fatalf("create direct constraint fixtures: %v", err)
	}

	cases := []struct {
		name      string
		statement string
	}{
		{
			name: "source file raw error class",
			statement: `INSERT INTO source_files VALUES (
				'file-invalid', 'codex', NULL, '/synthetic/file', 'device', 1,
				0, 0, 0, 'v1', 0, 'failed', NULL, 'raw-sensitive-text', 0
			)`,
		},
		{
			name: "source state raw error class",
			statement: `INSERT INTO source_state (
				source_instance_id, source_type, scope_key, last_attempt_at_ms, last_success_at_ms,
				next_due_at_ms, consecutive_failures, last_error_class, freshness_state,
				cursor_version, updated_at_ms
			) VALUES (
				'source-invalid', 'quota', 'invalid', NULL, NULL, NULL, 1,
				'raw-sensitive-text', 'stale', 0, 0
			)`,
		},
		{
			name: "source attempt raw error class",
			statement: `INSERT INTO source_attempts (
				request_id, source_instance_id, started_at_ms, finished_at_ms,
				outcome, http_status, error_class, payload_sha256
			) VALUES (
				'attempt-invalid', 'source-valid', 0, 1, 'failed', NULL,
				'raw-sensitive-text', NULL
			)`,
		},
		{
			name: "source attempt non-digest payload",
			statement: `INSERT INTO source_attempts (
				request_id, source_instance_id, started_at_ms, finished_at_ms,
				outcome, http_status, error_class, payload_sha256
			) VALUES (
				'attempt-payload-invalid', 'source-valid', 0, 1, 'succeeded', NULL,
				NULL, 'sk-proj-ABC123'
			)`,
		},
		{
			name: "job raw error class",
			statement: `INSERT INTO job_runs VALUES (
				'job-invalid', 'scan', 'test', 0, 'failed', 'discover', NULL, NULL,
				0, 0, 1, NULL, NULL, NULL, NULL, 'raw-sensitive-text', 1
			)`,
		},
		{
			name: "health raw error class",
			statement: `INSERT INTO health_events VALUES (
				'health-invalid', 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
				'store', 'error', 'store.error',
				NULL, NULL, 'raw-sensitive-text', 0, 0, NULL, 1, 0
			)`,
		},
		{
			name: "health identifier-shaped token code",
			statement: `INSERT INTO health_events VALUES (
				'health-token-code', 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
				'store', 'error', 'sk.proj_abc123',
				NULL, NULL, NULL, 0, 0, NULL, 1, 0
			)`,
		},
		{
			name: "health domain code mismatch",
			statement: `INSERT INTO health_events VALUES (
				'health-domain-code', 'cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc',
				'store', 'error', 'source.timeout',
				NULL, NULL, NULL, 0, 0, NULL, 1, 0
			)`,
		},
		{
			name: "job opaque cursor text",
			statement: `INSERT INTO job_runs VALUES (
				'job-token-cursor', 'scan', 'test', 0, 'queued', 'discover', NULL, NULL,
				0, NULL, NULL, NULL, NULL, 'session_id=abc;token=secret', 0, NULL, 0
			)`,
		},
		{
			name: "real model price",
			statement: `INSERT INTO model_prices VALUES (
				'pricing-valid', 'default', '*', 0, 1.5, NULL, NULL
			)`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
				_, err := rawExec(ctx, transaction, testCase.statement)
				return err
			})
			if err == nil {
				t.Fatal("direct invalid runtime write succeeded")
			}
		})
	}
}

// 测试 Application Schema 遇到不兼容 runtime object 时回滚本轮 core DDL。
func TestEnsureApplicationSchemaRejectsIncompatibleRuntimeTableAtomically(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	err := database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
		_, err := rawExec(ctx, transaction, `CREATE TABLE source_files (source_file_id TEXT PRIMARY KEY) STRICT`)
		return err
	})
	if err != nil {
		t.Fatalf("create incompatible runtime table: %v", err)
	}

	err = NewRepository(database).EnsureApplicationSchema(context.Background())
	if !errors.Is(err, storeschema.ErrContract) {
		t.Fatalf("EnsureApplicationSchema() error = %v, want storeschema.ErrContract", err)
	}

	gotTables, _, err := applicationTableContract(context.Background(), database)
	if err != nil {
		t.Fatalf("inspect tables after failed application bootstrap: %v", err)
	}
	if want := []string{"source_files"}; !equalStrings(gotTables, want) {
		t.Fatalf("tables after failed bootstrap = %v, want %v", gotTables, want)
	}
}

func applicationTableContract(
	ctx context.Context,
	database *storesqlite.Store,
) ([]string, map[string]bool, error) {
	var tables []string
	strictByTable := make(map[string]bool)
	err := database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		rows, err := rawQueryRows(ctx, connection, `
			SELECT name, strict
			FROM pragma_table_list
			WHERE schema = 'main' AND type = 'table' AND name NOT LIKE 'sqlite_%'
			ORDER BY name
		`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			var strict int
			if err := rows.Scan(&name, &strict); err != nil {
				return err
			}
			tables = append(tables, name)
			strictByTable[name] = strict == 1
		}
		return rows.Err()
	})
	return tables, strictByTable, err
}
