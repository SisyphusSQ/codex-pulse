-- TOO-769：MySQL 8.x 追加容量消费完整性证明；无历史回填或删除。
-- 前置为已登记中心结构。CREATE 可重入；迁移器核对结构后更新版本。
-- DDL 可能持有元数据锁；失败不更新标记，修复后重入。回退使用一致备份。
CREATE TABLE IF NOT EXISTS pulse_capacity_evidence (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '证明记录主键',
    evidence_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '来源与事实集合的稳定幂等键',
    account_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '已确认中心账号键',
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '鉴权采集客户端',
    provider VARCHAR(16) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '消费平台',
    pool_id VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '明确归属的额度池',
    rule VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '已知扣量规则与套餐代次',
    source_epoch VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '脱敏Home与账号绑定来源代次',
    home_id VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '安装级脱敏Home来源分区',
    from_ms BIGINT NOT NULL COMMENT '已确认消费范围起点',
    through_ms BIGINT NOT NULL COMMENT '已确认消费范围终点',
    collected_at_ms BIGINT NOT NULL COMMENT '来源采集UTC毫秒',
    received_at_ms BIGINT NOT NULL COMMENT '中心接收UTC毫秒',
    fact_count BIGINT NOT NULL COMMENT '范围内完整事实数量',
    facts_digest CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '排序去重事实ID集合摘要',
    models_json JSON NULL COMMENT '当前模型目录与模型自有额度观测',
    PRIMARY KEY (id),
    UNIQUE KEY unq_capacity_evidence (evidence_key),
    KEY idx_capacity_account (account_key, provider, pool_id, through_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='额度容量计算的完整消费范围证据';
