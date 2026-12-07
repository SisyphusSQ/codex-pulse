# 未发布结构

TOO-769 的 schema v13 仅追加容量完整范围证明表与索引，唯一 DDL 为 [MySQL](../schema/v13_mysql.sql) / [SQLite](../schema/v13_sqlite.sql)，不复制第二份 SQL。升级、先中心后 Helper 的顺序、失败重入及回退见 [schema](../schema/README.md#v13-容量完整性证明too-769)。没有执行真实环境迁移或部署。

TOO-763 将 MySQL 协议中心升级至 schema v12。先保存一致备份并停止同库旧中心写入，再由启动迁移器核对实际字段与键、预检目标规则下的冲突并逐表升级。MySQL DDL 分步生效，发生错误时保留旧标记，处理错误后用同一版本续行。空库及已登记旧库共用[目标定义](../schema/v12_mysql.sql)，旧库中已有的 `pulse_usage` 使用[留存表定义](../schema/v12_retained_usage_mysql.sql)。SQLite 结构沿用 v11。字段取舍、实际执行结果与回退条件见[隔离验收](../../test/too-763-seekdb-collations.md)。

TOO-752 的中心结构 v11 已归入 [v0.19.5 发布档案](../releases/v0.19.5/README.md)。

TOO-725 增加按日期读取机器用量的范围索引。启动迁移器创建表和索引，按同机器、同会话的原规则选来源，再将派生数据与 v10 标记一并提交。前置条件是已登记的结构、停止同库旧中心写入及一致备份。DDL 唯一来源为 [MySQL / SeekDB v10](../schema/v10_mysql.sql) 和 [SQLite v10](../schema/v10_sqlite.sql)。

TOO-724 使用 [v9 用量切换 SQL](../schema/v9_usage_cutover.sql)。适用于已登记的中心结构，先停止旧中心写入并备份，再由启动迁移器在一个事务中拷贝有效旧用量、设发布指针和写版本标记。实际验证见 [DEV 验收](../../test/too-724-account-model-usage.md)。

以下 TOO-478/483/513 段为初始设计与开发历史；中心 v2 已随 v0.15.0 交付，段内当时的“未发布/未执行”不代表当前环境状态。TOO-523 v3 已转入 [v0.15.1 发布档案](../releases/v0.15.1/README.md)，运行时仍只使用 schema。结构 v4 已有 2026-10-03 的 SeekDB 生产与 DEV 读回，构建为 `v0.15.1+center.9dbb1c5`，机器为 SQMC04，见下文及 [查询保留](../../../../docs/test/center-query-retention-20261003.md)；该读回不是独立 MySQL 8.4。结构 v5 已有 [v0.15.3](../releases/v0.15.3/README.md) 档案。TOO-478、TOO-483、TOO-513 段里的 Not Run 是交付前记录，现行状态以 [schema README](../schema/README.md) 与上述 runbook 为准。

TOO-478：中心初始结构 v1，完整初始化 SQL 位于 ../schema/center_mysql.sql 和 center_sqlite.sql，由运行时嵌入；不复制成第二份初始化 SQL。没有已发布中心版本，不建立虚构 releases/vX.Y.Z。

SQLite 开发场景覆盖初始化、重入、重启读回、不兼容拒绝、事务回滚和唯一约束。MySQL 实际执行 Not Run，待用户提供环境；正式版本归档时记录真实 tag、摘要及执行证据。

TOO-483：在同一个未发布初始结构中增加原始 default 历史的 association_scope、实际 window_start_at_ms、Credits 详情状态/到期汇总/next_expires_at_ms；与 reset 分开。两种 dialect 完整 SQL 和 DO 同步，SQLite 新隔离库验证通过。旧开发库摘要不匹配时拒绝启动，不自动 ALTER 或覆盖；没有已发布的升级前提，因此不提供无适用对象的重复升级 SQL。真实 MySQL 执行仍为 Not Run。

TOO-513：中心结构v2新增独立订阅设置。新环境使用完整schema；v1 环境更新二进制后由启动迁移器自动升级；`db upgrade` 保留为运维入口，常规备份仍保留。对应20261002_TOO-513_subscriptions_mysql.sql和sqlite.sql仅新增表，由升级程序校验v1摘要、读回所有结构并提交版本标记。SQLite隔离升级验证通过；MySQL实际执行Not Run，不以SQLite替代。

TOO-523：结构 v3 增加分片暂存和设备有限同步状态。SQL 唯一事实源为 [MySQL v3](../schema/v3_mysql.sql) / [SQLite v3](../schema/v3_sqlite.sql)，不复制第二份 DDL；先保留 v1/v2 定义，再执行新增表与字段读回、更新标记。计划版本 v0.15.1。SQLite 初始化、v1/v2 升级与历史保留已验证；DEV SeekDB 的 MySQL 协议入口完成 v2 备份、恢复演练、v3 升级及既有表指纹保留。此段「独立 MySQL 8.4 与生产执行尚未完成」是 v0.15.1 归档前状态；生产 v3 读回见 [多机 runbook](../../../../docs/test/multi-machine-reporting.md) 的 v0.15.1 节，该读回仍不包含独立 MySQL 8.4。

TOO-724 与 TOO-725 已归档到 [v0.19.0](../releases/v0.19.0/README.md)。

## 查询优化与四周期保留：结构 v4

- 事实源：[MySQL v4](../schema/v4_mysql.sql)、[SQLite v4](../schema/v4_sqlite.sql)。不复制第二份 DDL，归属本轮中心性能优化，正式版本尚未指定，不改写 v0.15.1 档案。
- 前置条件：空库或摘要匹配的 v1/v2/v3；先备份。先创建退役幂等表和 Session 指标投影表/索引，读回字段，最后更新结构标记。重复启动不重写当前标记；MySQL DDL 不保证整体回滚。
- 副作用：结构升级自身不删除原始事实；开启 `server.quotaMaintenance` 后启动及每小时精简额度。指标投影由上报事务维护，旧数据分批补建；退役摘要用于拒绝修改同一事实并确认原样补传。
- 验证：SQLite v3 升级、既有事实保留、初始化/重入测试通过；真实 SeekDB 备份恢复演练和执行结果见[验证记录](../../../../docs/test/center-query-retention-20261003.md)。SeekDB 的 MySQL 协议结果不等同于独立 MySQL 8.4 验收。

TOO-529 的 v5 SQL 已纳入明确计划版本 [v0.15.3](../releases/v0.15.3/README.md)，原始事实源仍为 schema/v5_*.sql；开发验证与真实执行状态分别记录，未回填历史。


- [20261013_TOO-582_publications.sql](20261013_TOO-582_publications.sql)：schema v5→v6 的追加 MySQL 表及索引；唯一执行入口为启动迁移器，顺序为先中心后 Helper。不改动旧分片、receipt、来源、配对；CREATE IF NOT EXISTS 可重入，DDL 失败不得写版本标记或监听。尚未归档正式版本，环境执行结果以本轮私有证据和脱敏验收摘要为准。

TOO-582：2026-10-13 私有生产 MySQL 兼容协议环境已执行 v5→v6 并读回版本/摘要，旧分片正常续传；见[验收摘要](../../test/reporting-publications-2026-10-13.md)。正式版本归档与独立 MySQL 8.4 验收仍未执行。

TOO-697 schema v7 查询索引已归档至 [v0.17.3](../releases/v0.17.3/README.md)，实际执行证据与 SQL 归档分开记录。

TOO-702：未发布结构 v8 的唯一 DDL 为 [MySQL](../schema/v8_mysql.sql) / [SQLite](../schema/v8_sqlite.sql)，不复制第二份 SQL。仅追加官方计费余额事实及索引，SQLite 升级/重入/历史保留和本机真实上报已验证；MySQL、生产和正式版本归档未执行。验收见[Credits](../../../../docs/test/paid-credits.md)。

TOO-702 已纳入目标版本 [v0.18.0](../releases/v0.18.0/README.md) 的 v8 SQL 档案；此前基于旧 main 的 v7 草案不覆盖已发布 v7。

TOO-763 / TOO-769 的结构 v12、v13 已纳入 [v0.20.0 交付档案](../releases/v0.20.0/README.md)，SQL 字节和摘要不变；归档不代表生产执行或验收通过。
