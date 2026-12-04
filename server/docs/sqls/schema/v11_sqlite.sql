-- TOO-752 / schema v11：补充 session_role、五 Provider 机器用量归属、额度查询索引与按键版本回收队列。
ALTER TABLE pulse_session_capsules ADD COLUMN session_role TEXT;
ALTER TABLE pulse_machine_usage_sources ADD COLUMN provider TEXT NOT NULL DEFAULT 'codex';

CREATE TABLE IF NOT EXISTS pulse_retired_versions (
    kind TEXT NOT NULL,
    target_key TEXT NOT NULL,
    session_key TEXT NOT NULL DEFAULT '',
    retired_at_ms INTEGER NOT NULL,
PRIMARY KEY (kind, target_key, session_key)
) STRICT;

CREATE INDEX IF NOT EXISTS idx_retired_versions_age ON pulse_retired_versions (kind, retired_at_ms, target_key, session_key);
CREATE INDEX idx_quota_provider_account_window ON pulse_quota_observations (provider,account_key,limit_id,window_kind,observed_at_ms);
CREATE INDEX idx_machine_usage_client_time ON pulse_machine_usage_sources (client_id,provider,last_observed_at_ms,first_observed_at_ms);
