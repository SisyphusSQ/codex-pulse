CREATE TABLE IF NOT EXISTS pulse_codex_usage_corrections (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '原始稳定贡献身份',
    session_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '会话键',
    observed_at_ms BIGINT NOT NULL COMMENT '原始事实时间',
    old_total BIGINT NOT NULL COMMENT '旧含重复推理用量',
    new_total BIGINT NOT NULL COMMENT '经原始计数核对后的用量',
    owned_basis VARCHAR(32) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT '继承边界证据',
    owned_total BIGINT DEFAULT NULL COMMENT '排除继承历史后的会话自身用量',
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Codex 推理计数定向迁移记录';
