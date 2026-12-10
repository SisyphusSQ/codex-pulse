# v0.21.3 中心数据库变更

2026-12-10，TOO-781。中心 schema v13 升至 v14，增加子代理父子关系与历史推理用量定向更正记录。程序内嵌 SQL，全量建库入口为同版本的 schema.Definition。升级后按上报证据逐条迁移，DDL 本身不改写已确认的用量。

| SQL | SHA-256 |
| --- | --- |
| [v14_mysql.sql](../../schema/v14_mysql.sql) | `242b197515f3a23b7a42f40bfa5bb85819eae739e7ea3b7ab1290164003418a1` |
| [v14_sqlite.sql](../../schema/v14_sqlite.sql) | `effea31c6b6f6375f3a515df086b4bc54a4dc4e8c8e83daddcc16520386fe3d0` |

先备份并升级中心，再逐机更新 Helper。停止写入后协调恢复数据库与旧二进制。见[回补手册](../../../../../docs/test/codex-subagent-backfill.md)和[版本记录](../../../../../CHANGELOG.md)。
