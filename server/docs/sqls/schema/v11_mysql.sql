-- TOO-752 / schema v11：对齐 MySQL 8 联查列字符集与排序规则，补充 session_role、五 Provider 机器用量归属、额度查询索引与按键版本回收队列。
-- 适用于已登记的 MySQL 8.x / SeekDB 中心；由启动迁移器执行并读回后提交 v11 标记。
-- MODIFY COLUMN 与 CREATE IF NOT EXISTS 可重入；ADD COLUMN 与 CREATE INDEX 由迁移器检查后幂等执行，失败不写版本标记。
ALTER TABLE pulse_device_sync MODIFY COLUMN provider VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT 'Provider';

ALTER TABLE pulse_retired_observations MODIFY COLUMN id CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_retired_observations MODIFY COLUMN digest CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;

ALTER TABLE pulse_session_capsules MODIFY COLUMN id CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_session_capsules MODIFY COLUMN session_key CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_session_capsules MODIFY COLUMN client_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_session_capsules MODIFY COLUMN facts_digest CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_session_capsules ADD COLUMN session_role VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NULL COMMENT 'AGY 等会话角色投影，NULL 表示旧胶囊待回退';

ALTER TABLE pulse_account_token_facts MODIFY COLUMN id CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_account_token_facts MODIFY COLUMN account_key CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_account_token_facts MODIFY COLUMN provider VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL;

ALTER TABLE pulse_account_token_sources MODIFY COLUMN id CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_account_token_sources MODIFY COLUMN fact_id CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_account_token_sources MODIFY COLUMN client_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;

ALTER TABLE pulse_account_token_periods MODIFY COLUMN id CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_account_token_periods MODIFY COLUMN account_key CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;
ALTER TABLE pulse_account_token_periods MODIFY COLUMN provider VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL;
ALTER TABLE pulse_account_token_periods MODIFY COLUMN client_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL;

ALTER TABLE pulse_paid_credits MODIFY COLUMN provider VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL;

ALTER TABLE pulse_machine_usage_sources ADD COLUMN provider VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT 'codex' COMMENT 'Agent Provider';

CREATE TABLE IF NOT EXISTS pulse_retired_versions (
    kind VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '回收类型：usage_generation 或 payload_key',
    target_key VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '旧 generation 或 payload_key',
    session_key VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'usage_generation 所属会话键，payload_key 为空串',
    retired_at_ms BIGINT NOT NULL COMMENT '进入待回收队列 UTC 毫秒',
PRIMARY KEY (kind, target_key, session_key),
KEY idx_retired_versions_age (kind, retired_at_ms, target_key, session_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin COMMENT='切代与换主后待后台按键精准回收的旧版本索引';

CREATE INDEX idx_quota_provider_account_window ON pulse_quota_observations (provider,account_key,limit_id,window_kind,observed_at_ms);
CREATE INDEX idx_machine_usage_client_time ON pulse_machine_usage_sources (client_id,provider,last_observed_at_ms,first_observed_at_ms);
