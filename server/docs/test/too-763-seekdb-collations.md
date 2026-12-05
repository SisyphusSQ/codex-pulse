# TOO-763 中心库字符集和排序规则

适用于中心 Server schema v12。当前 30 张表共 148 个字符列。另有部分旧库保留 v9 切换前的 `pulse_usage`，迁移时保留全部原始行。

## 字段映射

下表按 v11 最终定义归并历次 ALTER。每个单元格列出同一规则的列名。旧 ASCII 列统一迁到 utf8mb4；已有 bin 列保持区分大小写。三个原 0900 的 local_scope 与付费 Credits 的同名列统一为 bin。其余文本统一使用 unicode_ci。胶囊表中标有 * 的三个字段原来只指定 utf8mb4，实际旧排序规则随引擎。v12 DDL 显式列出每个字符列的规则，索引列序、字段类型和 NULL 约束以[当前结构](../sqls/schema/v12_mysql.sql)为准。

| 表 | ascii_bin → utf8mb4_bin | 已有 utf8mb4_bin | 0900 → utf8mb4_bin | 0900 或默认 → utf8mb4_unicode_ci |
|---|---|---|---|---|
| `pulse_schema` | `checksum` | — | — | — |
| `pulse_clients` | `id`, `secret_hash`, `csrf_hash` | — | — | `purpose`, `name`, `origin` |
| `pulse_pairings` | `code_hash` | — | — | `purpose`, `name` |
| `pulse_batches` | `client_id`, `batch_id`, `digest` | — | — | — |
| `pulse_projects` | `id`, `client_id`, `group_id` | `provider`, `local_id` | — | `name` |
| `pulse_session_sources` | `id`, `session_key`, `client_id`, `digest` | `home_id`, `source_kind` | — | `payload` |
| `pulse_sessions` | `id`, `project_id`, `canonical_source_id` | `provider`, `session_id`, `source_kind`, `session_kind` | — | `title` |
| `pulse_accounts` | `id` | `provider`, `account_id` | — | `email`, `plan` |
| `pulse_quota_observations` | `id`, `client_id`, `account_key` | `provider`, `limit_id`, `window_kind`, `association_scope` | `local_scope` | `observation_id`, `validity`, `source`, `history_origin` |
| `pulse_reset_credits` | `id`, `client_id`, `account_key` | `provider` | `local_scope` | `status`, `details_status`, `expiry_schedule` |
| `pulse_device_status` | `client_id` | `provider` | — | `version`, `status` |
| `pulse_session_canonical` | `session_key` | — | — | `payload` |
| `pulse_invocations` | `session_key`, `invocation_id` | `kind`, `tool_name` | — | `outcome` |
| `pulse_account_bindings` | `id`, `client_id`, `account_key` | `provider` | `local_scope` | — |
| `pulse_account_settings` | `account_key` | — | — | `alias`, `manual_plan`, `date_kind`, `membership_date`, `time_zone` |
| `pulse_snapshot_chunks` | `client_id`, `source_key` | — | — | `payload` |
| `pulse_device_sync` | `client_id` | `provider` | — | `sync_state`, `full_sync_state` |
| `pulse_retired_observations` | `id`, `digest` | — | — | — |
| `pulse_session_capsules` | `id`, `session_key`, `client_id`, `facts_digest`, `session_role` | — | — | `kind`\*, `throughput`\*, `cache_usage`\* |
| `pulse_account_token_facts` | `id`, `account_key` | `provider` | — | — |
| `pulse_account_token_sources` | `id`, `fact_id`, `client_id` | — | — | — |
| `pulse_account_token_periods` | `id`, `account_key`, `client_id` | `provider` | — | — |
| `pulse_publication_jobs` | `id`, `client_id`, `batch_id`, `digest`, `source_key`, `state`, `failure_code`, `lease_token` | `body` | — | — |
| `pulse_session_publications` | `session_key`, `generation` | — | — | — |
| `pulse_payload_parts` | `payload_key` | — | — | — |
| `pulse_usage_versions` | `generation`, `session_key`, `contribution_id` | `model` | — | `pricing_version`, `pricing_mode`, `cost_status` |
| `pulse_payload_owners` | `id`, `payload_key` | — | — | — |
| `pulse_paid_credits` | `id`, `client_id`, `account_key`, `local_scope`, `state`, `balance` | `provider`, `limit_id` | — | — |
| `pulse_machine_usage_sources` | `session_key`, `client_id`, `source_id`, `project_id` | `session_id`, `provider` | — | `title`, `untimed_models` |
| `pulse_retired_versions` | `kind`, `target_key`, `session_key` | — | — | — |

历史留存表 `pulse_usage` 的 session_key、contribution_id、model 为 bin，pricing_version、pricing_mode、cost_status 为 unicode_ci；现行新库直接使用发布代际表。见[旧用量表目标定义](../sqls/schema/v12_retained_usage_mysql.sql)。

### 字段用途和比较契约

| 字段组 | 参与的读写 | 必须保持的结果 |
|---|---|---|
| 设备、账号、Session、批次、凭据摘要、Provider | 主键、唯一索引、鉴权、幂等以及跨表 JOIN；设备状态按 `(client_id, provider)` 更新和回读 | 不同账号、设备和 Provider 隔离；同批同内容返回原回执，旧同步状态不得覆盖新记录。账号按 Provider 与原始账号 ID 派生键识别，同邮箱的独立账号各自保留。 |
| 四处 `local_scope` 和关联证明 `association_scope` | Go 用原字符串计算绑定键。补绑按设备、Provider、未归属标记和精确作用域筛选；未绑定窗口的 DISTINCT、逐窗过滤和端点分组也使用作用域。付费 Credits 在写入前确认绑定，按账号及限制项取数 | 同一设备上的大小写、重音、尾空格或 emoji 不同的作用域分别归属。列等值和长度共同判断，允许使用作用域索引。归属同一账号后，窗口枚举忽略原设备和作用域；显式关联仍保留原始历史 scope。 |
| 客户端名、项目名、Session 标题、邮箱和备注 | 客户端 SQL 按 `name,id` 排序。项目和 Session 的名称排序在 Go 中比较，平手按 ID 排定。邮箱与备注是账号资料 | 客户端允许按 unicode_ci 新权重排列，在名称同权重时以 ID 稳定分页。项目和 Session 延续原 Go 排序。设备补报空白邮箱或套餐须保留已有非空资料。 |
| 套餐、状态、类型 | `LOWER(plan)` 决定 Codex 窗口可见性；额度的 source、history_origin、validity 参与首末点分组。胶囊的 `(kind,id)` 用作主键和 JOIN，状态等封闭值沿用协议校验 | `plus`、`PLUS` 识别为同一套餐，末尾多一个 ASCII 空格的 `plus ` 不命中。seekdb 的 `plús` 继续命中。合法状态和来源的窗口、分组及筛选保持一致。 |
| 来源正文、胶囊、发布代际、Token 与金额 | 内联来源直接读取，分片来源用 `source:` 和源 ID 关联 owner，再按序重组。胶囊缺失时从 JSON 读完成和删除标记。用量按 `(session_key,generation)` 只取当前发布代 | 原始内容与分片摘要可回读；胶囊的 false 能覆盖 JSON 的 true。同值的两条有效贡献仍计两条，历史代不重计，NULL 与零、整数 Token 和微美元各自保真。 |

实现入口包括[补绑写入](../../internal/repository/mysql/reporting_repo/reporting.go)、[额度窗口](../../internal/repository/mysql/quota_repo/windows.go)、[套餐过滤](../../internal/repository/mysql/quota_repo/quota.go)、[统计查询](../../internal/repository/mysql/statistics_repo/statistics.go)、[列表排序](../../internal/service/statistics_srv/statistics_lists.go)、[胶囊回退](../../internal/repository/mysql/statistics_repo/capsules.go)和[发布指针](../../internal/repository/mysql/reporting_repo/payload.go)。

### 目标引擎实测的字符变化

在隔离 seekdb 1.4.1 上，`utf8mb4_unicode_ci` 将 `ß` 与 `ss`、预组 `é` 与 `e` 加 U+0301 判为相等；`general_ci` 对这两组均判为不同，同时将 `ß` 与单个 `s` 判为相等。三个候选均将尾随 ASCII 空格作补齐比较。原 0900 与目标 unicode_ci 的历史对照中，`a` 和 `a ` 由不等变为相等，`ẞ` 和 `ss` 由相等变为不等。本次还测得 unicode_ci 将 `😀` 与 `😁` 判为相等，而 bin 区分两者。展示文本接受新权重。同一唯一键的其他分量相同时，若两行仅在目标规则忽略的尾空格上不同，新写入可返回重复键错误 1062；存量升级在 DDL 前预检并报告这种冲突。作用域与其他身份字段按上表的不变量验证。

128 个 ASCII 码点在目标 bin 列逐个写入后均可按原字节读回，二进制规则下 UNION 保留大小写不同的两行。NULL 参与等值比较仍返回 NULL，空串与空串相等。原 ASCII 列迁入 utf8mb4 后，数据库允许存储非 ASCII；合法 Provider、摘要与其他受约束值继续由各自写入路径约束。

### 可重复的业务夹具和查询计划

三个聚焦测试在临时 SQLite 与隔离 seekdb 1.4.1 上均已通过。指定 `APP_TEST_INTEGRATION=1` 及已初始化测试库的绝对配置路径 `APP_TEST_CONFIG` 可运行真实引擎用例；夹具事务自动回滚。测试使用参数化 SQL，断言来源身份、原始值和汇总结果。[作用域与套餐](../../internal/repository/mysql/quota_repo/collation_test.go) · [来源与胶囊](../../internal/repository/mysql/statistics_repo/sources_test.go) · [已发布用量](../../internal/repository/mysql/statistics_repo/usage_test.go)

| 用例 | 隔离 seekdb 上的非空断言 |
|---|---|
| `TestScopeCollation` | 七个同设备同 Provider 的作用域覆盖大小写、尾空格、组合重音和两个不同 emoji。验证 7 个原始窗口、每窗 3 行、14 个首末端点。只绑定一个作用域后匹配 3 条额度、1 条 Reset Credits；再把第二个作用域绑定到同账号后窗口合并。 |
| `TestSourceCollation` | 一条内联来源和一条两分片来源按原串重组；两条记录分别走缺胶囊 JSON 回退和已存在胶囊分支，覆盖 true 与 false。 |
| `TestUsageProjectionPreservesFactsAndPublishedGeneration` | 时间索引查询及热力图均取到 3 条计时事实，再单独取到 1 条无时间事实。覆盖两条数值相同的贡献、旧代过滤、NULL、超过 2⁵³ 的整数 Token、微美元成本和实际收费。 |

同一套 repository 生成的 SQL 在隔离恢复的正式 `pulse` 备份上做了 `EXPLAIN EXTENDED`。窄时间范围用量采用 `idx_usage_versions_time`，年度热力图采用 HASH JOIN；宽范围来源从 `idx_session_sources_session` 按索引扫描，以嵌套循环取会话、owner 和分片。历史补绑 UPDATE 使用 `idx_quota_pending` 范围扫描，额度端点通过主键 TABLE GET 回读。未绑定窗口的完整 SELECT 在非空小夹具选择 `idx_quota_pending`，在备份样本上选择 `idx_quota_provider_account_window`。备份上的补绑仅取计划；实际写入、行数和归属由隔离夹具验证。在正式备份上单次读取，7 天用量 30,116 行耗时约 0.29 秒，年度热力图读取 808,472 行耗时约 2.57 秒，宽范围来源 9,624 行耗时约 6.70 秒。耗时仅用于定位本次查询计划。私有 `fixture-explain-*.json` 和 `repository-explain-restored-pulse-private.json` 留存 SQL、参数、计划及对应结果元数据。

## 五个备份库的升级与重启

本次使用 2026-12-04 已校验的 1.2 备份，在 sqmc04 的独立 seekdb 1.4.1 上恢复。正式库在下表指正式库的**备份副本**。五库各自保留原版本标记，由同一中心二进制完成升级。

| 备份库 | 原 schema | 升级前行数 | v12 重启后行数 |
|---|---:|---:|---:|
| `pulse` | 10 | 7,364,806 | 7,367,628 |
| `pulse_dev` | 9 | 70,557 | 72,098 |
| `pulse_dev_too725_027057cc7787` | 10 | 16,360 | 16,360 |
| `pulse_too582_20261013` | 6 | 180,557 | 180,558 |
| `pulse_too582_final_20261013` | 6 | 64,807 | 64,808 |

1. 用备份摘要和这五个库的允许清单限定输入。按旧库 `SHOW CREATE TABLE` 的列和索引解释备份。仅转换 DDL 的字符定义，保留各库自己的旧版字段集及留存表，旧引擎的物理存储选项采用目标默认值。数据 `INSERT` 原样流入每库独立的临时表，不对数据文本做替换。其他项目的对象不进入样本。
2. 临时表先保留所有重复行。按原主键和唯一索引的完整有序键、实际前缀、目标比较规则和 NULL 语义查重。158 个键零冲突后，才重建带原索引和约束的目标旧版本库并导入同一批数据。1,175 个原列和 487 个索引列条目逐项对照；恢复后 144 张表、7,697,087 行的完整内容及重复次数均匹配 1.2 基线。
3. 为每个独立目标库分别执行 `codex-pulse-server --config <该库私有配置> db upgrade` 和 `db check`。如需调整执行时间，使用 `database.migrationTimeout`。除 v12 字符规则外，早于 v11 的库还执行原发布代切换和机器用量等既有迁移。按发布指针取有效贡献，逐行对比 1,002,396 条贡献及按 Provider 汇总的 Token 与整数微美元；五库均相同。
4. 正常关闭并重新启动隔离数据库，再以新连接读回版本、字段规则、原 Pulse 账号的权限矩阵、正确凭据与错误密码拒绝。重启前后 154 张表的 7,701,452 行内容和重复次数完整一致。重放 42 条历史 SQL，核对类型、取值、有序查询的顺序与无序查询的多重集合；42 条均匹配，其中 13 条两侧均为空，另以上节非空夹具覆盖关键路径。
5. 在独立空库通过真实应用完成初始化、管理员与两个采集器授权、上报、切换发布代和重放。相同批次内容返回原回执，改动同 ID 内容返回 HTTP 409；无效采集凭据返回 401，浏览器管理员代替采集器上报返回 403。重启后用已有采集凭据再次取得原回执；两个 Session 和两个项目的逐页读回一致，设备及 Provider 状态分别保留，统计结果为 34 Token、14 微美元。连接池先后建立两个新物理连接，逐一读回字符集与会话规则。

隔离故障夹具覆盖两类恢复。目标规则下冲突的复合键使升级报出表和索引名，两条原行及 v11 标记保留。另一个库在首表 DDL 成功后遇到下一表权限不足，保留旧标记，修正本库权限后重试通过 `db check`。未知版本和冲突库在 HTTP 监听前拒绝启动。各异常证据保存在 `migration-failure-proof.json`。

## 复核入口与证据

从 `server/` 执行聚焦用例。真实引擎测试使用仅指向隔离库的私有配置。`TestIsolatedComponents` 自行创建并清理探针表，业务夹具需要预先初始化的专用库。

```sh
go test ./internal/repository/mysql/schema_repo ./internal/service/quota_srv ./app/cmd
APP_TEST_INTEGRATION=1 APP_TEST_CONFIG=/private/too763/fixture.yml \
  go test -count=1 ./internal/repository/mysql/quota_repo ./internal/repository/mysql/statistics_repo \
  -run 'TestScopeCollation|TestSourceCollation|TestUsageProjectionPreservesFactsAndPublishedGeneration'
APP_TEST_INTEGRATION=1 APP_TEST_CONFIG=/private/too763/fixture.yml \
  go test -count=1 -tags integration ./app/cmd -run TestIsolatedComponents
```

验收构建基于 `fc5adf1197d3` 的 TOO-763 工作区，最终 Server 二进制 SHA-256 为 `d8b5b8315058d0cc2a043f5491c14fc30d8922713dd0772229bc3d7a2f7b169d`，MySQL v12 标记摘要为 `2f1ab7ed08849ec95be890232eff4333d197a0002d7b65293f00fcee818de634`。多库对账和查询重放的 SQL、参数、计划、列类型、样本版本及逐表摘要保存在 sqmc04 本轮私有目录 `too-763-P0UbVtCQ/`。重点文件位于 `evidence/` 下的 `source-target-field-inventory.json`、`metadata-proof.json`、`preflight-*.json`、`all-hashes-after_restart.json`、`restart-replay-42.json`、`integration-after-restart.log` 和 `app-after-db-restart.log`。私有 `scripts/` 保留当时的导入、重放和 HTTP 夹具。

本轮验收完成后已正常停止专用实例，数据库和 HTTP 端口均无监听。独立上游 MySQL 8.4、跨项目总体验收及生产切换另行验证。生产回退需恢复与旧二进制匹配的一致备份，并对账备份之后的新事实。[运维手册](operations.md)

## 在既有 seekdb 1.2.0 中上线

1. 读回实例版本、端口、库名、旧中心发行目录和 schema 摘要。先使用同一旧实例中的 DEV 库，以原生 ascii_bin 主键、0900 索引列和原始数据走完整升级。1.2.0 会对同时变更表默认规则和字段的 DDL 返回 1235。迁移器分别执行表默认规则和同表字段变更，后者可合并多个 MODIFY 和 ADD。
2. 停止对应环境的中心 LaunchAgent，检查 HTTP 已停止。使用私有客户端配置执行单库一致备份，校验 SHA-256，记录本次备份目录和旧发行。读回停写时的行数、包括重复行和 NULL 的内容摘要、当前发布代的贡献条数与 Token、微美元。
3. 用候选二进制和原库配置执行 `db upgrade`。旧引擎也会拒绝直接变更被日期 CHECK 引用的列；迁移器在同一停写窗口内处理已登记约束并读回。如果中断，先查旧标记和已完成的结构，修正实际错误后用同一候选续行。只有空表且缺少标记时可续行初始化；库内已有业务行却缺少标记时，应在备份中核对来源版本。保留原行和原标记。
4. 在停写窗口用 `db check` 读回 v12、四列作用域、索引及留存表。比较已发布贡献和业务表内容，核对绑定证明的原始作用域（含设备、Provider 和尾空格）。通过后用原 macOS 服务脚本将同一发行包安装到该环境，读回发行摘要、进程、HTTP 健康与业务入口。DEV 完成后，在原生产库按同样顺序操作。
5. 按本次清理授权，完成生产读回后删除为本次停写窗口创建的单库备份。授权范围以本次记录的精确目录为准。出现迁移或对账失败时，保留该备份用于恢复。

### 将 v12 表结构迁至 seekdb 1.4.1

目标建库使用仓库里的 [v12 结构 SQL](../sqls/schema/v12_mysql.sql)。如果源库已有 `pulse_usage`，再执行[留存表 SQL](../sqls/schema/v12_retained_usage_mysql.sql)。两份文件可在目标空库原样执行。1.2 的原生 `SHOW CREATE TABLE` 和默认 `mysqldump` 会附加引擎物理选项。1.4.1 对 `REPLICA_NUM=1` 等选项报 1064，对旧压缩名 `zstd_1.3.8` 报 1210。

结构建好后，按同一快照从源库导出纯数据，关闭触发器、表锁和键启停指令。包括 `pulse_schema` 在内的目标表必须为空，导入完成前保持目标中心停机。下例中的客户端配置分别限定到源和目标专用库；实际执行前核对端点、源 schema v12 摘要及一致快照。

```sh
mysql --defaults-file="$TARGET_CNF" "$TARGET_DB" < server/docs/sqls/schema/v12_mysql.sql
# 仅源库有 pulse_usage 时执行下一行
mysql --defaults-file="$TARGET_CNF" "$TARGET_DB" < server/docs/sqls/schema/v12_retained_usage_mysql.sql
mysqldump --defaults-file="$SOURCE_CNF" --single-transaction --quick --hex-blob \
  --no-create-info --no-tablespaces --skip-triggers --skip-add-locks --skip-lock-tables \
  --skip-disable-keys --column-statistics=0 --set-gtid-purged=OFF "$SOURCE_DB" > "$PRIVATE_DATA_SQL"
mysql --defaults-file="$TARGET_CNF" --binary-mode --local-infile=0 "$TARGET_DB" < "$PRIVATE_DATA_SQL"
```

导入后先用对应配置执行 `db check`，对账表结构、约束、原始行多重集合、有效贡献和账号归属，再按迁移窗口启用写入。认证和授权由独立的账号迁移流程负责。

## 2026-12-06 既有 1.2.0 上线结果

上线中心版本为 `v0.19.6+center.3a41c6ebe831`，DEV 和生产的二进制 SHA-256 均为 `d14a3faff6bb6fa6a4d425ae45c46bf24ed3d10b2550abc327eade3b7f321bd8`。在 sqmc04 既有 seekdb 1.2.0 上，先从 DEV 的 v9 升级，实际遇到日期 CHECK 阻止改列，保留旧标记；修复后从原处继续，v12 重入成功。12 张稳定事实表的 23,107 行、13,923 条已发布贡献均与停写前一致。

生产 `pulse` 于北京时间 00:19 至 00:35 完成停写、备份、v11→v12 及恢复服务。数据库实例的端口和进程 PID 均保持原值。30 张业务表的 7,640,462 行逐表、逐列、多重集合一致，820,802 条有效贡献及分 Provider 的 Token、整数微美元一致。版本表单列核对。对已归属的 23,886 条付费 Credits、21,570 条配额观测及 10,561 条 Reset Credits，按设备、Provider 和原始作用域核对，全部匹配相同账号的精确绑定。未归属和历史未关联的数量也与切换前一致。

原生无数据导出在 1.4.1 的独立空库中因物理表选项返回 1064。用仓库两份 v12 SQL 建表后，与**实际生产 v12 元数据**核对，31 张表的默认规则、257 列的顺序、类型、NULL、默认值、排序规则、附加属性与注释，123 个索引键部和 2 个启用的 CHECK 均逐项一致。含旧用量留存表共 114 个 bin、40 个 unicode_ci 字符列。1.4.1 验收只涉及隔离实例；线上后端仍为 1.2.0。恢复服务后 `db check` 通过，`/ready`、`/health`、首页及授权指标接口返回 200，数据库指标 `pulse_metrics_database_up` 为 1。

正式中心上线后已观察到原有采集器成功上报。按本次授权，DEV 和生产停写时各自生成的单库备份均已删除，两个精确目录均已回读为不存在。跨项目每日备份和既有发行物保持原有保留策略。私有对账记录保存在本轮发布目录的 `prod-before.json`、`prod-after.json`、`production/scope-before.txt`、`production/scope-after.txt` 及 `production/traffic-readback.json`。1.4.1 隔离验收已结束，专用端口已关闭。
