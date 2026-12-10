-- TOO-781：父子关系与选定的来源／全局快照同事务发布。
CREATE TABLE IF NOT EXISTS pulse_codex_spawn_edges (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '派生关系主键',
    kind VARCHAR(16) COLLATE utf8mb4_bin NOT NULL COMMENT '来源或全局快照',
    owner_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '快照键',
    client_id VARCHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '采集客户端，全局为空',
    parent_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '父会话键',
    child_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '子会话键',
    PRIMARY KEY (id),
    UNIQUE KEY unq_spawn_owner (kind, owner_key),
    KEY idx_spawn_children (kind, client_id, parent_key, child_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Codex 派生关系';

CREATE TABLE IF NOT EXISTS pulse_codex_usage_corrections (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '原始稳定贡献身份',
    session_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '会话键',
    observed_at_ms BIGINT NOT NULL COMMENT '原始事实时间',
    old_total BIGINT NOT NULL COMMENT '旧含重复推理用量',
    new_total BIGINT NOT NULL COMMENT '经原始计数核对后的用量',
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Codex 推理计数定向迁移记录';
