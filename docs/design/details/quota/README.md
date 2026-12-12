# Quota Trust Model

## 中心额度容量预测（TOO-769、TOO-784）

容量预测仅在中心 Server 计算和展示。`server/internal/quotacapacity` 是中心纯 Go 算法包；Helper 只采集、保存和上报结构化事实，macOS、Windows 不再提供预测 UI 或 Core RPC。原有额度、节奏、历史和 Credits 展示继续沿用。

账号页 `/quota` 将“模型额度容量预估”放在选中账号详情的最后，位于模型用量、Reset Credits、节奏/历史、购买 Credits 之后，默认收起。展开后按模型显示各实际窗口的 **100% 整窗 API 等价值与 Token 容量**，当前剩余容量为次要信息。完整账号 Storybook 复用同一页面和折叠组件，不使用独立预测卡作为验收入口。

模型范围与历史计价目录分开：Codex 仅预测 GPT-6 Astra 起的 6 / 6.1 / 6.2 系列及 GPT-6.3 Astra（Astra、Sol、Luna、Terra 的已登记型号）；旧模型仅用于完整消费计价，不重新加入预测行。AGY 仅使用账号夹读确认后 `clientModelConfigs` 返回的当前模型目录；Cursor、Grok 保持空列表。

默认样本为最近 7 天与可信账号、池、实际周期的交集，半衰期 3 天；单模型历史最多回看 28 天、4 个实际周期。至少 3 个非重叠区间、累计 30 分钟、额度变化达到 `max(5pp, 5×来源精度)`。reset、回补、换号、规则变化及来源冲突切断配对。稳定事实 ID 去重；不完整消费不能删除后继续训练。

以百分点表示额度变化时，`k = Σ(w×消耗百分点) / Σ(w×API美元)`；整窗金额 `100/k`，当前剩余金额 `remaining_pp/k`。单模型实测直接使用该模型纯消费区间的 `Σ(w×Token)/Σ(w×额度比例)` 和费用比例，不再按混合模型结构二次折算。5h 与周窗独立校准。API 费用按同版本参考价格计算，缺价不隐藏已知 Token；整数使用十进制字符串，未知不等于零。耗尽时剩余为零，但已有整窗校准仍保留。

“实测”优先；新模型样本不足时，在 **同账号、同池、同规则、同窗口已有可信预算和近期使用结构** 的前提下按参考价格折算并标注“参考估算”，不据此声称账号模型权限。API 价格本身不能推导订阅预算。倍率只相对同池、同窗口首个实测目标模型；没有实测基准不显示 1×。模型行互斥，不能相加。

GPT-6.3 Astra 追加为第八个预测目标，保留原有基准顺序。该型号自身实测未达门槛时，禁止按 API 同价直接沿用其他型号的订阅容量。只有明确适用的套餐、同设备与账号、同规则、同池、同窗口长度的 GPT-6.2 Astra 纯消费区间达到实测门槛，才可使用 [OpenAI 公布的套餐内用量关系](https://openai.com/index/introducing-gpt-6-3-astra/)。中心仍只接纳已有的 Plus 和 Pro 系列可信订阅窗口，不根据 Team 名称推断 Business 资格。

`policy_reference` 假设两款模型都使用 Standard，且输入、缓存和输出占比不变。以 6.2 加权分量及约三分之一的消耗比例估算 6.3 容量，按 6.3 单价计算等价值，最后再取整。页面列出基准样本数、两款模型的速度假设、政策版本与来源。该情景不表示已观测到速度、账号权限或固定 Token 配额，不参与实测倍率及无条件跨窗约束。任一必要窗口确认耗尽时保留该窗口及零剩余。自身实测足够后直接替换参考值，不再乘三。

购买 Credits 采用独立 `codex-credits-standard-2026-12-11` 版本，6.3 每百万输入、缓存输入、输出 Token 分别为 200、10、1000 Credits，缓存写入不单独计费。不将套餐政策用于购买余额或 Reset Credits。字段与失效条件见 [容量 API](../../../../server/api/quotas.md)。

AGY 保存脱敏当前模型目录、自有 `quotaInfo`，以及来源明确声明的共享组和窗口。本机 schema v43 的 JSON 事实继续承载这些字段，不新增迁移。只有 `RetrieveUserQuotaSummary.groups[].description` 的明确成员声明，并结合 `GetUserStatus.groupedModels` 的 thinking 档位映射，才能归入共享池；相同百分比、reset 或名称家族不构成归池证据。5h/周窗取自明确的 bucket.window，未提供 reset 时保留0，不伪造活跃周期。旧元数据仍用模型自有额度。

AGY 的参考估算分三层，5h与周窗分别处理：

1. 满足完整样本门槛时，模型实测优先，其他当前型号使用同池已校准预算及参考价格；菜单中隐藏的 thinking 档位按既有完整价格目录精确计价。
2. 已有至少1个完整区间、5个非零用量点、额度变化达到 `max(3pp, 3×精度)`、费用至少$0.15时，可按同池完整区间费用比先给小样本参考估算，标明来源 `small_sample_ratio`。没有将它当作正式实测门槛达标。
3. 完全没有可用实测预算时，采用需求参考图的显式示例假设：5h $150、周 $600，不按套餐倍数放大。这些数不是官方配额、套餐保证或来自其他账号/额度池的预算。Token 按纯未缓存输入及当前型号参考输入价换算；剩余用本账号、本池、本窗口的最新比例。响应为 `reference_budget`，必须展示 `basis.source=example_budget`、预算、价格和情景。实测或小样本预算可用后自动替换。身份未确认、无明确池/窗口、来源冲突、陈旧剩余观测仍不伪造数值。

整窗与剩余计算全部在中心执行，前端只格式化。算法口径为 `quota-capacity-v4`；示例假设单独版本为 `agy-example-budget-v1`。设计参考 [antigravity-usage-monitor 的分层费率估算](https://github.com/yuhuan-dev/antigravity-usage-monitor/blob/fbb452e383250f6fb1a8b9c3ffcd45e743b94518/sidecars/panel/backend/quota/reservation-estimates.mjs)：借鉴小样本费用比、实测/初步状态与成本密度思路，独立实现；该项目本身不会以$150/$600作为固定额度。未引入其预占、外部消耗归因或凭据/登录逻辑。

Codex 独立缓存更新先在完整区间内按模型合并，合并后按四个互斥分量计价：未缓存输入、缓存读取、缓存写入、计费输出。Codex 推理计入输出，AGY 推理不重复增加。独立购买 Credits 在 `credits:<limit_id>` 结果中按适用官方 Standard 费率计算，属于当前余额容量，没有“100% 订阅整窗”；不与订阅预算混用，不生成实际扣费流水。

Reporting 经 `account_usage_windows_v2` / `capacity_evidence_v1` 协商上报实际窗口事实、完整范围证明，以及 AGY 当前模型目录和自有额度数字。中心同时核对账号事实集合、同设备/Home 的全部已发布消费、完整状态和 digest；未发布或晚到消费使旧证明失效。设备、Home、账号绑定和规则代次不可拼接；模型权限只能由截止时刻已知证据确认。网络契约见 [Reporting](../../../../api/codexpulse/reporting/v1/README.md)，验证及实际环境边界见 [容量验证](../../../test/quota-capacity.md)。

Codex每个窗口的训练证明和历史额度点均沿用当前额度所选设备；显式设备筛选优先，设备不同的副本不参与该窗口配对，缓存也按设备隔离。

长会话首次增量跨账号确认边界时，以该消费时刻切断完整范围，保留此前、此后分别已确认的区间；不能跨缺口配对，也不能因一笔无法归属的晚到首笔增量删除之前的可信历史。AGY 未初始化且无业务表的备用摘要库视为尚未配置，不阻断其他已配置来源；损坏库、未知结构及读取失败继续阻断完整性证明。完整来源不等于样本充足，缺少实际模型额度变化时按上述分层给出明确标注的参考情景，不能将假设记作实测证据。

Windows 复用下述账户、窗口、Reset Credits 和 LKG 合同，通过原生 App/CLI 的 stdio App Server 获取。Windows 的程序发现、confirmed Home 文件 ID 绑定、Job Object 与无 Shell npm 入口见 [Windows 原生客户端](../native-windows-client/README.md)，开发证据和真实验收区别见 [Windows 验收](../../../test/windows-client.md)。公开 RPC 语义以 [OpenAI App Server 文档](https://learn.chatgpt.com/docs/app-server) 为参照，实际安装仍须通过能力与身份检查；不因上游提供登录或 reset 消费接口而新增这些操作。

## 问题

Codex Runway 实际运行中观察到：网络不佳时，5 小时和周窗口可能显示成剩余 100%，容易把未知状态误认为额度已经重置。Codex Pulse 不允许失败响应、默认值或可疑降级覆盖最后可信配额。

数据库统一保存来源原始语义 `used_percent`；UI 的 `remaining_percent = 100 - used_percent` 只在展示层计算。每条 observation 必须携带来源、观测时间、窗口长度、reset 时间、有效性和 request。

## 当前 Codex 在线额度入口（TOO-442）

Codex 在线额度和 Reset Credits 只能通过 Codex App Server 公开接口 `account/rateLimits/read` 获取。产品实现不得直连私有 WHAM endpoint，也不得自己读取 Codex access token、JWT、`auth.json` 内容或 Keychain credential。

最低能力基线是实际 App Server 会话可完成 `initialize` 和 `account/rateLimits/read`，且返回可验证的 `accountId` 与额度结构；CLI 版本、稳定版或预发布版标签只作诊断信息，不设版本号门槛。GUI resolver 优先尝试 Codex App 内置 CLI，方法或额度结构不兼容时在同一个 confirmed Home 下尝试独立 CLI；`accountId` 缺失时不跨候选寻找其他登录态。npm 包装脚本的 `node` 可从 GUI `PATH`、常见 Node 安装位置或显式绝对路径覆盖中发现。若全部候选不可用，保持账号和在线额度 unknown，不 fallback 到旧 WHAM 实现。运行时缺失进入可恢复的 unavailable/backoff；真实方法或响应不兼容仍 fail closed，并在下次启动或手动刷新时重新探测。

App Server 返回的原始 `accountId` 只短暂存在于内存。SQLite 只保存：

```text
HMAC-SHA256(安装级随机密钥, domain-separated accountId) → 64 位 lowercase hex account_scope
```

原始 `accountId`、token、JWT、Reset Credit 原始 ID 和真实邮箱不得进入数据库、日志、错误、Proto 或测试产物。所有在线 schedule、claim、attempt、writer、query、Proto 和 Swift 组合都必须携带并校验 `(account_scope, binding_generation)`。进入 `pending` / `signed_out` / `identity_unavailable` 时先递增 generation，使旧请求永久失效。writer fence 在最终 SQLite 写事务内部执行。

[多机中心服务最终方案](../multi-machine-reporting/README.md) 已记录用户允许上报原始账号 ID、邮箱及配额/reset 的数据边界；当前账号 scope 仍用于本机隔离。已实现的受保护同步队列、上报 DTO 与中心存储采用独立边界，不默认扩大本机 Proto 或日志白名单；账号 fence、last-known-good 与 Home 级用量口径继续保留。中心使用 confirmed 原始账号身份，不能把当前 HMAC scope 当作跨机器账号键。

本地 Session、Token、项目、趋势和成本继续按当前 Codex Home 聚合，不增加账号级归因或筛选。这是两条不同口径：

| 对象 | 口径 |
| --- | --- |
| 在线 Quota、Pace、Reset Credits、账号邮箱/套餐 | 当前 confirmed `(account_scope, binding_generation)` |
| 本地 Session、Token、项目、趋势、成本 | 当前 confirmed Codex Home |
| 本地 JSONL quota 与 legacy `account_scope=default` 在线历史 | unassigned，不回填给第一个发现的账号 |

TOO-463 为这段 unassigned history 提供显式、可撤销的曲线关联。Settings 先显示 accepted 且未退役的 observation/cycle 覆盖量；只有用户对当前 confirmed account 确认后，Pace 才在同一 SQLite read snapshot 中合并当前 scope 与关联的 `default` 历史。关联不改写原始 observation，同时只能属于一个账号，撤销后观测仍保留并可重新关联。

关联历史只用于 Pace 的历史曲线、上一周期与历史基线；不得作为当前额度、freshness、耗尽预测、reset 计划或 Reset Credits 的证据。同一时间点重叠时当前 account scope 胜出；不兼容的 source/window/limit 不进入同一曲线。Proto 为观测保留 `linked_history` 来源标记；Swift 不额外叠加恢复历史散点或图例，避免重复绘制同一批周期数据，用户在账号设置中查看“已恢复”关联状态。

`account/read` 的邮箱和套餐只能通过同一 App Server 会话夹读：`account/rateLimits/read → account/read → account/rateLimits/read`。前后账号 scope 一致且匹配当前 binding generation 时才允许发布。Swift 首次组装 Overview 也要校验同一 context key，禁止先发布“B 额度 + previousAccount A”。quota、pace、account 的 server context 不一致时，账号和不匹配的在线部分降为 unknown，并安排一致性刷新。

账号展示夹读按当前 Codex 在线 quota 来源的最后成功时间去重：第一次需要展示、binding 失效或额度成功刷新后才重新确认；本地 index、页面切换、其他 Provider 的额度刷新和同一成功周期内的多次查询复用已确认 display。quota 请求本身仍用前后账号 ID 与 binding generation fence 验证；账号夹读失败不得回退为旧账号。`quota_codex`、`quota_cursor`、`quota_grok` 只失效对应 Provider 的可见额度，通用 `quota` 用于跨 Provider 状态变更。主概览的后台发布不触发当前功能页整体重载；额度页已显示数据时，后台查询保持旧值可见，只有首载或明确手动刷新显示加载反馈。

套餐档位与额度窗口是不同概念。5×/20× 只来自夹读一致的明确 `planType`，不得用 remaining percent、Token、window_minutes、resets_at_ms 或 Reset Credits 推断。配额页继续只解释额度窗口。

已下线的 GPT-5.3-Codex-Spark 专属限额 `codex_spark` / `codex_bengalfox` 不再进入当前 Codex Quota、Pace 或下一次 reset 调度。过滤仅按 `limit_id`，不按 `limit_name`，因为通用 `codex` 桶也可能带同名展示字段。原始 observation、可重建投影和历史 Session/Token 用量继续保留；读取当前窗口时仍校验这些投影的完整性，不把下线误当成数据库事实删除。Cursor / Grok 的独立额度不受影响。

账号切换保留现有 Home generation fence。锁顺序是：Home generation drain → account transition → quota admission → repository 写事务。A→B→A 恢复 A 的历史观察时间戳，但使用新的 binding generation。Cursor、Grok、API Subscription 的现有逻辑不得被 Codex binding 改动影响。

### 账号切换与手动刷新等待（TOO-633）

确认新 binding generation 后，quota 与 Reset Credits 立即安排一次 claimed refresh；即使切回已有历史的账号，也不沿用它的普通刷新周期或因历史 `server_error` 从当前时间重新计算完整退避。该次刷新仍校验账号、Home、claim 和存储状态，成功前只显示该账号自己的最后可信值及原采集时间。

普通网络、超时、认证和服务错误的自动退避留在各来源 schedule 内，手动刷新可以越过；60 秒手动最小间隔及同账号 quota/reset companion 规则保留。明确的 `http_429` 则在 claim 完成的同一写事务中持久化全局 `retry_after` fence，期限仍取本地退避与可信 Retry-After 中较晚者；即使没有 Retry-After，也保留已有的 429 退避。该 fence 对手动、自动、另一个来源及后续账号切换生效，重启不清除，到期自动放行。未知 RPC 错误不推断为 HTTP 429。

application schema v38 扩大全局 fence 的 reason 白名单并保留旧 migration checksum：普通 `network_backoff` 全局行不再拦截，旧人工间隔保留；从明确 429 的来源状态、schedule 与旧 fence 重建服务端等待。旧版本混合记录无法精确拆分时，明确 429 的已有等待上界保守保留。实际领取被全局 fence 拦截时，回执返回真实的等待 reason 和期限，`fetched=false`；不能把仅改为 manual 的计划或重读缓存表示为已更新。验收见 [刷新可靠性](../../../test/quota-refresh-reliability.md)。

### 多账号最后额度快照（TOO-465）

Codex 主窗口新增独立「账号额度」页，不把额度历史塞进 Settings。Helper 在一个 SQLite read snapshot 中组合 detected 账号元数据与各账号已经通过 projection/evidence 校验的 `quota_current`；当前账号排在最前，非当前账号只有存在保留额度事实时才展示。当前与历史账号使用同一个紧凑账号组，并在左对齐的自适应网格中以约 300–340pt 宽度展示；账号摘要沿用中性账号卡视觉，每个额度窗口直接使用现有 `SectionCard` 视觉。窗口标题由 `limit_id + window_minutes` 派生，按实际时长排序，不得把 `primary / secondary` 固定解释成短周期或周周期，也不得为缺失周期补 `--` 占位卡。同一 `limit_id + window_minutes` 的重复候选按可信度合并。每个窗口展示最后验证的剩余百分比、reset、数据状态与采集时间；百分比未知时不绘制 0% 进度条。reset 已经过期时显示“已结束”，历史卡只显示绝对 reset 时间、不显示倒计时，也不发起任何旧账号请求；当前账号区的刷新入口只刷新当前账号。

Preferences v4 增加 `codex_accounts.retain_quota_history`，默认开启；现行 Preferences 为 v5，该字段仍默认开启。它只影响以后完成确认的 A→B 切换：开启时保留 A 的非敏感额度事实，关闭时在确认 B 的同一 SQLite 写事务内清除 A 的 quota observation/current/evidence 与 Reset Credits snapshot。`pending`、`signed_out`、`identity_unavailable`、探测失败、同账号确认和启动恢复均不得触发清除。已经保留的更早历史不会因切换开关立即删除；Settings 提供单独确认的“清除已有历史账号额度记录”，且始终保留当前账号事实。

该能力不建立账号级 Session、Token、项目、趋势或费用归因；这些指标继续按 Codex Home 聚合。清除额度历史也不得删除订阅账号记录、source schedule/attempt 的运行证据、legacy `account_scope=default` 或任何 Home 级数据。Proto 只返回公开账号 UUID 与允许展示的账号资料，绝不返回 HMAC `account_scope`、raw ChatGPT account ID 或凭据。

账号切换隔离的 live runbook 见 [`docs/test/codex-account-switching.md`](../../../test/codex-account-switching.md)。
CLI 与 Node 路径、版本无关能力验证见 [`docs/test/codex-cli-compatibility.md`](../../../test/codex-cli-compatibility.md)。

## v0.1 来源（历史）

- `local_jsonl`：始终启用，只读 `event_msg.token_count.rate_limits`。无额外网络行为，但只在 Codex 产生新活动时更新。该口径今天仍然有效，并继续写入 `account_scope=default` 的未归属本地观察。
- `wham`：v0.1 默认开启，请求 `https://chatgpt.com/backend-api/wham/usage`。这是 **legacy** 入口；TOO-442 之后不再作为 Codex 在线额度或 Reset Credits 的产品路径，也不得作为 capability 失败时的 fallback。

v0.1 曾写明“不启动或复用 `codex app-server`”“固定 `account_scope = default`”“运行期间切换 Codex 账号不属于支持场景”。这些句子只描述当时交付边界，不是当前产品真相。当前在线入口是 App Server；`account_scope=default` 只保留为 legacy/unassigned。

Grok 客户端的额度是独立来源，不写入 Codex `quota_observations` / `quota_current`，也不复用 Cursor Dashboard 表。Helper 在用户开启 `online.grok_quota_enabled` 时，用调用期内存中的 `~/.grok/auth.json` Bearer 请求 CLI proxy `GET /billing?format=credits`，把 `creditUsagePercent` 与 `currentPeriod` 映射为 Grok 自己的 window snapshot。该接口与 `wham` 同类：默认开启、可关、last-known-good、协议漂移 fail closed。独立的 `online.grok_auto_refresh_enabled` 也默认开启：OIDC token 临近到期或 billing 返回 401/403 时，Helper 通过共用锁与 mode `0600` 原子替换安全续期；关闭后完全不改写 Grok 凭据。Grok 没有 Reset Credits；prepaid 余额只作摘要。字段、周期和失败语义见 [Agent Provider、Cursor 与 Grok](../providers/README.md)。

Cursor Provider 在 TOO-349 起同时持有两类 Dashboard 额度，且不得共用 freshness 或账期：

- Cursor Models / Other Models：`GetCurrentPeriodUsage` 的月账期，source `cursor.dashboard`。
- Grok Bot：`GetSandUsageStatus` 的官方周账期，`limit_id=cursor.grok_bot`，source `cursor.dashboard.grok_bot`。
- QuotaCurrent 稳定返回三个窗口；`nextReset` 取全部 `fresh/stale` 且仍在未来的窗口中最早的 reset，因此周 reset 可以早于月 reset。
- 周 `window_minutes` 来自已观测到的官方周期边界，禁止硬编码 10080。Grok Bot 在周内重置额度时可能推进 `current_period_start` 但保持 `next_reset_timestamp_utc` 不变；相同 reset 边界必须复用已观测到的最早起点，后续起点只表示用量基线重置，并在同一节奏周期内保留剩余额度上跳。
- 套餐不含 included Grok Bot 时第三窗 `unknown_reason=not_applicable`，无百分比；从未成功观测为 `never_loaded`。缺 percent 不得写成真实 `0%`。
- 越过官方周 reset 且尚无新周期 observation 时，该周窗不回显旧百分比，客户端显示 `--`，freshness 为 `expired_unknown`。这与下方 Codex last-known-good 过期仍显示百分比的语义不同。
- Cursor Overview / Session / Project 分析范围只使用 `cursor.models` / `cursor.other_models` 的月边界；Grok Bot 周窗不得带偏 `quotaMonth`。

Cursor/Grok 的用户手动额度刷新不进入 Codex `QuotaRefreshCoordinator`。Helper 根据请求中的 Provider scope 路由到 Cursor Dashboard 或 Grok billing collector；后台入口保持各 collector 的 5 分钟最小间隔，手动入口在距同一 collector 上次尝试已满 60 秒时同步请求。collector 自身互斥提供 single-flight；成功后先提交 provider 独立表，再失效内存 snapshot 并发送 invalidation。网络、认证或协议失败保留 last-known-good；手动调用把失败返回给 Swift，后台调用只提交有限 failure code 并通知查询重读来源状态。回执中的 effective provider 不匹配时 Swift 不得发布成功状态。

Codex 在线 quota 或 reset credits 启用时，由当前 confirmed Codex Home 下的受控 App Server 会话读取公开额度接口；Codex Pulse 不再把 Codex `auth.json` access token 读入调用期内存，也不再直连 WHAM。旧 TOO-306 Wham credential lease 是 **legacy**。Grok 的 OIDC 主动续期仍是单独、可关闭的能力，严格限定在 Grok `auth.json`，不得复用到 Codex Home。只有用户关闭对应能力时才停止该能力的在线调度，已有非敏感 observation history 保留。未确认账号或 capability unavailable 时显示 unknown，不得复用上一账号 last-known-good。

## Observation

两个来源先归一化为：

```text
account_scope
source                  local_jsonl / app_server / legacy wham
limit_id
limit_name             optional display name
window_kind             primary / secondary
used_percent
window_minutes
resets_at_ms
plan_type
observed_at_ms
validity                accepted / suspicious / rejected
rejection_reason
```

### 本地 JSONL 观测边界（TOO-262）

TOO-262 只交付 `local_jsonl` 的结构化观测与持久化，不提前实现 `wham` 请求、跨来源仲裁、`quota_current`、刷新调度或 UI。`event_msg.token_count.info` 与 `rate_limits` 是两个彼此独立的输入：`info=null` 仍可生成配额 observation，`rate_limits` 缺失也不影响既有 token usage。解析器只消费：

- snapshot：`limit_id`、`limit_name`、`primary`、`secondary`、`plan_type`；
- window：`used_percent`、`window_minutes`、`resets_at`；
- envelope：记录时间与 JSONL 行的 source offset。

`limit_name` 作为可选展示名进入 observation；缺失时保留 `NULL`，不得从窗口位置猜模型。credits、future fields 和其它未知字段继续忽略，不进入 parser event、diagnostic、checkpoint 或数据库。`remaining_percent` 不持久化，也不从 token 用量猜测；它只能由后续展示层从 `100 - used_percent` 派生。

本地窗口逐项处理：

- `used_percent` 必须在 `0..100`，`window_minutes` 必须在 `1..525600`，`resets_at` 必须是可安全转换为 epoch milliseconds 的非负 Unix seconds；`0` 表示 Unix epoch，可保留为 `suspicious/reset_not_future`，负数或溢出才是非法 window；
- primary / secondary 独立解析。一个 window 非法时只产生 content-free `invalid_quota_window` diagnostic，另一个合法 window 仍可落 observation；两个 window 均缺失或不可用时产生 `invalid_quota_snapshot`，不写伪造 observation；
- 缺失 `limit_id`、secondary 缺失合法 primary、未知字符串枚举 `plan_type`、或 reset 不晚于观测时间时保留结构化值，但标为 `suspicious`，reason 分别固定为 `missing_limit_id`、`missing_primary_window`、`unknown_plan_type`、`reset_not_future`；未知 plan 字符串只归一为 `unknown`，不保留原字符串；对象、数组、数字、布尔值或超长字符串 plan 属于结构漂移，只产生 `invalid_quota_snapshot`；
- schema/type/range 不合法时 fail closed：只记录固定 diagnostic，不写 `used_percent=0`，也不沿用默认值冒充新观测。

Indexer 使用 `(source_file_id, session_id, source_generation, line_start_offset, window_kind)` 生成稳定、不含路径或内容的 SHA-256 observation ID；物理文件替换即使从 generation 0 和相同行位置重新开始，也不会复用旧 ID。parser events、diagnostics、完整 checkpoint、quota facts 与 committed offset 进入现有同一个 `CommitIngestBatch` writer transaction；ingest 还会校验 observation 的 `source_file_id` 与 batch source 一致，事务失败不得推进 offset。application schema v9 以 `STRICT` `quota_observations` 表保存 physical source、first/last observed time、sample count、first/current generation 与 offset，并以 `quota_observation_receipts` 保存每个原始 sample ID、所属 segment 和 content-free SHA-256；普通访问均使用 GORM typed CRUD/query，raw SQL 只用于 `STRICT/CHECK/index` migration 与 schema 验证。`limit_name` 进入 parser fact 后将 ParserVersion 升到 `codex-rollout-v3`，保证未变化的既有 rollout 也会从 offset 0 重建并补齐名称。

同一 physical source、Session、generation、limit ID/name、window、值、reset、plan、validity/reason 的后续连续 sample 只推进末次时间/offset 与 `sample_count`；语义变化、新 generation 或新 physical source 创建新 segment。每个被折叠 sample 仍写入 replay receipt，因此经过 `A→B→A` 分段后重放旧 A sample 也是可验证的 no-op；同 ID 不同 digest、位置倒退、同位置冲突、时间倒退或跨 source/generation/checkpoint 的 ingest fact 整批失败。Session aggregate 因 rebuild 删除时，历史 observation 的 `session_id` 通过 `ON DELETE SET NULL` 保留，durable `source_file_id` 与 receipt 继续提供审计 lineage；不删除 observation history。

可复用的 synthetic-only 验证入口见 [`docs/test/local-jsonl-quota.md`](../../../test/local-jsonl-quota.md)。

### 在线 Wham 观测边界（TOO-263，legacy）

TOO-263 的 WHAM HTTPS 客户端是 **legacy**。当前 Codex 在线观测走 App Server `account/rateLimits/read`，不得再调用该私有 endpoint，也不得在 capability 失败时回退到本节实现。

TOO-263 当时交付 `CredentialProvider -> Wham client -> validated observation / typed failure -> atomic recorder`，但不读取真实 `auth.json`，不实现 refresh token、app-server、周期调度、窗口仲裁、`quota_current`、Reset Credits 或 UI。调用方只能把当前 access token 注入 `MemoryCredentialProvider`；provider 在 callback 期间提供独立副本，并在 callback、Replace 或 Close 后清零可写 buffer。客户端只向固定 Wham HTTPS endpoint 发 GET，请求完成后删除临时 Authorization header；token、header、response body 和底层 error text 都不得进入 Result、SQLite、日志或文档。

每次 HTTP attempt 使用独立 timeout context，response body 有硬上限并始终关闭。401/403、429 和 schema failure 不做请求内重试；网络、timeout 与 5xx 使用 `internal/retry.Policy` 做最多三次短退避。429 不占用调用 goroutine 等待服务端窗口，只把合法 `Retry-After` 秒值、HTTP-date 或 `X-RateLimit-Reset` 安全转换为 `retry_at_ms`，供后续 durable scheduler 使用。取消优先于网络错误；在请求前已经取消或缺少凭证时 `attempt_count = 0`，仍记录一条无内容的 typed attempt。

Wham decoder 先在有界内存中递归拒绝任意层级 duplicate JSON key，再读取 `plan_type`、默认 `rate_limit.primary_window/secondary_window` 和有界的 `additional_rate_limits[]`。默认桶固定使用 `limit_id=codex` 且名称为空；每个附加桶必须同时提供唯一 `metered_feature` 作为稳定 `limit_id`、`limit_name` 作为展示名，以及可选的 `rate_limit`。附加桶的 `rate_limit` 缺失或为 `null` 表示当前没有窗口，可安全忽略；缺失/超长身份、重复 `metered_feature` 或已出现但损坏的 `rate_limit` 只隔离该桶，并让本次请求返回 `schema_incompatible`，不会覆盖已解析的默认桶。未知附加字段忽略；未知但类型正确的未来 plan 归一为 `unknown + suspicious/unknown_plan_type`，不会生成零值。每个有窗口的桶内 primary 必须合法，secondary 可以缺失；secondary 损坏时保留合法 primary 并同时返回 `schema_incompatible`，primary 缺失但 secondary 合法时保留 secondary 为 `suspicious/missing_primary_window`。window 字段继续遵守 `used_percent=0..100`、最大 525600 分钟、epoch overflow 和 reset 可信度规则；Wham observation ID 同时绑定 request、limit ID、window kind 与观测时间，多个同周期额度不会冲突。

application schema v10 通过 GORM Migrator 为 `source_state` 和 `source_attempts` 追加 exact failure code、attempt count、response byte count 与 retry time；schema v19 为 `quota_observations` 追加 nullable `limit_name`，既有 observation 保持 `NULL`，v1～v18 的 schema/checksum 保持冻结。`RecordQuotaFetch` 在现有单 writer transaction 中同时写 observation、append-only attempt 和 source freshness：成功清空失败状态；partial/failure 保留 last-known-good 并进入 stale/unavailable；cancelled 不累计连续失败；较旧请求晚到只补历史，不回退较新的 source state。exact request replay 是 no-op，同 request 不同结构整笔 fail closed。

可复用的 synthetic-only 验证入口见 [`docs/test/wham.md`](../../../test/wham.md)。

### 窗口代际、校验与可信仲裁（TOO-264）

窗口 identity 使用 `(window_kind, limit_id, window_minutes, resets_at_ms)`；逻辑 current key 使用 `(account_scope, window_kind, limit_id)`。通过校验的 `resets_at_ms` 同时作为确定性的 `window_generation` key：projection 从完整 observation history 重算时不会因输入顺序或补入旧历史而重编号，但不假定滑动窗口必须等旧 reset 到期后才能给出更晚的新 reset。同一代际内同一来源的 used 只能保持或上升；较新 observation 给出结构合法、位于自身窗口时长内的更晚 reset 时进入新代际，允许 used 从低值重新开始。

application schema v11 新增 `quota_current` 与 `quota_arbitration_evidence`。`quota_observations` 继续是不可变来源事实，parser 的 `validity/rejection_reason` 不会被 arbiter 改写；连续性、时钟、旧代际、来源冲突等派生判断写入 evidence。Local ingest、Wham fetch，以及对 exact quota Wham state 的通用 `UpsertSourceState`，都会在同一个 GORM writer transaction 内重算受影响窗口，写后完整读回 current/evidence；任一步失败连同 observation/attempt/source state 一起 rollback。Local ingest、`RecordQuotaFetch`、exact quota Wham state 更新和 maintenance rebuild 都使用 repository 单次注入的可信 wall clock，v10→v11 migration 使用 migration runner 同一次注入的应用时钟；observation/attempt 时间只作为待校验事实，不能自行抬高或降低 `evaluated_at_ms`，也不能绕过 future-clock 校验。migration backfill 与 evidence 写入按固定安全批次执行，4096 条以上 history 不会越过 SQLite bind-variable 上限；无 observation 时保持空表，原 observation 与 receipt 不删。

逐 window 校验：

- `used_percent` 必须在 `0..100`；
- window duration 和 reset 时间必须合理；
- primary 必须存在，字段类型和 observation 时间不能明显倒退；默认允许的系统时钟偏差为 2 分钟，规则版本为 `quota-arbiter-v8`；
- secondary 暂时缺失不能删除上一条 weekly；
- partial response 只更新通过校验的 window。

校验结果：

- `accepted`：允许参与 current 选择；
- `suspicious`：结构可解析，但违反窗口连续性或与可信历史冲突；
- `rejected`：字段缺失、类型错误或范围非法。

## Current 状态

每个窗口独立维护：

```text
never_loaded
    -> fresh                 成功取得并通过校验
    -> stale                 刷新失败，但最后可信窗口尚未 reset
    -> expired_unknown       已越过 reset，仍未确认新窗口
    -> suspicious            新响应违反连续性，隔离新值
    -> fresh                 确认新窗口或取得可信观测
```

刷新失败只写 `source_attempts`，不新增伪造 observation；随后从原 observation 和 source state 重算 current。选中 Wham 的窗口在较新请求失败后进入 stale 并保留 last-known-good；Local 仍提供更新可信值时不被 Wham 故障连带降级。一个窗口未知或 partial 缺失不能把其他窗口一起清空。

额度数值与展示名称使用独立选择语义：数值、reset、freshness 继续严格来自 arbiter 选中的 observation；`limit_name` 优先读取该 observation，缺失时可从同一逻辑额度最新的 accepted observation 补全。最新同时间点存在冲突名称时保持名称为空，不任取一个来源；客户端对默认 `limit_id=codex` 回退“通用额度”，对其它无名称额度回退“模型专属额度”，不得把内部 `limit_id` 直接展示给用户。

freshness 与 conflict 分开：current 可以同时是 `fresh + conflict` 或 `stale + conflict`。accepted observation 在 10 分钟内且 reset 未到是 fresh；超过 10 分钟但仍在同一窗口是 stale；reset 已过且没有可信新代际是 expired_unknown；较新异常 observation 被隔离时保留 last-known-good 并标记 suspicious；从未取得 accepted observation 是 never_loaded。typed reader 每次按调用方提供的 evaluation time、`fresh_until_ms` 与 `resets_at_ms` 只做单向降级，因此即使没有周期写入也不会让落盘的 fresh 永久有效。读回会在显式 GORM read transaction 的同一 SQLite snapshot 中加载该逻辑窗口的完整 raw candidates 与 Wham source state，按 stored rule/evaluation 重新仲裁，再逐字段对账 current 与完整 evidence 集合；并发 writer commit 只能让 reader 看到完整旧版或新版。组合自洽的 freshness/explanation 或 disposition/reason/explanation 篡改、evidence 缺行/多行、逻辑键、来源、used、duration、reset、generation、validity 任一漂移都 fail closed，不能作为官方 current/evidence 返回。

## 仲裁规则

不采用“wham 永远覆盖本地”的固定优先级：

1. 同一代际内，同一来源的合法 used 观测按时间原样参与 current 与节奏曲线；服务端用量下降同样是可展示事实，不按历史峰值压平，也不写 `suspicious/used_regression` evidence。跨来源仍比较各来源最新观测并取最大的 `used_percent`，避免把来源差异误当成单条时间线。
2. 同代际有多个 accepted 来源时，取最大的 `used_percent`，即采用最保守的 remaining。
3. 较新 observation 的 reset 向未来前移，且新 reset 晚于 observation、不超过 `window_minutes + skew` 时，接受为新 generation，允许 used 重新从低值开始；滑动窗口无需等待上一 reset 到期，中间未观测到的窗口也可以跳过。generation 先做基础有效性分类，再做代际排序；若新代际零值被更晚 Local 旧窗口否定，会隔离该零值并重新分类旧窗口候选，确保首次观测也不会暴露 false-zero，已有历史时选更新的 Local last-known-good 而不是更旧值。
4. 同一 `window_minutes` 的逻辑窗口出现有界 reset 抖动时，将其归一到该代际已见的最大 reset；默认容差为 5 秒，Wham 7 天窗口容差为 120 秒，Local 7 天窗口仍保持 5 秒。每个稳定 generation 使用首个 reset 作为固定锚点，不允许通过相邻 observation 链式放大容差。Wham 重置卡触发的首个零用量周窗口若精确近似“观测时刻 + 7 天”，只作为临时锚点；同来源后续仍满足该形态的前移 reset 归并到同一个 provisional generation，current 跟随最新服务端事实。无论首个非零用量继续沿用相同 reset，还是随观测时刻给出更晚 reset，它都会锚定并结束 provisional 阶段；后续更晚 reset 才能建立新 generation，不得把已有用量周期改写进当前代际。同来源后续回拨必须连续两次稳定一致、仍严格晚于上一代 reset，才允许重新锚定当前 generation。单次异常、跨来源值和上一代迟到继续保留 last-known-good，并写入 `reset_regression` evidence；稳定 generation 超过边界地向未来推进才进入新 generation，旧 reset 到期后进入 expired_unknown。
5. 本地 JSONL 到来只重新仲裁，不触发在线请求；较新的本地高值可以更新旧 wham，较新的 wham 低值不能覆盖同代际本地高值。旧 generation 晚到只保留 `reset_regression` evidence，不能回退 current。

例：同一 reset 下本地已用 45%、在线已用 41%，current 采用 45%，UI 显示“剩余最多 55%”；41% 保留为 conflict evidence。之后在线返回 47% 时，47% 成为 current。

节奏曲线使用 arbitration evidence 中的 `window_generation` 聚合 observation，而不是重新采用原始 `resets_at_ms` 划分周期；因此 provisional reset 的多个原始别名不会挤掉真实的上一周期，也不会进入完整历史基线。曲线按时间保留同一来源的每次用量变化，包括 used 下降所形成的剩余额度上跳。连续相同 used 的平台区间只保留首尾两个形状点，不再把整个周期均匀抽成固定 96 点，因此平台时长、变化发生位置和双向跳变都不会因抽样被删除。Swift 只在本周期与上一周期各自的最后一个点绘制着色端点；`(0%, 100%)` 仅作为连线起点，不伪装成真实采样点。首个 observation 已有用量时，下降应在该 observation 的真实周期进度结束，再由后续 observation 还原平台，不能把周期起点直接连到当前采样。

## 100% 防误判

同一来源、同一逻辑 generation 内合法的 `used_percent = 0` 与其他用量变化一样按原值接受，不因相对历史值下降而单独隔离。新 generation 首次出现 remaining 100% 时仍要求：

- `resets_at` 已推进到可解释的新窗口；
- 新 observation 晚于旧事实，且新 reset 位于自身窗口时长与 clock skew 边界内；
- 没有更晚的本地 rate-limit 快照与其冲突。

若新零值 generation 已通过基本时间校验，但随后出现仍指向上一 reset 的更新 Local snapshot，零值以 `default_fallback` evidence 隔离并回退上一代 last-known-good；不会用到达顺序把 100% 强行设为 current。

以下结构或代际异常标为 suspicious，保留上一条 accepted observation：

- reset 为 0、window duration 缺失或异常；
- HTTP 成功但关键字段像默认 fallback；
- reset 向过去越过来源与窗口对应的容差，或 observation 时间明显倒退。

不同来源在同一窗口出现不同 used 时保留两边 evidence，current 取各来源最新值中的较大者并标记 conflict；它不是删除任一来源的理由。

离线且仍在同一窗口时，旧值只能作为边界，例如“5h 剩余最多 62% · 15 分钟前 · 离线”；越过 reset 后显示“当前未知”，附上上次可信值和原 reset 时间，不能自动显示 100%。

## 调度和失败

- 在线 quota 与 reset credits 的新安装默认值均为开启；升级时尊重已有用户偏好，不反向覆盖已关闭状态。
- 正常在线刷新：5 分钟。
- remaining 不高于 20%，或距离 reset 不超过 10 分钟：2 分钟。
- 到达 reset：`reset + 3 秒`尝试一次。
- 手动刷新：立即请求，绕过退避但不绕过校验。
- 系统唤醒：只刷新 stale 来源。
- 网络、timeout、auth、5xx 与 schema 失败：5、10、20、30 分钟带 jitter 退避，达到 30 分钟后持续重试，不按连续失败次数停更。

失败分类：`network_unavailable`、`timeout`、`auth_required`、`http_429`、`server_error`、`schema_incompatible`、`cancelled`。

网络、timeout、5xx、401/403 和 schema 不兼容都保留 last-known-good 并持续退避；429 使用 `Retry-After` 与本地退避中更晚者。schema 不兼容的响应继续 fail closed，不会因重试而接受异常事实。本地来源继续可用，任何失败都不能生成 `used_percent = 0`。

### Reset Credits 与持久刷新计划（TOO-265）

Reset Credits inventory 当前与在线额度共用 App Server `account/rateLimits/read` 的 `rateLimitResetCredits`，不能从 quota 百分比或 reset 时间猜测。历史 TOO-265 路径 `GET /backend-api/wham/rate-limit-reset-credits` 是 **legacy**，不得作为当前产品入口或 capability 失败 fallback。不调用 consume endpoint。响应只接受有界 `available_count + credits[]`，credit 的 `id` 进入 Store 前转成 SHA-256，`title`、`description`、`profile_user_id`、未知字段、token、header、body 和 raw error 全部丢弃。status 只接受 `available/redeemed/expired/used`，reset type 归一为 `codex_rate_limits/unknown`，时间必须是合法且自洽的 RFC3339；available count 与 items 不一致时整次响应按 `schema_incompatible` fail closed。

application schema v12 新增 `reset_credit_snapshots`、`reset_credits`、`source_refresh_schedules` 和 append-only `source_refresh_claims`。一次成功 Reset Credits 请求把 append-only source attempt、snapshot 与 hashed items 放在同一个 GORM writer transaction；失败/取消只写 attempt/source state，不生成 snapshot。exact request replay 是 no-op，同 request 不同事实拒绝；summary 在调用方 evaluation time 重新计算实际可用数、所有未过期 available credit 的累计剩余毫秒和最近到期时间，因此未加载、真实 0 与已自然过期不会混淆。Wham 响应是当前库存，已使用条目可能从后续 `credits[]` 消失，所以 `len(credits)` 不能解释为分配总量，也不能据此反推已使用数量；`total_count` 与 `redeemed_count` 保持 unknown，客户端只展示权威的当前可用数。reader 在同一 SQLite read snapshot 内对账 item、server count 与 source attempt provenance，篡改或跨来源 request 引用 fail closed。已有 last-known-good 在网络失败后保留。

`CalculateQuotaResetSummary` 从所有 `quota_current` 窗口计算最近可信 reset、剩余毫秒和可信窗口数；只有带 selected observation 且 freshness 为 `fresh/stale`、reset 仍在未来的窗口参与。Reset Credits inventory 与 quota reset summary 是两个独立事实，后续 query/UI 只组合，不互相推导。

quota 与 reset credits 各有一行 durable refresh schedule，保存 `next_due_at_ms`、固定 reason、last manual time、claim lease、revision 和更新时间；每次领取同时追加一行 claim fence，完成标记 `completed`，确认没有 durable attempt 的过期 claim 标记 `abandoned`。cron 只扫描 due row；领取、完成和过期恢复都使用 Store CAS，陈旧 completion 不能覆盖新 revision。attempt 写入与 claim finalize 共用串行 writer：attempt 先提交时恢复按成功/失败事实计算正常周期或 Retry-After；release 先提交时，迟到 attempt 被 fence 拒绝，不能更新 source state 或越过服务端限流。正常 quota 使用 preference 周期；remaining 不高于 20% 或 reset 不超过 10 分钟时使用 2 分钟，若 `reset + 3 秒` 更早则精确选它。reset credits 使用独立 preference 周期。网络、timeout、401/403、5xx 与 schema incompatible 跨请求统一按 5/10/20/30 分钟 capped exponential 加 jitter，连续失败超过三次后保持 30 分钟上限并无限期产生下一次 due；429 取本地退避与合法 Retry-After 中更晚者。manual 可以越过普通退避，但 Store 与 policy 双层保证 60 秒最小间隔，且不能越过未来 Retry-After；foreground 只在上次成功超过 60 秒时立即刷新，wake 只刷新 stale 来源。cancelled 不增加 failure count，coordinator 使用 detached bounded context 释放 claim 并写下一计划；只有显式 disabled 才把 next due 置空。durability unknown 则保留 claim，待 lease 到期后重新校验当前时钟与事实。

settings commit 调用 `ReconcilePreferences`：关闭能力立即把 next due 置空并保留历史，重新开启 never-loaded 来源会安排启动请求。进程启动与每个 cron cycle 都回收已经到期的遗留 claim；即使 claim 在启动检查之后才到期，也不会永久卡住。周期 trigger 固定复用 `github.com/robfig/cron/v3 v3.0.1` 的 `@every 1s`、`SkipIfStillRunning` 和 `Recover`，生产代码不新增 ticker/timer/sleep loop。可复用 synthetic-only 验证入口见 [`docs/test/reset-credits-quota.md`](../../../test/reset-credits-quota.md)。

### 生产应用装配与凭据边界（TOO-306，Codex 在线凭据段为 legacy）

`startApplicationLifecycleRuntime` 仍是在线来源的 production composition root。TOO-442 之后，Codex Quota/Reset Credits clients 通过 App Server 公开接口读取，不再构造 Codex `auth.json` credential lease。下方 TOO-306 对 Codex token / `auth.json` 的描述只保留为历史装配说明。

`startApplicationLifecycleRuntime` 与 bootstrap/live scheduler 共享同一个 GORM Pure-Go Repository 和 Preferences loader，构造当前账号 binding、App Server Quota/Reset Credits clients 与 recorders、`QuotaRefreshCoordinator` 和 `QuotaRefreshRunner`。composition root 在开放 Core 查询和在线 runner 前先按当前仲裁规则重建额度派生投影；规则升级失败会阻止 Helper 启动，不能让 native light-index 路径继续服务旧版本 current。真实 PreferencesStore 启动时先让 quota runtime 保持 suspended：runner 与 generation admission 都不开放，组合 HomeRuntime 先恢复 `pending_resume` / `pending_switch`，只在 rollback 或 finalize 得到无 journal 的权威 snapshot 后 Resume 最终 generation；bootstrap status unknown/error 保留 journal、停止启动且不发 HTTP。随后 runner 从 Store 恢复 durable claim/schedule 并执行一次 due cycle，再由 robfig cron 唤醒；进程重启不复制尚未到期的请求，也不从 cron 内存恢复业务状态。开关关闭时只把对应 next due 置空，既有 observation、attempt、last-known-good 和 Reset Credits history 不删除。

credential provider 不缓存 token。每次 lease 都重新读取当前 confirmed Home，从文件系统根目录逐段以 no-follow directory FD 打开 Home，核对保存的 device/inode，再以 no-follow 方式打开固定 `auth.json`；只接受 1 MiB 内的普通文件，并在读取前后同时核对打开 FD 和目录 entry 的 device、inode、mode、size、mtime、ctime。打开后读中 rename/replace 会因打开 FD 与当前目录 entry 不一致而 fail closed，确定性 barrier test 同时证明 callback 不执行且错误不含新旧 token marker。内容使用有深度上限的 duplicate-key 检查，所有 JSON value 保持为可清零的 byte/`RawMessage`；只复制 `tokens.access_token` 给一次 callback，未知字段和 refresh token 不进入 domain result。callback 前再次读回 Preferences 并核对 `CodexHome`，因此 Home 在读取窗口切换时 fail closed，不会把旧 Home token 租给新来源。文件内容、RawMessage 和 token lease 在返回前清零；错误统一归一为 content-free `credential unavailable` 或 context 取消，不携带路径、字段值或底层正文。

缺失、畸形或被替换的 credential 会形成 `auth_required` attempt 和普通持久退避，不阻止 local-only Helper 启动，也不会在任意失败次数后停更。后续同一 confirmed Home 恢复有效 credential 后，自动 due、manual refresh 或每次 Helper 进程启动的一次 `startup` 重探都可以重新进入既有 claim/policy；quota 成功恢复还会立即唤醒同样因 credential 退避的 Reset Credits。settings application contract 使用真实 `Preferences.Service` 先完成 CAS，再调用 quota reconcile。CAS 已提交而 reconcile 失败时返回包含 committed snapshot 的 typed post-commit error，不能把持久成功谎报为未提交。Core RPC 只传来源给同一个 coordinator，继续受 Store 的 60 秒节流、Retry-After、revision 和 active claim fence 约束，不重写这些语义。

Swift client 通过 `NotifyLifecycle` RPC 只提交有限 sleep/wake/foreground 枚举。收到 system sleep 后，Helper adapter 先封闭 quota generation admission、取消并 drain cron/request，使睡眠取消按 `cancelled` 收口且不累计 failure count，再进入本地 lifecycle 的 `Drain(all)`；system wake 先完成本地 reconcile，再按同一 Home generation 恢复 quota runner 并触发现有 wake policy。foreground 继续只由 policy 判断是否 stale、是否处于 backoff、是否需要真正发起 HTTP。Home switch 的 `pending_resume` guard 持久化后，组合 HomeRuntime 先让 local lifecycle 写入 blocked/draining fence 并调用 scheduler `Drain(all)` 等待 active live/backfill slice，再封闭 quota generation admission、取消 cron/request、等待所有旧 token lease/recorder，最后 drain bootstrap generation；只有全部旧 writer 退出后 Preferences 才能提交 target generation。resolution 完成后 lifecycle `HomeChanged` CAS durable generation、保留用户 pause/system sleep 并 reconcile 新 Home，quota runner 最后对已提交 generation 幂等 Resume。旧 generation queued task 保留审计但不再 runnable，新 generation task 才能进入选择。

settings 固定先在 application control admission 内完成 Preferences CAS、释放 Service mutex，再进入 quota reconcile admission；这样 Home Confirm 的 Service mutex -> generation drain 不会与 settings 的反向锁顺序形成环。generation Drain/Resume 使用可取消的串行 transition，Resume 同 generation 幂等；runner fatal 会同步 seal/cancel 当前 generation，使 fatal 前已登记操作也能退出并被 drain。

shutdown 先停止接收 lifecycle，并封闭 application settings/manual/Home-switch admission；已接纳控制操作退出后，再取消并等待 quota cron、generation admission 与在途 request。取消 attempt 和 claim completion 仍使用既有 bounded detached persistence。Quota 完全 drain 后才关闭 bootstrap scheduler/coordinator，最外层 `Run` 最后关闭 SQLite。可复用 synthetic app integration 入口见 [`docs/test/quota-runtime.md`](../../../test/quota-runtime.md)。

### Quota Current 只读查询合同（TOO-266）

`quota-current-v1` 是只读 domain contract，不是 transport envelope。调用方提供 evaluation time。当前 Codex 在线查询只投影当前 confirmed `(account_scope, binding_generation)`；`account_scope = default` 的历史查询是 **legacy unassigned** 口径，不得把这些行归给第一个发现的账号。返回 `version/accountScope/evaluatedAtMs`、binding、按 primary、secondary 稳定排序的 windows、本地与当前在线 source summaries、nearest trusted reset、Reset Credits 动态汇总，以及 quota/reset-credits refresh status，随后由 Core adapter 映射为 Protobuf response。`remainingPercent` 只从选中事实的 `100 - usedPercent` 派生；真实 `usedPercent = 0` 返回真实 `remainingPercent = 100`，从未加载才返回 null 和固定 `never_loaded` reason。过期、stale、suspicious 或 conflict 仍保留 last-known-good 普通百分比；只有 freshness 为 fresh/stale 且 reset 晚于 evaluation time 时才返回 `resetRemainingMs` 或参与 nearest reset，suspicious/expired reset 只保留事实时间，不暴露可信倒计时。

Repository 在一个显式 GORM read transaction、同一个 SQLite snapshot 内读取全部 `quota_current` logical keys、对应 raw observations、完整 arbitration evidence、Wham source state、两个 durable refresh schedule 与 Reset Credits summary。并发 writer 只能让整份 response 看到完整旧版本或完整新版本，不能混出跨表时序。observation/current/evidence logical key 集必须完全一致；projection 缺行、多行、identity/provenance/shape 漂移时 fail closed，query 返回可恢复的 projection unavailable，不在查询路径写库。恢复只能由已有的显式 maintenance `RebuildQuotaProjection` 执行，调用方不得把查询失败当作 rebuild 授权。

每个 window 同时返回选中事实和按 observation ID 稳定排序的 explanation；explanation 只包含结构化 source、used/remaining、window/reset/generation、observed time、validity、disposition、reason 与固定 explanation code。source summary 只暴露 freshness、last success/attempt、固定 failure code 与 selected/conflict window count；Local freshness 只由 accepted observation 计算，在 10 分钟 freshness/reset 边界内为 current，之后为 stale，只有 suspicious/rejected observation 时仍是 unknown。refresh status 可以暴露 state、due/reason、manual/claim 时间和 trigger，但不暴露 claim ID/revision；Reset Credits 只暴露权威 available count、当前库存 items、动态 duration/freshness，历史总量与已使用数保持 unknown，不暴露 snapshot ID、credit hash；任何 response 都不包含 token、Authorization/Cookie、原始 HTTP body、raw error、JSONL path、request ID 或用户文案。

Local-only、Wham-only、双源一致、双源冲突、expired last-known-good、429 backoff、primary/secondary 跨窗口、Reset Credits 真实零/自然到期、空仓库与并发 snapshot 都使用 synthetic fixture 验证。可复用入口见 [`docs/test/quota-current.md`](../../../test/quota-current.md)。

### Core RPC 手动刷新合同（TOO-276）

`RequestQuotaRefresh` Core RPC 只接受有限 `quota` / `reset_credits` source。`internal/core.Service` 在 Helper 启动时绑定既有 `applicationLifecycleRuntime` command；它不重写 coordinator，不绕过 60 秒 durable 手动间隔、Retry-After、active claim、generation fence 或调用期 credential provider。返回 receipt 只包含 source、next due、固定 reason 与 last manual time，不暴露 source instance、scope、claim ID、revision、token 或底层 cause；非法 source 与依赖失败映射为 content-free gRPC status 与 `ErrorDetail`。

`/quota` 只消费 generated `QuotaCurrentResponse` 和该 command。页面按 DTO 原样展示真实 windows、Local/Wham source summary、固定 explanation/failure code、Reset Credits 和两类 refresh status；observation ID 仅作 vnode key，limit/account/schedule identity 不进入 DOM。unknown 使用 `--`，真实 `0` 保留数值与 progress semantics；query 或 command 失败时继续显示 last-known-good，不用空态或伪 100% 覆盖。1 秒 clock 只更新可见倒计时且在组件卸载时释放，不能触发网络、参与仲裁或成为 scheduler。手动动作同时请求两个有限 source，任一失败时显示固定文案，并在 settle 后仅失效 authoritative quota query；后续 durable commit event 仍负责再次通知可见 query。

## Client 展示语义

```text
fresh:           5h 剩余 62% · 2 分钟前 · 在线
stale:           5h 剩余 62%
expired_unknown: 5h 剩余 62%          # Codex / 仍有 last-known-good 百分比的窗口
conflict:        5h 剩余 55%
```

Cursor Grok Bot 过期周窗不套用上面的 “expired 仍显示百分比”：没有当前官方周 observation 时显示 `--`，不能把上一周百分比冒充新周。`0%` 只表示确认已用 0；`--` 只表示未知、不适用或尚未加载。不适用文案为「这项额度不适用于当前套餐。」，从未加载为「这项额度尚未加载。」，其它 unknown 为「这项额度暂时无法获取。」

Tray 和 Popover 始终使用普通百分比，不用 `≤`、`?`、状态胶囊或说明文案向用户区分 fresh、stale、expired_unknown 与 conflict。存在 last-known-good 时继续显示当前选定值；从未取得 accepted observation 时才显示 `--`。Cursor 菜单栏紧凑行只保留两个模型月额度（`月剩 a% · b%`），Grok Bot 周额度出现在展开 Popover、Overview 条带和额度详情，避免标题过长。Quota 详情页仍可展示各来源 observation、时间、generation、原始 validity 与派生 disposition/reason/explanation，供诊断 current 的选择依据。`trusted`、`stale`、`expired_unknown`、`suspicious_candidate`、`source_conflict`、`unavailable` 是固定、无上游正文的 explanation code；UI 文案在后续卡映射，不读取数据库外的日志文本。

## 验收场景

Wham credential仍只由 memory credential provider在单次 request lease中提供；HTTP request完成、失败或取消后立即删除 `Authorization` header，provider关闭时清零持有字节。response body只产生 allowlisted observation/digest与固定 failure code，401/403/429/network/schema错误不会把 body、token、header或raw error带入Store、DTO或日志。M11 privacy runner复用这些 focused tests，不发真实网络请求。

- 网络失败不把 38% 变成 0%。
- 同 reset 下 used 降低不覆盖 current。
- reset 推进后的低 used 能进入新 generation。
- reset 已过且刷新失败时保留 last-known-good；无历史值才显示 `--`。
- 本地新高值可更新在线旧值，在线新低值不能覆盖本地高值。
- 401 后停止重复请求。
- partial response 不删除 weekly。
- JSON 解析失败不产生 observation。
- 手动刷新绕过退避但不绕过校验。
- Reset Credits 原始 ID/文案不落库，动态汇总在自然到期后不保留伪 available。
- 进程退出、请求取消或 claim 过期后都能从 durable schedule 恢复，且不会产生重叠请求。

可复用的 synthetic-only 验证入口见 [`docs/test/window-generation-observation.md`](../../../test/window-generation-observation.md)。


## 刷新可靠性与界面状态（TOO-474）

`account/rateLimits/read` 的 quota 请求只解码 quota 字段，Reset Credits 请求只解码库存字段；共同的 `accountId` 和 RPC 协议仍严格校验。`credits:null` 保留为缺失明细，数量为 0 时可确认为空库存，非零时标记明细不可用；clone 不把 nil 改成已知空数组。过期但仍标记 available 的项、数量/明细约束冲突等在 client 形成 `schema_incompatible` 来源失败，保留最后成功库存，不进入 writer。Store 的内部约束、账号 fence 和事务校验继续生效。

RPC deadline 会关闭当前会话的读写 pipe；子进程使用 context 取消并等待回收，清理最多额外等待 2 秒。默认请求/退避共享 47 秒预算（15 秒 × 最多 3 次 + 2 秒），不增加无限重试。常规失败继续沿用已有持久退避与 claim CAS；手动请求已执行但来源失败时返回失败，不能误报“已更新”。

刷新器停止时发布 `CurrentRefresh.runtime`，只含 running/paused/stopped/recoverable/blocked、有限失败阶段/原因、失败时间与诊断丢失计数；不携带 scope、路径或原始错误。手动刷新只对 deadline/busy/IO/队列满等已知暂态退出恢复同一 Home generation；sleep、关闭与永久 Store/内部约束故障不允许这条恢复入口绕过保护。确认新 Home 的既有恢复协议不变。新 worker 完成 durable claim 后记录 runtime recovered。

一个由 Helper root context 拥有的独立观察任务，根据已校验 `FreshUntilMS + 1`、reset 和库存到期时间触发 `quota_codex` 失效；提交新记录时重新安排。它只读现有 Store，不调用上游、不改仲裁、不依赖刷新 worker 存活；关闭先取消并等待退出。菜单栏与页面通过同一查询重算 freshness，保留最后可信百分比并解释停止原因。健康查询把实时 worker 停止组合到 online_quota degraded，保留其他组件和更高优先级的存储保护。

诊断和验收入口见 [刷新可靠性 runbook](../../../test/quota-refresh-reliability.md)。

## 计费 Credits（TOO-702）

本轮只处理官方计费 Credits 的余额与消耗语义。复用同一次 `account/rateLimits/read` 的 `credits.balance`、`hasCredits`、`unlimited`，按已确认账号和 limit bucket 保存；不增加私有请求、充值、购买、余额告警或 Token 到 Credits 的换算。Reset Credits 保留既有独立合同。

Go Helper 是唯一业务事实源：`internal/creditbalance` 校验有界精确十进制字符串、保留零/缺失/无限额；非法可选 Credits 不破坏合法配额窗口。账号 sandwich、Home/generation fence 和请求事务覆盖新增余额事实；切换中的账号不显示其他账号余额。失败保留最后成功值及原时间，十分钟以上标记 stale，同一时刻不同余额标记 conflict 而不任选或相加。历史为最近 30 天每天最后一次有效 UTC 观测，缺口不补值；同时间冲突点保持未知。历史清理与账号保留策略同时覆盖 Credits。

本机 SQLite 结构 v39 追加 `codex_paid_credits`；CoreService 增量字段 `paid_credits` 给当前额度及已检测账号。Swift/C# 只格式化与展示，不直接读取数据库或重新计算口径。中心 schema v8 追加 `pulse_paid_credits`，通过既有配对、认证、outbox、receipt 与账号关系上传；新事实先探测鉴权 `/api/v1/sync` 的 `paid_credits` 能力，旧中心不接收新字段，既有上报继续工作。已入队批次不改写。中心按账号与 bucket 选最新原观测，多机不求和，设备筛选在聚合前生效。

消耗合同当前为 `consumption_state=source_unavailable`，今日/7天/30天显示未知。2026-11-11 核对 Codex CLI 0.167.1：公开 schema 中 `account/usage/read` 的 `estimatedUsageCreditsMicros` 仍明确为估算；没有可验证的账号实际扣费流水。未来接入实际流水须保留扣费/充值/退款/调整的类型、单位、发生时间及稳定事件 ID，以幂等事件聚合周期消耗；不能使用余额差分、请求接收时间或 Token 价格冒充它。此后才能开放对应消耗数值。

验证入口与已执行范围见[Credits 验收](../../../test/paid-credits.md)。

### 真实数据验证补充（2026-12-07）

实际消费导出为跨平台文件 `internal/reporting/account_window_usage.go`，经能力协商补传最近28天、每窗口最多4个仲裁后周期，包含已结束周期；完整范围证明采用相同周期下界，仍切断换号与规则变化，避免reset后历史事实丢失。AGY当前目录独立于消费完整性，通过真实空范围 `(t,t]` 传输；零跨度记录既不形成覆盖，也不占训练证明预算。中心将该目录约束在同设备、Home及规则内使用。来源不完整时不生成容量；可信额度为0时仅剩余为0，整窗仍需校准。实际数据条件与未通过项见[真实账号结果](../../../test/too-769-real-accounts.md)。
