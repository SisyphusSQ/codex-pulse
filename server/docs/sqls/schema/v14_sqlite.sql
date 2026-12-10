CREATE TABLE IF NOT EXISTS pulse_codex_spawn_edges (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL,
    owner_key TEXT NOT NULL,
    client_id TEXT NOT NULL,
    parent_key TEXT NOT NULL,
    child_key TEXT NOT NULL,
    UNIQUE (kind,owner_key)
);
CREATE INDEX idx_spawn_children ON pulse_codex_spawn_edges (kind,client_id,parent_key,child_key);

CREATE TABLE IF NOT EXISTS pulse_codex_usage_corrections (
    id TEXT PRIMARY KEY,
    session_key TEXT NOT NULL,
    observed_at_ms INTEGER NOT NULL,
    old_total INTEGER NOT NULL,
    new_total INTEGER NOT NULL
);
