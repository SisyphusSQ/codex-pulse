# 中心数据库结构

结构版本为 13，SQL 为唯一事实源，运行时直接嵌入这些文件。

## v13 容量完整性证明（TOO-769）

证明表的可选 `models_json` 保存 AGY 当前模型及模型自身额度观测，不含原始响应或凭据；旧证明可为 NULL。

唯一新增 DDL 为 [MySQL v13](v13_mysql.sql) / [SQLite v13](v13_sqlite.sql)：`pulse_capacity_evidence` 记录经鉴权账号绑定的池、规则、脱敏 Home、来源代次、完整范围、采集/接收时间及事实 ID 集合摘要，不保存预测、正文或凭据。Home 和来源代次参与证明身份及读取隔离，不将不同来源拼成完整范围。历史 SQL 字节与已登记 v1..v12 摘要保持不变；运行时组合现有基线与新增表/索引，读回结构后才写 v13 标记。

升级前停止同库旧中心写入并保存一致备份，再由启动迁移器执行；随后更新 Helper，经 sync 能力协商发送新字段。MySQL DDL 可能持元数据锁，失败保留旧标记、修复后重入；SQLite 事务执行。回退需匹配旧二进制的一致备份，不能只回切程序。SQLite v12→v13、重入、历史保留及索引漂移已有自动化覆盖；实际 MySQL/SeekDB 升级与生产部署尚未执行。见 [验证](../../../../docs/test/quota-capacity.md)。

- [MySQL / seekdb 当前结构](v12_mysql.sql)：全部字符字段使用 utf8mb4，逐列显式指定 utf8mb4_bin 或 utf8mb4_unicode_ci。[旧用量表](v12_retained_usage_mysql.sql)只在已有实例保留使用。
- [SQLite 开发结构](center_sqlite.sql)：与 MySQL 相同业务字段和唯一性契约，独立于本机 App 的 SQLite。

时间使用 UTC 整数毫秒以保留既有观测语义；金额用整数微美元，配额比例用 MySQL DECIMAL，未知保留 NULL。凭证只存摘要，快照 payload 仅包含 typed 白名单业务事实，不含原始事件或内容。

HTTP 启动在监听前初始化空库，或将已登记 v1–v12 升级到 v13，再校验版本、摘要与字段。当前版本重复启动只做结构检查。`db init`、`db upgrade` 和 `db check` 保留为运维工具。MySQL 在同一连接持有库级迁移锁，先完成所需 DDL 与读回，再用事务提交派生数据与版本标记。迁移结束后从持锁连接显式释放命名锁，释放操作有独立的 15 秒预算。SQLite 初始化与升级保留事务。[MySQL 锁语义](https://dev.mysql.com/doc/refman/8.4/en/locking-functions.html)

## v12 字段排序与迁移读回

TOO-763 将 MySQL 协议新库的 30 张表直接建成 v12。148 个文本列中，111 个使用 `utf8mb4_bin`，37 个使用 `utf8mb4_unicode_ci`。其中四处 `local_scope` 使用相同的二进制排序规则，账号补绑、未绑定窗口的过滤和分组还要区分末尾空格。各字段的来源、业务用途和用例见[排序规则回归记录](../../test/too-763-seekdb-collations.md)。

存量升级只接受已登记的旧标记和摘要。迁移器从旧定义判断该版本应有的表列，读取实际结构后生成所需 DDL。升级前先核对主键、唯一索引和声明在表内的普通索引列序；主键或唯一键的比较规则改变时，按目标规则对完整复合键分组，按唯一键语义排除含 NULL 的行。冲突会报告表名和索引名并保留旧标记，所有此类检查通过后才开始执行 DDL。

`db check` 在 v12 读取标记、摘要、表与字段名、表默认排序规则，以及文本列的类型、排序规则和 NULL 属性。声明的索引要满足相应的唯一性和列序，表内和独立创建的完整列索引都核对是否误设前缀。同时比对账号设置表两个受管 CHECK 的表达式及 ENFORCED 状态。逐行数据一致性和权限矩阵另走隔离验收。旧库原有 `pulse_usage` 时同步校验留存表；v9 之后初始化且没有该表的库可正常升级。

未找到版本标记时，只有现存业务表全部为空才继续初始化。有原始事实或历史用量留存行时，应先核对恢复进度和原版本。

MySQL 的 DDL 可分次提交。seekdb 1.2 需要将表默认排序规则与列变更分开执行，重试时重新读取两者，只执行剩余部分。旧 seekdb 还要求先解除引用待改文本列的日期 CHECK。迁移在停写期间单独卸下该约束，修改字段后按目标 DDL 的原声明加回；在两个步骤之间中断时从实际列和约束状态续行。修订号 CHECK 保持生效，同名但表达式不同或已停用的受管 CHECK 会阻止迁移。某张表失败后，之前完成的 DDL 可能已经生效，目标结构核对及业务回填成功后才更新版本标记。修正冲突或权限并重入时，迁移器只执行剩余差异。若要回退，使用升级前的一致备份与匹配的旧二进制恢复到独立库。SQLite v11 到 v12 沿用原有结构和 SQL 摘要，只在结构检查通过后更新标记。迁移预算和 v11 备份的恢复步骤见[中心运维说明](../../test/operations.md)。

## 历史结构演进

现有 SQL 字节内容及头部历史说明保留，避免仅因执行方式变化就改写既有数据库使用的 checksum；当前调度规则以本页和启动迁移器为准。本次 TOO-523 以独立 [MySQL v3](v3_mysql.sql) / [SQLite v3](v3_sqlite.sql) 新增分片暂存和设备同步状态表；v3 完整结构为原 center_*.sql 加相应 v3 文件；当前 v4 继续追加 v4 文件，旧 SQL 字节不变。版本标记只在新增表与全部字段读回成功后更新。后续新增结构由开发者交付独立版本 SQL 与验证证据，用户无需关心执行步骤。

SQLite 只证明开发测试结果；SeekDB 的 MySQL 协议连接、DDL 和备份恢复有独立记录，不替代独立 MySQL 8.4 整体联调；后续按整体 runbook 在 Master 记录。

以下为 v1 最初开发阶段的历史说明。该阶段新增来源仲裁/调用统计/账号关联，并保留 nullable 的会话与贡献时间、缓存写入、历史费率和舍入口径。每次结构定义变化后 checksum 改变，旧的开发中心库会拒绝启动；使用新的隔离测试库，不覆盖本机应用库。已交付结构通过已登记升级演进并在启动时自动执行，不重写发布版本。

配额事实保存原始 local_scope、显式 association_scope 与实际 window_start_at_ms。Credits 保存有限库存、详情状态、按到期时间合并的 JSON 分布及 next_expires_at_ms；不含 raw credit ID，未知 next_reset_at_ms 保持 NULL。到期不被解释成 reset。

结构 v4 新增 [MySQL v4](v4_mysql.sql) / [SQLite v4](v4_sqlite.sql)：`pulse_session_capsules` 保存可重建的 TPS/缓存/完成状态投影，按 Session 索引；`pulse_retired_observations` 保存已精简额度事实的 ID 与摘要。迁移只新增表，后台精简由 `server.quotaMaintenance` 显式启用。v3 → v4 启动会读回新表字段后更新标记，SQLite 同时创建查询索引。四周期删除与重复观测精简须先备份，回滚到 v3 需要匹配旧二进制与备份库，不能只替换二进制。执行证据见[查询与保留验证](../../../../docs/test/center-query-retention-20261003.md)。

结构 v5 新增 [MySQL v5](v5_mysql.sql) / [SQLite v5](v5_sqlite.sql)：账号 Token 事实按稳定 ID 去重，采集来源与当前周期能力独立保存；只追加表/索引，不回填或删除旧数据。启动读回后更新标记。发布 SQL 见 [v0.15.3](../releases/v0.15.3/README.md)，归属及失败语义见[设计](../../../../docs/design/details/account-cycle-tokens.md)。


## v6 后台发布

TOO-582 追加 [MySQL v6](v6_mysql.sql) / [SQLite v6](v6_sqlite.sql)。v1..v5 已登记摘要可自动升级；不 ALTER、回填或删除旧表。新表记录最终待确认批次、不可见 usage 版本、原子发布指针及分段快照引用。新版本不可直接降级运行旧二进制；恢复须使用一致数据库备份，不能仅回切旧程序。未发布 SQL 与执行证据见 [unreleased](../unreleased/README.md)。

## v7 查询索引

[MySQL v7](v7_mysql.sql) / [SQLite v7](v7_sqlite.sql) 仅增加发布任务租约、清理排序、来源过滤与发布 generation 索引，不回填或删除事实。启动迁移器接受既有 v1..v6 登记摘要，以及现场确认的 MySQL v6 CRLF 摘要；旧 SQL 字节不改写。CREATE INDEX 的重入由迁移器检查并读回名称、列序及非唯一属性完成，不能直接重复执行原始 DDL。未知摘要、同名错误索引或当前结构漂移拒绝启动。MySQL DDL 可能持锁与占用空间，失败不提交标记，修复后可重启续行；SQLite 保持事务。

升级前保存一致备份与旧发行目录；schema 7 不可直接回切 schema 6 程序。原始验收证据仅存私有目录，脱敏结果见 [TOO-697](../../test/too-697-server-sql-scheduling.md)。

## v8 计费 Credits

TOO-702 追加 [MySQL v8](v8_mysql.sql) / [SQLite v8](v8_sqlite.sql)，仅新增 `pulse_paid_credits` 和索引，精确余额保存字符串；不 ALTER、删除或回填旧事实。空库和已登记摘要的 v1..v7 由既有启动迁移器执行，所有结构读回成功后更新版本；未知摘要仍拒绝。先升级中心，再启用采集扩展，Helper 通过 `/api/v1/sync` 能力探测兼容旧中心。降级须恢复匹配二进制的一致备份，不使用旧库覆盖更新后的账目。SQLite v7→v8、重入和历史保留已验证；MySQL 本次未执行，见[验收](../../../../docs/test/paid-credits.md)。

合并远端已发布 v7 索引后，本轮余额迁移使用 v8；已发布 v7 SQL 字节保持不变。此前开发库验证针对旧基线，本次合并收尾未重复测试。

## v9 用量版本表切换

TOO-724 使用 [v9 切换 SQL](v9_usage_cutover.sql)。部署前停止同库的旧中心写入并保存一致备份。迁移把生效的旧投影逐字段复制到 `pulse_usage_versions`，并给这些会话建立发布指针。已有指针的会话采用原发布代。

复制、设指针和写 v9 标记在同一事务完成。失败全部回滚，成功后重复启动只检查结构。新实例只初始化版本表，升级后的原表仅作为留存数据。普通快照和大快照统一发布版本，业务查询通过当前发布指针读取。如需程序回退，恢复匹配旧程序的 v8 备份到独立位置。见 [DEV 对账与运行记录](../../test/too-724-account-model-usage.md)。

## v10 机器采集用量

TOO-725 在 `pulse_machine_usage_sources` 保存每个 Codex 会话、每台机器选中的来源、计时事实的最早和最晚时间，以及无时间事实的分模型计数。时间索引与表结构由迁移器创建并读回。部署前停止使用同库的旧中心写入并保存一致备份。[MySQL](v10_mysql.sql) [SQLite](v10_sqlite.sql)

迁移按会话分批读取内联和已发布分片来源，在同一事务中补建数据并提交 v10 标记。来源、采集确认和 v9 发布指针持续作为历史数据保留。回填失败时事务回滚并保留旧标记，MySQL 已成功的 DDL 可在下次启动复用。需要回退时，用对应 v9 备份和二进制启动独立实例。

## v11 字符集对齐、五 Provider 机器索引与按键版本回收

TOO-752 追加 [MySQL v11](v11_mysql.sql) / [SQLite v11](v11_sqlite.sql)：

- MySQL 对齐 `pulse_device_sync.provider`、`pulse_retired_observations.(id, digest)`、`pulse_session_capsules.(id, session_key, client_id, facts_digest)`、`pulse_account_token_facts/sources/periods` 与 `pulse_paid_credits.provider` 的字符集与排序规则，避免跨表联查隐式转码导致索引失效。
- 为 `pulse_session_capsules` 新增可空 `session_role` 列，消除 AGY 会话列表对大快照正文的二次解码。
- 为 `pulse_machine_usage_sources` 新增 `provider` 列（默认 `'codex'`）及 `(client_id, provider, last_observed_at_ms, first_observed_at_ms)` 索引，扩展覆盖全部 5 Provider，并在升级事务内补建非 Codex 会话投影。
- 为 `pulse_quota_observations` 补 `(provider, account_key, limit_id, window_kind, observed_at_ms)` 索引。
- 新增 `pulse_retired_versions` 记录切代和换主产生的旧 `generation`/`payload_key`，供后台按键精准回收。

所有历史 SQL 文件字节保持不变。升级前保留一致备份，由启动迁移器按已登记 v1..v10 摘要自动升级并读回字段、索引与版本标记。
