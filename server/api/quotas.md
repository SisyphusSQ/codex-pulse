# 中心配额与周期 API

## 剩余使用容量

`GET /api/v1/quotas/capacity` 要求管理员会话，接受 `account_key`、`provider=codex|cursor|grok|agy`、`client_id`，不接受 `window_key`。没有 `account_key` 时须明确四平台之一，仅返回范围内的身份未确认候选；AGY 没有当前账号目录时为空，Cursor/Grok 为空。匿名/collector 沿用 401/403，非法参数 400，预算超限 413；查询不触发采集端刷新。

响应 `data` 包含 `version`、`evaluated_at_ms`、`scope=center_observed_only`、`windows`、`constraints`。每个窗口绑定账号、池、真实起止、原始观测/评估时间、规则/价格版本、预算单位及完整样本证据，含默认 `recent` 和所有 `models` 情景。估算的 `tokens` / `api_micros` / `full_tokens` / `full_api_micros` 均为 `{value: 十进制字符串或null, reason}`，Token 与费用可以分别未知。`method` 为 `none|recent_calibration|official_rate|model_calibration|api_reference|policy_reference|reference_budget|confirmed_zero`。`constraints` 只在同一池、模型与费率条件的必要窗口间求连续可用最小值。必要窗口未知时不声称完整容量。

账号、证明、原始观测、稳定事实和发布贡献共用只读快照。最多 1024 个有效范围证明、200000 条被检查事实、每窗口 100000 条观测、2048 个模型；超限拒绝，不截断训练。中心只接纳已完成发布且数量、ID 集合摘要完全一致的范围，未知分量不能以可计价小计替代。Cursor/Grok 保持空模型；AGY 仅保留当前目录中的模型及未知原因；API 目录不证明当前账号可使用。订阅百分比与独立购买 Credits 分开。

Web `/quota` 在选中账号详情的最后，以默认折叠容器展示容量和购买 Credits 情景。各行互斥，不求和；API 等价费用不是余额或账单。完整性校验同时包含指定设备/Home 的已发布消费集合、账号归属和证明摘要；部分发布、迟到未齐、来源代次交叠或当前规则不匹配时保留未知。同一请求按池复用证据读取，原始观测超预算时返回 413，不截断后训练。见 [算法与来源](../../docs/design/details/quota/README.md#剩余使用容量too-769)、[验证](../../docs/test/quota-capacity.md)。

`GET /api/v1/quotas` 只允许已授权管理浏览器。可选 `provider=codex|cursor|grok|dsh|agy`、`account_key=<中心账号键>`、`client_id=<采集客户端UUID>`；未知、重复或非法参数返回 400。collector Bearer 返回 403，匿名返回 401。

响应为标准 envelope 的 `data`：`evaluated_at_ms`、规则版本、账号资料、`windows`、`credits` 和 `coverage=observed_only`。没有数据时数组为空，不造 0 或完整历史。

- 账号是 Provider + 原始 ID；邮箱不唯一。窗口按账号/Provider/limit/window_kind/实际分钟数分组。未关联历史保留在库中，普通 SQL 查询在分组前排除，不返回账号分组。
- `current` 保留选中 used/remaining、原观测时间、来源设备、reset、freshness、冲突及有限原因。仅 confirmed/fresh/无冲突且 reset 未过时提供 `reset_remaining_ms`。过去 reset 保留绝对时间和最后可信值，状态 `expired_unknown`。
- 同一种来源的多机观测按原采集时间更新，合法 used 下降保留；不同来源沿用本机 arbiter 的冲突规则，不加百分比。同一时刻相同周期存在不同设备数值时显式 conflict，不提供倒计时；选中来源和全部证据均返回。
- `observations` 包含来源、原观测/接收时间、历史来源、有效性、仲裁 disposition/reason 及中央 canonical reset/cycle ID。只保留 metadata 和统计，不含原响应、本地 generation、路径、认证或 raw credit ID。
- `cycles` 来自原始时间/reset 的共享仲裁结果，处理固定锚点漂移、provisional reset、真实换代与迟到。Cycle ID 是中央窗口键 + 规范 reset 的可重算键；不是本机 generation，也不是未观测的周期计数。
- legacy/linked history 单独计算并只进入历史周期；不影响当前值、freshness 或预测。退役 Codex 专用 limit 遵循本机明确名单，不影响 Cursor/Grok。
- Credits 按账号选择最新可信原观测，三机库存不相加；失败记录保留旧库存和原时间并变 stale。`observed_inventory` 是源观测库存；只有 fresh、无冲突且完整到期分布时 `available_inventory` 扣除已知到期数量。`next_expires_at_ms` 与 `next_reset_at_ms` 独立，不从到期推 reset。库存采用十进制字符串。

一次读取的所有表共用只读 snapshot。原先全局 100,000 条观测预算改为窗口摘要与四周期读取；账号/客户端最多 10,000，逻辑窗口最多 4,096，单窗口摘要证据最多 100,000。超预算仍返回 413，不伪装完整。Credits 读取各账号最近有效值与最近失败证据，同时间副本保留冲突判断。两种数据库沿用同一 read adapter；SeekDB 结果与独立 MySQL 8.4 验收分别记录。

实现与验证入口：[中心配额设计](../docs/design/details/quota/README.md)、[开发验证](../../docs/test/multi-machine-reporting.md)。

## 节奏

`GET /api/v1/quotas/pace` 使用相同浏览器授权、筛选、预算和只读快照。返回 `evaluated_at_ms`、账号、`windows` 与 `coverage=observed_only`；窗口含同一可信 current、时间进度/偏差、本周期实际采样、上一周期、至多四个首尾覆盖的历史周期、5% 进度网格上的历史区间及耗尽预测。

中心调用纯 Go `quota.ComputePaceWindow`，与本机使用同一个曲线压缩、阶梯基线、中位区间与 recent Theil-Sen 算法；前端只展示结果。本周期曲线仅返回实际 `observed_at_ms`，不把本机显示延伸到现在的端点当成新采样。平台首末点和下降保留；基线网格是计算结果，不能冒充观测。

预测 `state=unavailable|on_track|at_risk|exhausted`，`method=none|recent_theil_sen`；缺少窗口、身份未确认、陈旧、冲突、稀疏、平台、无效证据及预算分别给有限 `unknown_reason`。at_risk 才提供耗尽时刻与距 reset 提前量。真实数据未采集的时段仍为缺口；没有耗尽时刻不能用前端公式猜一个。

复用现行证据要求：至少三条实际观测，跨度至少 30 分钟；lookback 是窗口时长的四分之一，限定在 30 分钟至 24 小时。同一时刻重复副本去重，已关联历史不参与预测/当前 freshness。Theil-Sen 至多 512 个唯一时间点，超出返回 `evidence_budget` 并保留完整曲线，避免二次组合耗尽资源。

历史 `complete` 表示该周期实际首末采样覆盖前 10% 与后 10%，并不声明中间每个时刻都有观测或完整历史上传。没有满足条件的历史基线保持 NULL/空数组；legacy 仅用于允许的曲线、上一周期与基线，不提升当前可信性。

## 当前周期模型用量

`GET /api/v1/quotas/model-usage` 要求管理员会话、`account_key` 和对应的活跃窗口 `window_key`，可带 `provider` 与 `client_id`。Codex 支持 `limit_id=codex` 的实际活跃窗口，短窗须有协商后的 v2 周期能力；AGY 及其他具备已确认账号绑定的 Provider 支持其当前有效额度窗口（含 5h 与周窗口）。账号、设备筛选和窗口起止沿用摘要；找不到对应窗口返回 404。展开明细时查询，受同一账号周期 200,000 条事实预算约束。

同一只读快照返回 `evaluated_at_ms`、实际周期 `window_start_at_ms` / `resets_at_ms`、`recorded_tokens` 与 `models`。无有效周期或尚未上报账号用量时，总量为 NULL、明细为空。已有周期记录且没有事实时，总量为 `"0"`、明细为空；周期能力按 `(provider, account_key, window_duration)` 严格隔离，避免 5h 与周窗口互相误触发。

账号事实决定总量，已发布的会话贡献按相同事实 ID 与 Provider 补充模型和计数。明细按已知模型、`unknown_model`、`unmatched` 排列，已知模型按总量降序；AGY 模型使用规范展示名映射。每行含 `kind`、可空 `model` 和 `name`、`total_tokens` 及可空的 `input_tokens` / `cached_tokens` / `output_tokens` / `reasoning_tokens`。Token 使用精确十进制字符串。缺失分项返回 NULL，所有行总量与 `recorded_tokens` 对账。

## Web 展示约定

Web 按原始账号键筛选，不使用邮箱作唯一键；quota/pace 分别返回自己的评估时间，页面不得宣称两次请求同快照。30 秒轮询只读取已收到事实，不触发采集端刷新。reset_remaining_ms 以中心确认时快照展示，不能用旧 reset 在前端推测新周期或重置 used。实际采样只画离散点，历史 band 虚线注明计算网格；下降保留，不按缺口补线或追加当前时刻。

## 四周期与按需读取

新增 `GET /api/v1/quotas/accounts` 只读取账号目录，沿用管理员鉴权。`/quotas` 支持 `view=summary`：只返回 current/Credits，观测与周期数组为空，首屏不统计历史数量。

`window_key=<64位十六进制>` 限定一个窗口，仍受到已验证管理员身份和 provider/account/client 筛选约束。`view=evidence` 必须提供 window_key；page 为 1..100000，limit 为 1..100（默认 20），返回 observation_count/page/limit 与分页观测，不携带完整周期 ID 列表。没有可识别周期时仅加载最近 100 条证据；有周期时保留四周期及有限最近异常证据。后端在选中窗口内完成仲裁后分页，不能宣称任意规模历史都下推到 SQL。

Pace 接受 window_key，当前与历史每周期最多 512 个真实显示点，预测使用原有完整当前周期证据。四周期是当前/最后有效周期与之前三个已观测周期，不推断缺失周期。结束周期连续同状态保留首末，当前周期保持完整；`server.quotaMaintenance` 显式启用后台精简。无法可靠归入周期的异常事实保留，退役事实摘要保证原样补传不复活。详见[设计](../../docs/design/details/multi-machine-reporting/center-query-performance.md)。

## TOO-524 用户查询收窄

普通 windows/Credits 查询在 SQL 分组/排名前排除 `account_key IS NULL`。Codex 仅通用 limit：Pro/prolite/pro5x/pro20x 为10080分钟，Plus为300/10080分钟；其他窗口保留但不进入 summary/pace/evidence。维护专用 RawHistory 不能由HTTP指定。Web保留节奏与历史，移除来源证据标签和请求；后台evidence接口保留，支持direction=asc/desc，默认观测时间倒序，先仲裁/排序再分页。

## 计费 Credits 余额

`GET /api/v1/quotas` 增加 `paid_credits` 数组，与既有 Reset Credits 的 `credits` 分开。每项为 `{account_key, credit}`；credit 使用共享 camelCase 字段：`limitId`、`state`、可空 `balance` / `hasCredits` / `unlimited`、`observedAtMs`、`checkedAtMs`、`freshness`、`consumptionState` 和 `history`。history 点为 `{observedAtMs, balance?, unlimited}`，每天最后有效 UTC 观测，近 30 天缺口不补值。余额为精确十进制字符串，客户端只格式化。

账号、provider、设备筛选均在选样前生效；不同账号/bucket 分开，三台机器的相同账号余额只选原始时间最新值，不求和。同时间不同值为 conflict，余额未知；超过十分钟为 stale。`consumptionState=source_unavailable` 时今日/7天/30天实际消耗保持未知。Web 显示观测时间与历史，不从余额差分推定扣费，不将 Token 价格或 Reset 次数混入余额。

## Antigravity (AGY) 多配额池

`provider=agy` 支持来自 `agy_ls_rpc` 的多配额池观测（`agy.gemini`、`agy.argon`、`agy.carbon`、`agy.claude_gpt` 及未知池 `agy.pool.<slug>`）× `primary`（5h / 300m）与 `secondary`（周 / 10080m）窗口。

- 账号身份仅使用 64 位 SHA-256 `account_scope` 摘要与非敏感标准化 `plan`（不含邮箱原文）；多机同账号观测按 `(provider, account_key, limit_id, window_kind, window_minutes)` 聚合仲裁，不相加设备百分比，同时保留各设备 `client_id` 证据供 `client_id` 筛选。
- 复用共享 `ComputeQuotaWindow` 与 `ComputePaceWindow`，支持 `/api/v1/quotas`、`view=summary`/`evidence`、`/api/v1/quotas/accounts` 与 `/api/v1/quotas/pace`。

### 中心容量口径 v4（TOO-769、TOO-784）

`GET /api/v1/quotas/capacity?provider=codex&account_key=...` 仍要求管理员会话，并遵守 `client_id`、账号和 Home 来源边界。算法版本为 `quota-capacity-v4`，只返回 Codex 的 GPT-6 Astra 起目标型号及 AGY 当前账号模型。Cursor/Grok 无预测模型。历史计价目录与预测目录分开维护。

`windows[].models[]` 的 `estimate.full_tokens` / `full_api_micros` 为主口径，`tokens` / `api_micros` 为当前剩余。`method=model_calibration` 为直接单模型实测，`api_reference` 为已校准同池预算的参考估算。新增 `samples`（有效纯模型区间数）、`rate_pp_per_usd`（百分点/美元，十进制字符串或 null）、`multiplier`（相对同池同窗口实测基准，十进制字符串或 null），`windows[].baseline_model` 标识基准。没有基准不输出假定1×。缺值保留指标原因，不将未知视为零；额度耗尽时保留已知整窗容量。独立 Credits 只显示当前余额容量。

#### GPT-6.3 Astra

Codex 订阅窗口返回 `window_minutes`。`gpt-6.3-astra` 追加在原有倍率基准顺序末尾。自身纯模型样本达到至少 3 个有效区间、累计至少 30 分钟且额度变化达到 `max(5pp, 5 × 精度)` 时，直接返回 `model_calibration`，不叠加政策倍数。

自身样本不足时，只有同账号、同 `codex` 池、同套餐规则、同窗口长度的 GPT-6.2 Astra 纯模型实测也达到上述门槛，才可返回 `policy_reference`。政策适用明确的 Plus、Pro（含 prolite、pro5x、pro20x）和 Business。中心窗口筛选仍只纳入前述 Plus 与 Pro 系列。其他套餐、混用区间、已知非 Standard 档位均不能提供此基准。证据不足时保留 `evidence_sparse` 或具体不可用原因，不按相同 API 单价借用整池容量。确认耗尽时剩余为 0，整窗容量仍须有依据。

依据 [OpenAI 的订阅用量说明](https://openai.com/index/introducing-gpt-6-3-astra/)，假设 6.2 样本和 6.3 均使用 Standard，且输入、缓存、输出结构不变，以 6.2 实测整窗用量的约 3 倍估算 6.3 情景，再按 6.3 单价计算 API 等价费用。该假设不确认实际速度或账号访问权限，不改变 `recent`、其他模型或购买 Credits。情景的 `samples` 仍为 6.3 自身样本数，`multiplier`、`rate_pp_per_usd` 均为 null。`estimate.basis` 返回以下依据。

| 字段 | 值或含义 |
| --- | --- |
| `source` / `version` | `codex_astra_standard` / `codex-astra-standard-2026-12-11` |
| `token_basis` / `usage_factor` | `assumed_standard` / `"3"`（近似倍数） |
| `baseline_model` / `baseline_samples` | `gpt-6.2-astra` / 6.2 纯模型有效区间数 |
| `source_url` | 上述官方政策链接 |

`constraints` 无法表达速度假设。政策情景只在单窗模型行展示，约束值保留 `constraint_unknown`。若同一账号、池、模型及档位的任一必要窗口已确认耗尽（`state=exhausted` 且剩余为 0），跨窗约束确定为 0，`limiting_window` 指向耗尽窗口，与窗口顺序无关。正余额估算向下取整所得的 0 不作为耗尽证据。

购买 Credits 走独立的 `official_rate` 路径，规则版本为 `codex-credits-standard-2026-12-11`。按照 [Codex Standard 费率](https://learn.chatgpt.com/docs/pricing)，6.3 每百万未缓存输入、缓存读取和输出 Token 分别需要 200、10、1000 Credits。输出含推理，缓存写入不单独计费。

#### AGY

AGY 优先使用来源明确声明的共享组，`pool=agy.group:<key>`，并返回 `pool_name`、`window_minutes`；旧元数据仍为 `agy.model:<id>`。组成员、模型档位、5h/周窗必须有来源声明，不按名称或相同比例猜测。已声明窗口但未提供reset时仍保留 `reset_ms=0,start_ms=0`，可给带假设的参考容量，不伪造周期起点。

`estimate.basis` 为可选依据，包含 `source`、`version`、`token_basis`、`full_api_micros`，以及可选 `input_micros_per_million`（十进制字符串）。`source=small_sample_ratio` 表示完整消费区间的小样本费用比；`pool_calibration` 表示同池实测预算的价格换算；`example_budget` / `method=reference_budget` 表示纯未缓存输入的示例预算假设，不能标作实测。假设为5h $150、周 $600，非官方额度、不按套餐倍数放大。窗口可返回 `state=reference`；确认耗尽时剩余为0且保留整窗参考值。当前账号缺少目录时仍为空，不给未知账号发放默认容量。入口保持账号详情最后的默认折叠区。
