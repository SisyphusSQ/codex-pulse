# OpenCode 2 用量汇总

Codex Pulse 在现有本机和中心汇总中展示 OpenCode 2 已记录可归属的 Token，来源标识为 `opencode / opencode_local`。来源、日桶、模型和年度活动使用同一批事实。费用汇总仍显示已计价来源的小计，OpenCode 2 用量标记为未计价。

## 来源与支持范围

| 来源 | 行为 |
| --- | --- |
| 具备 V2 `session_v2`、`session_message` 和 fork 字段的数据库 | 按终态消息实际保存的五项 Token 计量，兼容性由数据结构决定 |
| 仅有 V1 表、可识别为 V1 迁入的消息，或缺少可归属终态明细的来源 | 保留覆盖缺口。V1 分叉会复制历史用量，迁入后缺少排除副本的边界 |
| 内存库、WSL、容器、远端库、未配置的 Orca 托管库 | 设置可接入当前系统中已确认的本地数据库绝对路径 |

默认库是 `$XDG_DATA_HOME/opencode/opencode.db`，未设置 XDG 时基于用户主目录的 `.local/share`。Helper 读取其继承的 `OPENCODE_DB`，相对文件名在 OpenCode 数据目录内解析。`OPENCODE_CHANNEL` 已传入时解析频道文件名，latest、dev、beta、next、prod 与显式禁用频道库共用默认名。其他进程未继承到 Helper 的环境，以及 Orca 托管来源，可通过设置逐行填写绝对路径。同一枚磁盘文件经多个受支持路径可见时只读取一次。来源发现只读文件元数据，实际刷新在只读 SQLite 事务中验证 schema 和读取 WAL。Preferences v7 保存采集意图和显式路径，SQLite v44 增加 OpenCode 来源状态和结构化事实。

## 统计规则

- 五桶是未缓存输入、缓存读取、缓存写入、可见输出、推理。输入包含前三桶，输出包含后两桶，总量为输入加输出。2.4.5 可能按上下文长度调整已记录输入组成，因此这些值描述 OpenCode 保存的用量。
- 助手按源记录创建时间归属。压缩有可信开始时间和终态 Token 时纳入。五项均为非负整数且合计可精确表示时计量，明确记录的零仍计为已知。缺少可信时间或有效用量时保留覆盖缺口。会话累计与可归属明细的差额只作覆盖证据。
- 迁移保留 V1 原表时，可用相同的会话和消息 ID 识别旧消息。同一会话后续新增的 V2 消息仍按终态明细计量。[V1 分叉](https://github.com/anomalyco/opencode/blob/v1.16.2/packages/opencode/src/session/session.ts#L733-L758) · [V2 迁入](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/core/src/database/v1-migration.bun.ts#L673-L715)
- 升级首次刷新会重新读取旧采集器处理过的可读来源，恢复原日期和模型下的历史用量。后续刷新继续跳过未变化的库。已配对设备通过原上报分区发送修订，中心沿用既有七天历史保护规则。
- 已结算的助手和压缩事实可修订。fork 按父会话的 before / through 边界和原序列排除复制的前缀。父边界缺失时保留部分覆盖。副本用稳定 Session 和操作身份去重，独立等值操作仍分别计量。
- Collector 只向 Pulse 保存标识、时间、路由、Token 和来源状态。完整路径只在本机显式来源设置使用。后台上报使用脱敏 Session carrier，费用留空，复用中心的来源集合、canonical 仲裁与修订语义。
- 已成功采集的默认库临时失联时保留在原上报分区。有其他可读库时继续发送可见用量，快照标为部分覆盖。只有当前范围内的库都已完成有效刷新，才允许完整快照和确认删除。
- 缺文件、锁竞争或读取错误保留上一次有效事实。读取完整并确认缺失才清除该源事实。禁用保留历史。旧中心未声明 OpenCode 汇总能力时保留本地事实和已排队批次，其他 Provider 照常同步。

## 在客户端查看

- macOS 和 Windows 在「汇总」查看 OpenCode 2 的来源贡献、趋势和模型。需要添加本机数据库时，在「设置」的来源配置中每行填一个绝对路径。
- 中心 Web 在现有概览和用量中选择「OpenCode 2」，也可沿用日期与设备筛选。全局视图按 canonical 去重，单设备视图保留该设备采集的用量。

OpenCode 上游依据见 [2.4.5 用量实现](https://github.com/anomalyco/opencode/blob/v2.4.5/packages/core/src/session/usage.ts)、[消息终态投影](https://github.com/anomalyco/opencode/blob/v2.4.5/packages/core/src/session/message-updater.ts)、[fork 投影](https://github.com/anomalyco/opencode/blob/v2.4.5/packages/core/src/session/projector.ts)及[数据库路径规则](https://github.com/anomalyco/opencode/blob/v2.4.5/packages/cli/src/database-path.ts)。端到端验收与已知缺口维护在 [TOO-771](https://linear.app/sisyphus-sq/issue/TOO-771)。
