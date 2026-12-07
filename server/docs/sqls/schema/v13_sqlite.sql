-- TOO-769：SQLite 隔离开发验证的容量消费完整性证明；无回填或删除。
CREATE TABLE IF NOT EXISTS pulse_capacity_evidence (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    evidence_key TEXT NOT NULL UNIQUE,
    account_key TEXT NOT NULL,
    client_id TEXT NOT NULL,
    provider TEXT NOT NULL,
    pool_id TEXT NOT NULL,
    rule TEXT NOT NULL,
    source_epoch TEXT NOT NULL,
    home_id TEXT NOT NULL,
    from_ms INTEGER NOT NULL,
    through_ms INTEGER NOT NULL,
    collected_at_ms INTEGER NOT NULL,
    received_at_ms INTEGER NOT NULL,
    fact_count INTEGER NOT NULL,
    facts_digest TEXT NOT NULL,
    models_json TEXT
);
CREATE INDEX idx_capacity_account ON pulse_capacity_evidence (account_key,provider,pool_id,through_ms);
