-- TOO-763：中心 schema v12，MySQL 8 / seekdb 1.4.1 的建库与升级目标。
-- 迁移器只创建当前结构；历史留存表 pulse_usage 单独定义，只有旧库已有时升级。
-- 先备份并停止旧中心写入；逐表核对排序规则与唯一键后写版本标记，失败时可重入。

CREATE TABLE IF NOT EXISTS pulse_schema (
    id BIGINT NOT NULL COMMENT '结构记录唯一ID',
    version BIGINT NOT NULL COMMENT '当前结构版本',
    checksum CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '当前dialect DDL的SHA256',
    initialized_at_ms BIGINT NOT NULL COMMENT '初始化UTC毫秒',
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='中心结构版本与定义摘要';

CREATE TABLE IF NOT EXISTS pulse_clients (
    id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '服务端签发客户端ID',
    purpose VARCHAR(16) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'admin或collector权限用途',
    name VARCHAR(128) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '客户端显示名称',
    secret_hash CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '高熵服务凭证SHA256摘要',
    origin VARCHAR(255) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '浏览器会话绑定入口，采集设备为空',
    csrf_hash CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '浏览器CSRF随机值摘要',
    created_at_ms BIGINT NOT NULL COMMENT '签发UTC毫秒',
    expires_at_ms BIGINT NULL COMMENT '有效期UTC毫秒，NULL为持续设备授权',
    revoked_at_ms BIGINT NULL COMMENT '撤销UTC毫秒，NULL为有效',
    last_received_at_ms BIGINT NULL COMMENT '最后成功上报UTC毫秒',
    PRIMARY KEY (id),
    UNIQUE KEY unq_clients_secret (secret_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='统一浏览器与采集设备授权';

CREATE TABLE IF NOT EXISTS pulse_pairings (
    code_hash CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '一次性配对码SHA256摘要',
    purpose VARCHAR(16) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '服务端固定的授权用途',
    name VARCHAR(128) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '签发时客户端名称',
    created_at_ms BIGINT NOT NULL COMMENT '创建UTC毫秒',
    expires_at_ms BIGINT NOT NULL COMMENT '失效UTC毫秒',
    consumed_at_ms BIGINT NULL COMMENT '成功消费UTC毫秒',
    PRIMARY KEY (code_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='短期一次性设备码';

CREATE TABLE IF NOT EXISTS pulse_batches (
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '已鉴权采集客户端ID',
    batch_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '稳定批次ID',
    digest CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '允许payload的SHA256',
    received_at_ms BIGINT NOT NULL COMMENT '首次提交UTC毫秒',
    PRIMARY KEY (client_id, batch_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='已原子提交批次与可重放确认';

CREATE TABLE IF NOT EXISTS pulse_projects (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '设备与本地项目标识组合摘要',
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '采集设备ID',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'Agent Provider',
    local_id VARCHAR(255) COLLATE utf8mb4_bin NOT NULL COMMENT '本地安全项目标识，不含原始路径',
    name VARCHAR(255) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '允许的项目名称',
    group_id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '中心项目组ID，默认仅自身',
    updated_at_ms BIGINT NOT NULL COMMENT '最后事实更新时间UTC毫秒',
    PRIMARY KEY (id),
    KEY idx_projects_group (group_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='设备项目与显式跨机关联';

CREATE TABLE IF NOT EXISTS pulse_session_sources (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '设备来源会话键摘要',
    session_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT 'Provider与原始会话ID组合摘要',
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '已鉴权来源设备ID',
    home_id VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '来源分区HMAC，不是全局账号',
    source_kind VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT '结构化来源，决定同Provider权威口径',
    revision BIGINT NOT NULL COMMENT '来源单调快照修订',
    collected_at_ms BIGINT NOT NULL COMMENT '原始采集UTC毫秒',
    digest CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '快照允许字段SHA256',
    payload LONGTEXT COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '白名单typed快照，不含正文或原始事件',
    PRIMARY KEY (id),
    KEY idx_session_sources_session (session_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='各设备会话完整结构化快照';

CREATE TABLE IF NOT EXISTS pulse_sessions (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT 'Provider与原始会话ID组合摘要',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'Agent Provider',
    session_id VARCHAR(255) COLLATE utf8mb4_bin NOT NULL COMMENT '原始Session ID，区分大小写',
    title VARCHAR(512) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '允许的会话标题',
    project_id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '选定来源项目键',
    source_kind VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT '选定的结构化来源',
    session_kind VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'session或unassigned_usage，不冒充原始会话',
    history_start_at_ms BIGINT NOT NULL COMMENT '首次允许補传起点UTC毫秒',
    canonical_source_id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '选定的可比较结构化快照来源',
    created_at_ms BIGINT NULL COMMENT '来源会话创建UTC毫秒',
    last_active_at_ms BIGINT NULL COMMENT '来源会话最后活动UTC毫秒',
    canonical_revision BIGINT NOT NULL COMMENT '选定来源快照修订',
    collected_at_ms BIGINT NOT NULL COMMENT '选定快照采集UTC毫秒',
    complete BIGINT NOT NULL COMMENT '完整覆盖为1，部分为0',
    conflict BIGINT NOT NULL COMMENT '不可比较来源冲突为1',
    correction_fence BIGINT NOT NULL COMMENT '已接受来源的完整历史修订阻止陈旧副本恢复旧贡献',
    deleted BIGINT NOT NULL COMMENT '所有来源已删除为1',
    PRIMARY KEY (id),
    KEY idx_sessions_activity (last_active_at_ms, id),
    KEY idx_sessions_project (project_id, last_active_at_ms, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='中心会话可查询元数据与合并状态';

CREATE TABLE IF NOT EXISTS pulse_accounts (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT 'Provider与原始账号ID组合摘要',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'Agent Provider',
    account_id VARCHAR(255) COLLATE utf8mb4_bin NOT NULL COMMENT '来源确认的原始账号ID，区分大小写',
    email VARCHAR(255) COLLATE utf8mb4_unicode_ci NULL COMMENT '允许的邮箱资料，NULL为未知',
    plan VARCHAR(128) COLLATE utf8mb4_unicode_ci NULL COMMENT '已确认套餐，NULL为未知',
    collected_at_ms BIGINT NOT NULL COMMENT '资料采集UTC毫秒',
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='来源确认的账号资料与本机scope关联';

CREATE TABLE IF NOT EXISTS pulse_quota_observations (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '设备与稳定观测身份摘要',
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '来源采集设备ID',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'Agent Provider',
    account_key CHAR(64) COLLATE utf8mb4_bin NULL COMMENT '已确认中心账号键，NULL为待关联历史',
    local_scope VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '本机不可逆账号scope，用于受验证关联',
    observation_id VARCHAR(128) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '来源稳定观测ID',
    limit_id VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '原始安全limit标识',
    window_kind VARCHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '来源窗口种类',
    window_minutes BIGINT NULL COMMENT '实际窗口分钟，NULL为未知',
    window_start_at_ms BIGINT NULL COMMENT '来源明确的真实窗口起点UTC毫秒，NULL为未知',
    association_scope VARCHAR(128) COLLATE utf8mb4_bin NULL COMMENT '显式Legacy关联证明的本机scope，不改写原始scope',
    resets_at_ms BIGINT NULL COMMENT '真实reset UTC毫秒',
    observed_at_ms BIGINT NOT NULL COMMENT '原始观测UTC毫秒',
    used_percent DECIMAL(9,6) NULL COMMENT '已用比例0到100，NULL为未知',
    validity VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'accepted、suspicious、rejected或unknown',
    source VARCHAR(64) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '有限来源类型',
    history_origin VARCHAR(64) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'confirmed、legacy_unassigned等历史来源',
    received_at_ms BIGINT NOT NULL COMMENT '中心接收UTC毫秒',
    PRIMARY KEY (id),
    KEY idx_quota_account_window (account_key, limit_id, window_kind, observed_at_ms),
    KEY idx_quota_pending (client_id, local_scope, observed_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='账号配额原始可信观测及来源';

CREATE TABLE IF NOT EXISTS pulse_reset_credits (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '设备与库存观测身份摘要',
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '来源采集设备ID',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'Agent Provider',
    account_key CHAR(64) COLLATE utf8mb4_bin NULL COMMENT '已确认中心账号键',
    local_scope VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '本地历史归属scope',
    observed_at_ms BIGINT NOT NULL COMMENT '原始采集UTC毫秒',
    inventory BIGINT NULL COMMENT '可验证库存，NULL为未知',
    status VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '有限可信状态码',
    next_reset_at_ms BIGINT NULL COMMENT '来源明确的下次重置UTC毫秒',
    next_expires_at_ms BIGINT NULL COMMENT '库存明确的最近到期UTC毫秒，与配额reset分离',
    details_status VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '库存到期证据complete、partial或unavailable',
    expiry_schedule LONGTEXT COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '按到期时间聚合的库存数量JSON，不含credit标识',
    PRIMARY KEY (id),
    KEY idx_credits_account (account_key, observed_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='允许的Reset Credits库存状态快照';

CREATE TABLE IF NOT EXISTS pulse_device_status (
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '来源设备ID',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'Agent Provider',
    version VARCHAR(64) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '采集应用版本',
    collected_at_ms BIGINT NULL COMMENT '最后成功采集UTC毫秒',
    coverage_start_ms BIGINT NULL COMMENT '已确认覆盖起点UTC毫秒',
    coverage_end_ms BIGINT NULL COMMENT '已确认覆盖终点UTC毫秒',
    pending_batches BIGINT NOT NULL COMMENT '本机待发送批次',
    status VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '有限同步状态码',
    received_at_ms BIGINT NOT NULL COMMENT '中心接收UTC毫秒',
    PRIMARY KEY (client_id, provider)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='设备各Provider采集覆盖和同步状态';

CREATE TABLE IF NOT EXISTS pulse_session_canonical (
    session_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '所属中心会话键',
    payload LONGTEXT COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '白名单合并快照，独立于高频元数据查询',
    PRIMARY KEY (session_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='保留已接受的白名单快照，部分修订不能抹去可信历史';

CREATE TABLE IF NOT EXISTS pulse_invocations (
    session_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '所属中心会话键',
    invocation_id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '独立于设备与文件位置的调用键',
    observed_at_ms BIGINT NOT NULL COMMENT '真实调用UTC毫秒',
    kind VARCHAR(16) COLLATE utf8mb4_bin NOT NULL COMMENT 'tool或skill',
    tool_name VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '安全工具或技能标识',
    outcome VARCHAR(16) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'succeeded、failed或unknown',
    duration_ms BIGINT NULL COMMENT '来源明确的耗时毫秒',
    PRIMARY KEY (session_key, invocation_id),
    KEY idx_invocations_time (observed_at_ms, session_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='中心去重工具与技能统计，不含参数输出';

CREATE TABLE IF NOT EXISTS pulse_account_bindings (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '设备Provider与本地scope组合摘要',
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '已鉴权来源客户端',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'Agent Provider',
    local_scope VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '本地不可逆账号scope',
    account_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '受确认的中心账号键',
    confirmed_at_ms BIGINT NOT NULL COMMENT '同一确认上下文采集UTC毫秒',
    PRIMARY KEY (id),
    KEY idx_bindings_account (account_key, client_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='同一采集设备确认的本地scope与真实账号关联';

CREATE TABLE IF NOT EXISTS pulse_account_settings (
    account_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '确认账号中心键',
    revision BIGINT NOT NULL COMMENT '乐观修订号',
    alias VARCHAR(128) COLLATE utf8mb4_unicode_ci NULL COMMENT '手动账号备注',
    manual_plan VARCHAR(64) COLLATE utf8mb4_unicode_ci NULL COMMENT '手动套餐覆盖',
    date_kind VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '月续费或完整到期日；空为未设置',
    renewal_day INT NULL COMMENT '每月续费日1至31',
    membership_date VARCHAR(10) COLLATE utf8mb4_unicode_ci NULL COMMENT '完整会员到期日YYYY-MM-DD',
    time_zone VARCHAR(64) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'IANA日期计算时区',
    updated_at_ms BIGINT NOT NULL COMMENT '中心修改UTC毫秒',
    PRIMARY KEY (account_key),
    CONSTRAINT chk_settings_revision CHECK (revision > 0),
    CONSTRAINT chk_settings_date CHECK ((date_kind = '' AND renewal_day IS NULL AND membership_date IS NULL) OR (date_kind = 'monthly_renewal' AND renewal_day IS NOT NULL AND renewal_day BETWEEN 1 AND 31 AND membership_date IS NULL) OR (date_kind = 'membership_expiry' AND renewal_day IS NULL AND membership_date IS NOT NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='中心手动订阅设置';

CREATE TABLE IF NOT EXISTS pulse_snapshot_chunks (
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '已鉴权来源设备',
    source_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '设备来源会话键',
    revision BIGINT NOT NULL COMMENT '完整快照单调版本',
    chunk_index BIGINT NOT NULL COMMENT '片段序号从零开始',
    payload_bytes BIGINT NOT NULL COMMENT '服务端计算正文UTF8字节数',
    payload LONGTEXT COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '白名单片段JSON',
    received_at_ms BIGINT NOT NULL COMMENT '片段接收UTC毫秒',
    PRIMARY KEY (client_id, source_key, revision, chunk_index)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='完整快照的有界分片暂存';

CREATE TABLE IF NOT EXISTS pulse_device_sync (
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '设备ID',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT 'Provider',
    sync_state VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '有限同步错误或就绪状态',
    sync_checked_at_ms BIGINT NOT NULL COMMENT '同步检查UTC毫秒',
    full_sync_state VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '全量任务状态',
    PRIMARY KEY (client_id, provider)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='设备同步任务的有限状态';

CREATE TABLE IF NOT EXISTS pulse_retired_observations (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    digest CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    retired_at_ms BIGINT NOT NULL,
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS pulse_session_capsules (
    kind VARCHAR(16) COLLATE utf8mb4_unicode_ci NOT NULL,
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    session_key CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL,
    complete BOOLEAN NOT NULL,
    deleted BOOLEAN NOT NULL,
    facts_digest CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    throughput LONGTEXT COLLATE utf8mb4_unicode_ci,
    cache_usage LONGTEXT COLLATE utf8mb4_unicode_ci,
    session_role VARCHAR(32) COLLATE utf8mb4_bin NULL COMMENT 'AGY 等会话角色投影，NULL 表示旧胶囊待回退',
    PRIMARY KEY (kind,id),
    KEY idx_capsules_session (session_key,kind)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS pulse_account_token_facts (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    account_key CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL,
    observed_at_ms BIGINT NOT NULL,
    total_tokens BIGINT NOT NULL,
    PRIMARY KEY (id),
    KEY idx_account_tokens_time (account_key,observed_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS pulse_account_token_sources (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    fact_id CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL,
    PRIMARY KEY (id),
    KEY idx_account_tokens_source (client_id,fact_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS pulse_account_token_periods (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    account_key CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL,
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL,
    window_start_at_ms BIGINT NOT NULL,
    resets_at_ms BIGINT NOT NULL,
    collected_at_ms BIGINT NOT NULL,
    PRIMARY KEY (id),
    KEY idx_account_tokens_period (account_key,resets_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS pulse_publication_jobs (
    id VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    client_id VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    batch_id VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    digest VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    source_key VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    revision BIGINT NOT NULL,
    body LONGTEXT COLLATE utf8mb4_bin NOT NULL,
    state VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    failure_code VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    created_at_ms BIGINT NOT NULL,
    next_attempt_at_ms BIGINT NOT NULL,
    lease_until_ms BIGINT NOT NULL,
    lease_token VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    PRIMARY KEY (id),
    KEY idx_publication_jobs_ready (state,next_attempt_at_ms,lease_until_ms,created_at_ms,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS pulse_session_publications (
    session_key VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    generation VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    PRIMARY KEY (session_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS pulse_payload_parts (
    payload_key VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    part_index BIGINT NOT NULL,
    body MEDIUMBLOB NOT NULL,
    created_at_ms BIGINT NOT NULL,
    PRIMARY KEY (payload_key, part_index),
    KEY idx_payload_parts_age (created_at_ms,payload_key,part_index)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS pulse_usage_versions (
    generation CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    session_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '所属中心会话键',
    contribution_id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '独立于设备与本地generation的贡献键',
    position BIGINT NOT NULL COMMENT '会话结构化贡献顺序',
    observed_at_ms BIGINT NULL COMMENT '来源贡献UTC毫秒',
    model VARCHAR(128) COLLATE utf8mb4_bin NULL COMMENT '规范模型标识，NULL为未知',
    input_tokens BIGINT NULL COMMENT '输入Token，NULL为未知，缓存可能为子集',
    cached_tokens BIGINT NULL COMMENT '缓存输入Token',
    cache_write_tokens BIGINT NULL COMMENT '独立缓存写入Token',
    output_tokens BIGINT NULL COMMENT '输出Token',
    reasoning_tokens BIGINT NULL COMMENT '推理Token，是否计入输出遵守Provider语义',
    total_tokens BIGINT NULL COMMENT '按Provider口径的总Token',
    cost_micro_usd BIGINT NULL COMMENT '历史API等价成本整数微美元',
    reported_charge_micro_usd BIGINT NULL COMMENT '来源明确的实际收费整数微美元',
    pricing_version VARCHAR(128) COLLATE utf8mb4_unicode_ci NULL COMMENT '不可变价格证据版本，NULL为未定价',
    pricing_mode VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '历史成本舍入口径',
    input_price BIGINT NULL COMMENT '输入微美元每百万Token',
    cached_price BIGINT NULL COMMENT '缓存读取微美元每百万Token',
    cache_write_price BIGINT NULL COMMENT '缓存写入微美元每百万Token',
    output_price BIGINT NULL COMMENT '输出微美元每百万Token',
    cost_status VARCHAR(32) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'known、partial或unpriced',
    PRIMARY KEY (generation, session_key, contribution_id),
    UNIQUE KEY unq_usage_versions_position (generation, session_key, position),
    KEY idx_usage_versions_time (observed_at_ms, session_key, generation)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='中心去重结构化Token与历史成本贡献';

CREATE TABLE IF NOT EXISTS pulse_payload_owners (
    id VARCHAR(128) COLLATE utf8mb4_bin NOT NULL,
    payload_key CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    PRIMARY KEY (id),
    KEY idx_payload_owners_key (payload_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS pulse_paid_credits (
    id CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    client_id VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL,
    account_key CHAR(64) COLLATE utf8mb4_bin NOT NULL,
    local_scope VARCHAR(128) COLLATE utf8mb4_bin NOT NULL,
    limit_id VARCHAR(512) COLLATE utf8mb4_bin NOT NULL,
    state VARCHAR(32) COLLATE utf8mb4_bin NOT NULL,
    balance VARCHAR(49) COLLATE utf8mb4_bin NULL,
    has_credits BOOLEAN NULL,
    unlimited BOOLEAN NULL,
    observed_at_ms BIGINT NOT NULL,
    received_at_ms BIGINT NOT NULL,
    PRIMARY KEY (id),
    KEY idx_paid_credits_account_time (account_key,limit_id,observed_at_ms),
    KEY idx_paid_credits_client_time (client_id,observed_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS pulse_machine_usage_sources (
    session_key CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '中心会话键',
    client_id CHAR(36) COLLATE utf8mb4_bin NOT NULL COMMENT '采集机器身份',
    source_id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '同机器内仲裁选中的来源',
    session_id VARCHAR(255) COLLATE utf8mb4_bin NOT NULL COMMENT '用于检索的原始会话 ID',
    title VARCHAR(512) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '选中来源允许上报的会话标题',
    project_id CHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '选中来源的机器项目键',
    collected_at_ms BIGINT NOT NULL COMMENT '选中来源的采集时间 UTC 毫秒',
    complete BIGINT NOT NULL COMMENT '选中来源的快照是否完整',
    conflict BIGINT NOT NULL COMMENT '同机器内多个来源是否冲突',
    first_observed_at_ms BIGINT NULL COMMENT '入选计时事实最早发生时间，UTC 毫秒',
    last_observed_at_ms BIGINT NULL COMMENT '入选计时事实最晚发生时间，UTC 毫秒',
    untimed_models LONGTEXT COLLATE utf8mb4_unicode_ci NULL COMMENT '各模型的无时间事实计数，NULL 表示不存在',
    provider VARCHAR(32) COLLATE utf8mb4_bin NOT NULL DEFAULT 'codex' COMMENT 'Agent Provider',
    PRIMARY KEY (session_key, client_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Codex 单机已选来源的时间范围与覆盖';

CREATE TABLE IF NOT EXISTS pulse_retired_versions (
    kind VARCHAR(32) COLLATE utf8mb4_bin NOT NULL COMMENT '回收类型：usage_generation 或 payload_key',
    target_key VARCHAR(64) COLLATE utf8mb4_bin NOT NULL COMMENT '旧 generation 或 payload_key',
    session_key VARCHAR(64) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'usage_generation 所属会话键，payload_key 为空串',
    retired_at_ms BIGINT NOT NULL COMMENT '进入待回收队列 UTC 毫秒',
    PRIMARY KEY (kind, target_key, session_key),
    KEY idx_retired_versions_age (kind, retired_at_ms, target_key, session_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin COMMENT='切代与换主后待后台按键精准回收的旧版本索引';

CREATE INDEX idx_publication_jobs_lease ON pulse_publication_jobs (lease_until_ms);
CREATE INDEX idx_publication_jobs_cleanup ON pulse_publication_jobs (state,created_at_ms,id);
CREATE INDEX idx_publication_jobs_source ON pulse_publication_jobs (client_id,source_key,state,revision);
CREATE INDEX idx_publications_generation ON pulse_session_publications (generation);
CREATE INDEX idx_machine_usage_time ON pulse_machine_usage_sources (last_observed_at_ms,first_observed_at_ms);
CREATE INDEX idx_quota_provider_account_window ON pulse_quota_observations (provider,account_key,limit_id,window_kind,observed_at_ms);
CREATE INDEX idx_machine_usage_client_time ON pulse_machine_usage_sources (client_id,provider,last_observed_at_ms,first_observed_at_ms);
