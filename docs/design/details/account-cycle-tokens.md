# 当前账号额度周期已记录 Token

## TOO-769 实际窗口与完整消费证明

Codex 新增经 `account_usage_windows_v2` 协商的 `AccountTokenUsage.version=2`，接受当前真实短/周/月窗口；旧 `version` 缺省的 Codex 周窗身份、不可变 outbox 和游标保持兼容。非周窗使用独立持久游标，按账号与真实起止去重，仍须验证 Home 及确认区间，绝不把 Home 总量补归当前账号。中心按实际窗口时长隔离周期能力与模型明细。

容量预测另需 `capacity_evidence_v1`：来源声明账号、明确池、规则、完整起止范围、事实数量与稳定 ID 集合摘要；没有标题、路径、正文、凭据或本地 generation。中心按鉴权 collector 绑定设备与账号，在同一只读快照核对已归属事实、摘要及当前发布贡献。证明先到、消费后到或只发布部分贡献时均保持未知，迟到事实发布后重新计算。完整范围声明不等于账号所有设备或云端消费均已采集；结果范围明确为本机/中心已观测范围。

Cursor/Grok 现有读取仍缺少可信原始账号身份；AGY 现有账号周期事实没有模型到实际池的明确成员映射。这些来源不发送虚构完整性证明，不将同一账号总量重复分给多个池。来源限制和测试见 [容量验证](../../test/quota-capacity.md)。

功能起源见 [TOO-529](https://linear.app/sisyphus-sq/issue/TOO-529)，断线与重启补传见 [TOO-705](https://linear.app/sisyphus-sq/issue/TOO-705)。

中心账号页的 Codex 7 天额度卡展示“本周期已记录 Token”，采用现有万/亿格式。数值是可确认的新消费记录，不等于官方额度使用量，也不能反推出使用百分比。当前自然周不是统计边界；使用可信周额度 reset 减去真实 10080 分钟确定起点。

## 归属与范围

Go Helper 复用已运行账号 owner 的 typed account/read 与额度读取所确认的原始 Account ID 和绑定 generation。不读取认证文件，不上传凭据，不让 Swift 复制解析或业务口径。Swift 和 Helper 仍随同一 App Bundle 发布，CoreService contract 无需改变。

启动后第一次确认、换 Home、账号 binding generation 变化时建立实时观察边界。重启后可通过已完成的可信周额度请求恢复同一绑定代次的首末观测区间，包括升级前已有的请求。观测区间以当前 Home 确认、上报历史起点与实际周窗口为限，代次之间的空档和彼此重叠的区间不参与归属。旧会话的增量前端点与终点须同属一个确认区间。新会话的首次增量使用会话创建时间作为前端点。缺少时间、计数、身份或有效当前窗口时跳过。A→B→A 的三个区间独立验证，已生成的不可变 outbox 照常续传。

候选会话按活动 Token 索引代中的实际消费时间筛选，不依赖 App Server 的会话 recency；长时间运行的旧会话即使 recency 停滞或缺失，也必须继续统计。筛选会话后仍完整导出事实，用边界前端点判定可归属增量，并保持重复 ordinal 和全局事实 ID 不变。未激活的扫描代不能用于近期筛选。

当前账号事实只覆盖可信当前周期。Codex 与 Antigravity（`agy`）均具备已确认的账号身份与窗口观测，支持按账号周期记录与按模型明细聚合；Cursor/Grok 现有读取缺少可靠原始账户身份，不伪造归属。上报事实携带 `provider`，协议与中心均按多 Provider 通用实现。

## 多 Provider 与 AGY 扩展（TOO-742）

- **能力协商**：`GET /api/v1/sync` 返回 `multi_provider_account_usage: true`；旧中心缺失或为 `false` 时，Helper 自动跳过非 Codex 的 `account_usage` 上报，保证向后兼容。
- **AGY 归属边界**：本地基于 `agy_quota_observations` 连续同 `account_scope` 观测构建不重叠确认区间；账号切换空档及同一时间戳出现多账号观测的歧义点均不归属。AGY 离散消费步按真实 `occurred_at_ms` 匹配确认区间与当前活跃窗口（支持 5h / 周窗口），复用会话快照的精确 `ContributionID`（允许 `reasoning_tokens` 为 `null`，且 `total_tokens = input_tokens + output_tokens`）。
- **中心隔离与展示**：复用既有 Schema v10 表结构（零 DDL 变更）。非 Codex 7 天窗口的 period 主键纳入 `window_start_at_ms`，查询侧按 `(provider, account_key, window_duration)` 隔离 5h 与周窗口能力标记；`/api/v1/quotas/model-usage` 按窗口实际 `provider` 关联已发布会话贡献并解析 AGY 规范模型展示名；Web 账号页在 AGY 配额池卡片展示已记录 Token，并在选中窗口下按需展开“本周期模型用量”。

## 上报与幂等

reporting v1 新增可选 account_usage：account_id、安装作用域 local_scope、真实周期起止、采集时间和最多 1000 条结构化 Token 事实。每条包含既有 Session ID、观测时间、原整数 input/cached/output/reasoning/total 和重复 ordinal；无会话标题、正文、文件路径、模型或价格。total 保持现有 input+output+reasoning，缓存包含在输入中，不再累加缓存。

事实 ID 复用既有 ContributionID，不包含账号、设备、Home 或本地索引 generation。同一事实多设备补传只计一次，不同事实求和；已存在事实试图换账号返回冲突，整个上报事务回滚。账号 binding 和事实同批携带，队列持久成功后才推进按中心与 Home 隔离的持久游标。扫到末页后按上报间隔再次从头扫描，捕获后来建立索引的旧消费。优先队列独立于全历史快照游标，失败重试保留原正文。

各账号周期导出和容量证明分别记录下次到期时间。未完成的分页可继续快速推进，已完成的导出等待自己的到期时间。手动同步与全量同步会一并重置这些到期记录。最新额度在历史导出之前入队并尝试发送。

Codex 账号周期从活动索引读取 Token 与归属所需的会话边界。历史窗口的额度观测与容量证明共用同一份消费投影，额度仲裁仍在当前只读事务中读取。活动索引代次、续读位点、覆盖区间或保留边界变化时重建投影，周期失效按本轮时间重新判断。事实 ID、重复 ordinal、完整性判断和中心摘要仍沿用既有契约。

## 中心与展示

schema v5 只追加账号事实、事实采集来源和账号周期能力标记三个表，v1–v4 SQL 字节不变。事实保留全局 ID 去重，来源关联用于原有设备筛选。只查询选中账号当前真实窗口范围的事实，整数累加使用任意精度十进制字符串；Web 不用浮点计算统计。

空事实能力标记表示该账号当前窗口已开始记录，显示 0。旧客户端尚未提供能力、无有效当前窗口或已经过期时 recorded_tokens 为 null，显示 —。延迟上传不会倒退采集时间，过去窗口的重试不会进入当前窗口结果；不提供旧窗口 Token 查询入口。已有本机 Home 统计和中心全局用量不改变。

升级先备份中心数据库，再更新中心并启动自动 v4→v5 迁移，随后更新 Mac。旧服务不认识新字段，因此先更新中心。降级旧服务需要对应旧数据库备份，不能只切回旧二进制；新结构升级本身不删除任何原表数据。

验证及交付状态见 [验证记录](../../test/account-cycle-tokens.md)。

## 当前周期按模型查看

[TOO-724](https://linear.app/sisyphus-sq/issue/TOO-724) 在 7 天额度卡下增加可展开的模型明细。中心筛出与账号总数同范围的事实，再按 ContributionID 关联会话当前发布的版本表，汇总模型、总 Token、输入、缓存输入、输出和推理。模型未知与明细未匹配的总量都参与对账，缺失分项显示 `—`。展开后按账号、设备和窗口请求及缓存，页面显示响应的实际周期。

此次扩展复用现有账号与会话上报及中心索引。v9 把现有用量迁入版本表，所有业务查询使用同一发布指针。详见 [模型用量 API](../../../server/api/quotas.md#当前周期模型用量) 与 [DEV 对账验收](../../../server/docs/test/too-724-account-model-usage.md)。
