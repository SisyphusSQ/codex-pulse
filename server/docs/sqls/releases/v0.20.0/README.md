# v0.20.0 中心结构 v12 与 v13

本版本纳入 TOO-763 的 utf8mb4 结构与 TOO-769 的容量消费证明。Git tag 为 `v0.20.0`；实际构建与部署 commit 由同一 tag 及发布记录读回。运行时直接嵌入下列原始 SQL，不复制或改写已登记摘要。

| SQL 事实源 | SHA-256 |
|---|---|
| [v12_mysql.sql](../../schema/v12_mysql.sql) | `d1a75b65d537be5016453e87c455b3d3d0fe8d2af96daa37d72b66b8e657c815` |
| [v12_retained_usage_mysql.sql](../../schema/v12_retained_usage_mysql.sql) | `3ee239e4120a778ff9b40d686ee35b2c633dfb454c7989cb8ab35565e1746539` |
| [v13_mysql.sql](../../schema/v13_mysql.sql) | `c8fe2e1538e02dad5e9437cc4f25562895d6cbd317eec07327d6e84594a2a647` |
| [v13_sqlite.sql](../../schema/v13_sqlite.sql) | `ec4bc8c95f38a59b294bd591679db8125b1c5dcd64cffef81e14c9e60af60d37` |

- v12：新库使用完整 MySQL 定义；存量库由迁移器按实际结构处理字符字段和排序规则，旧用量留存表仅在原先存在时检查。SQLite 沿用已登记结构。
- v13：只追加 `pulse_capacity_evidence` 表和索引，保存账号绑定、额度池、脱敏 Home、消费范围与事实摘要，以及可选 AGY 分组/模型观测，不保存预测结果、正文或凭据。
- 升级顺序：停止同库旧中心写入、保存一致备份，启动新版 Server 自动迁移并读回 schema=13，随后更新 App/Helper（本机 schema=43）。未知摘要或结构漂移阻止启动；MySQL DDL 可能部分提交，失败不手改版本标记，修正后重入。
- 回退：使用匹配旧二进制与一致备份恢复到独立库，不能只替换旧程序。用户已授权本轮全部上线成功后删除本轮升级备份；删除后失去该次快照回退点。

开发阶段 SQLite 升级/重入/历史保留及聚焦测试已有通过证据；按用户要求不追加生产迁移演练、整页 smoke 或预测精度验收，未执行项不记为通过。归档本身不代表目标库已执行，实际部署读回以 Release 和 TOO-769 收尾评论为准。见 [容量验证](../../../../../docs/test/too-769-real-accounts.md) 与 [中心运维](../../../test/operations.md)。
