CREATE TABLE IF NOT EXISTS pulse_codex_usage_corrections (
    id TEXT PRIMARY KEY,
    session_key TEXT NOT NULL,
    observed_at_ms INTEGER NOT NULL,
    old_total INTEGER NOT NULL,
    owned_basis TEXT NOT NULL DEFAULT '',
    owned_total INTEGER,
    new_total INTEGER NOT NULL
);
