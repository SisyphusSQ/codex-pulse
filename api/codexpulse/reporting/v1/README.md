# 中心上报协议 v1

## TOO-769 实际窗口与容量完整性证明

鉴权 `GET /api/v1/sync` 的 `account_usage_windows_v2` 允许发送 `AccountTokenUsage.version=2` 的 Codex 实际窗口（不限于旧周窗）；缺失/false 时不发送该扩展，旧周窗版本、稳定 ID、游标与不可变待传正文保持兼容。

`capacity_evidence_v1` 允许可选 `Batch.capacity_evidence`，每批最多 32 条。字段为 `provider`（仅 codex/cursor/grok/agy）、已确认 `account_id`、非 default 的 `local_scope`、明确 `pool_id`、已知 `rule`、脱敏 `home_id`、不透明 `source_epoch`、`from_ms` / `through_ms` / `collected_at_ms`、`fact_count`（不超过单快照事实预算）和 `facts_digest`（排序去重后的稳定事实 ID 集合 SHA-256 键）。`source_epoch` 由 Home 分区、Home generation 和 binding generation 的键生成，不上传原始 generation。满足 `from <= through <= collected`；消费集合采用 `(from, through]`，起点只作配对锚点。账号/设备由鉴权 collector 与同批/既有 binding 验证，接收时间由中心写入。

证明只声明客户端已完整导出的可信消费范围，不包含预测、原始正文、路径、凭据或原始本地 generation。中心分别核对该设备/Home 的已发布消费集合与账号事实的数量、ID 摘要、分量和完整发布状态；证明先到、部分发布或新增迟到消费尚未完成账号归属和新证明时不训练。不同设备、Home、binding 代次和规则不得拼接观测端点；无法唯一确定来源的交叠范围保持未知。当前套餐规则不由旧证明覆盖。订阅、购买 Credits 与实际扣费不混合；报价和预测不写回账目。当前只有 Codex 来源能提供这些证明，Cursor/Grok 身份及 AGY 明确模型成员映射不足时不伪造上报能力。见 [账号周期](../../../../docs/design/details/account-cycle-tokens.md) 与 [验证](../../../../docs/test/quota-capacity.md)。

这是独立的 HTTPS/私网 HTTP 白名单 contract。身份来自 Pulse 配对凭证，payload 不声明客户端 ID、角色或执行设备。CoreService 仍仅用于本机 Swift/Helper UDS，新增本机同步 RPC 后精确握手版本为 `core-rpc-v9`；中心上报保持独立协议 v1。

`POST /api/v1/pair` 以一次性采集码换取凭证，`POST /api/v1/batches` 发送持久批次；响应使用 Server 的 `code/data/request_id` envelope。Receipt 的版本、batch_id 和接收时间必须全部有效，本机才推进确认进度。设备凭证只在 Authorization Header 使用。

## 用量事实

SessionSnapshot 的 Provider + 原始 Session ID 是中心会话身份，HomeID 是安装级 HMAC 来源分区，不是全局账号。revision 在受保护的同步库内跨重启单调递增，与本机索引 generation 无关。每个快照完整替换同一设备、Provider、Home、Session 的来源事实；deleted 是明确的来源 tombstone。尚未就绪/部分失败的本机来源不能用于删除扫描。

ContributionID 使用 Provider、Session ID、UTC 观测时间、nullable Token 计数与相同事实的出现序号。它不包含设备、路径、offset、generation、模型或价格。完整事实序号先确定，再应用首次补传起点；索引重建与价格修订不因此产生新增消耗。相同事实真实出现多次仍保留多条贡献。

价格采用历史版本与整数微美元费率证据。`codex_model_sum` 在查询范围内按原有模型/价格版本分组、汇总计数后舍入；reasoning 是独立 output 类计数，不能漏计或当 output 子集。累计计数各自增量化，单条缓存 delta 可以大于 input delta，可分解性在分组后判定。`cursor_range_sum` 对查询范围内的可定价事件 numerator 求和后统一舍入，缓存读/写独立于 input。`event_cost` 保留本机已有事件金额。reported charge 与 API 等价成本分别保存。

Cursor Dashboard 的本机表只保留当前账期，因此 HomeID 同时包含账期来源分区。旧分区留作已观测历史，下一账期不会把旧账期当删除。无法关联 Session 的 Dashboard 事件使用 `session_kind=unassigned_usage`，内部来源键不冒充原始 Session ID。没有模型/时间/完整计数的数据保持 unknown/unpriced/partial。

Invocation 仅包含工具/技能名、真实时间、结果与允许的 duration，不含参数或输出。其稳定身份按 Provider、Session、类型、名称、时间和同事实序号确定。

## 配额与元数据

原始账号 ID、邮箱、套餐、项目名、会话标题、原始 Session ID、reset、真实窗口与结构化历史允许上报。AccountBinding 只关联已确认账号的本地 scope，不绑定整个 Home 的历史用量。原始 JSONL、正文、思考、工具内容、auth.json、Agent 凭据、原始请求响应和完整本机路径不在协议内。

设备覆盖与真实采集截至时间独立于接收时间；没有事实时保留 NULL。Version 是 Helper 版本。在线心跳不代表全历史完整。

### 账号与配额导出

Codex 原始账号 ID 仅从既有 `account/rateLimits/read` 的 typed 结果取得，经过原有前后账号一致、Home/generation fence 后记住 scope 与 ID 的关系；邮箱/套餐沿用同一已确认账号资料。上报不会另外查询配额，也不解析 auth.json/JWT。关系保存在私有 `reporting.db`，不进入 Swift、偏好或日志。账号 A 切至 B 时保留 A 的已确认关系和不可变旧队列，历史逐条按原 scope 关联；Session/Token 不被当前账号接管。

Cursor/Grok 当前受支持配额链路没有可验证的原始账号关系，保持设备来源下的待关联观测；不从邮箱或认证文件推断身份。Grok 旧库只有当前快照时导出其真实观测，与历史使用相同事实键，不补造关闭期间历史。

`observed_at_ms` 保留原始观测时间。Codex 合并样本只导出实际保存的首末端点；Cursor/Grok 保留实际 `window_start_at_ms`、时长和 reset，generation 只用于本机分页。`linked_history` 限于 Codex 原始 default 历史；`association_scope` 指向本机已经确认的 scope，中心验证同一 collector 的关系。解除显式关联更新归属，保持原事实、观测时间与首次 receipt；linked history 不升级为当前额度或 freshness。

Reset Credits 上传库存、详情状态、按到期时间汇总的 `expiry_schedule` 和 `next_expires_at_ms`；不含 raw credit ID、请求 ID、响应或 source file。到期时间与 `next_reset_at_ms` 分开，没有已知 reset 时保持 NULL；完整详情的可用数量必须与库存对账。

账号资料与事实各自计算 checkpoint，整页变更在同一事务中打包入队。分区包含 Home、已确认关系和显式历史关联 revision；前后分区不一致则不推进游标。同步库 schema 3 显式升级 schema 1/2，保留盐、revision、游标、凭证及原队列。

## 预算

每请求最多 8 MiB；最多 32 个 Session 快照、32 个账号/关联、1,000 个配额观测、100 个 Reset Credits 记录、5 个 Provider 状态。每个传输片段最多 20,000 条用量与调用事实之和；完整快照最多 200,000 条事实 / 64 MiB（包括片段重复元数据），最多 256 个片段。时间限制在 JavaScript 安全整数范围，Token/金额使用十进制字符串保留 int64 精度和 NULL/零差异。未知字段、重复字段与非法枚举由接收端拒绝，错误不回显内容。

本协议首次发布前仍与实现同时演进，当前版本没有已发布的跨版本兼容承诺；正式发布后改动须设计升级与版本拒绝语义。

## 中心接收与来源仲裁

采集客户端、Batch 标记、来源更新和中心投影在一个事务内提交。重复 batch ID 的同一语义正文返回原接收时间，不同正文返回 409。来源的同 revision、不同内容拒绝；过旧 revision 只做幂等确认，不覆盖当前事实。

中心重算 Contribution/Invocation ID，不信任客户端随意指定的贡献身份。每会话保留最多 128 个来源分区、合计 64 MiB 白名单快照；合并投影最多 200,000 条事实/64 MiB，超预算整批拒绝。跨设备锁定会话 owner，按固定 session key 顺序取锁，MySQL 来源读取使用当前 locking read；账号 owner 同样按全局账号键排序，避免交叉更新。

可比较的包含关系选择覆盖更完整的事实集合；相同贡献不会相加。不可比较来源保留已接受集合并标记冲突。部分修订不能擦掉已接受事实。完整新修订只在中心时钟往前连续 7 天内自动纠正或移除自身贡献，建立 correction fence。窗口使用单条贡献的 UTC 发生时间，恰在边界的贡献仍可修订，无时间事实保留原值。窗口之外，同 ID 保留已确认的 Token 和已知计价证据，允许填入同模型原先缺失的价格。可比较的历史补传按贡献 ID 去重；如果新快照在声明或已报告的覆盖范围内遗漏旧 ID，保留已接受历史，避免把可能的改量并入旧量。

Codex Helper 分别读取未归档和已归档列表，任一分页失败则本轮元数据读取失败。列表未返回的会话不产生删除标记。中心继续确认旧 Helper 的原始 tombstone 及重复批次；已有的 Codex 来源和用量仍保留，且不会将旧事实的采集时间改成接收时间。其他来源在移除后仍保留受保护的历史贡献；逻辑删除适用于不再保有可展示事实的会话。运营恢复应以指定会话及可核实来源证据为界，见[中心运行说明](../../../../server/docs/test/operations.md#codex-归档用量定向恢复)。

### Codex 子代理与定向修订

中心 schema v14 在同步能力中返回 `codex_spawn_usage_v1`。Helper 新版在导出经新解析器计算的会话、子代理、账号窗口和容量证据前检查该能力。部署时先升级中心。快照的 `parent_session_key` 是直接父会话的稳定键，`session_role=subagent`。父子元数据随来源与全局快照发布。每份快照仅携带自身贡献，详情按已选来源递归读后代，保留查询的时间、模型及设备范围。

`codex_usage_version=1` 表示新版用量口径。只有当原始累计满足 `total_tokens = input_tokens + output_tokens`，且本次推理增量在输出增量以内，Helper 才拆出推理。非零更正的贡献附带 `codex_inclusive_ordinal`。计算稳定 ID 时将推理加回输出与旧总量，按原观测时间和相同事实的原序号重建身份。账号事实复用同一 ID。中心验证新旧计数和 ID，窗口外保留普通事实的保护规则。审计表 `pulse_codex_usage_corrections` 记录会话键、贡献 ID、观测时间与新旧总量。账号事实原位更正，原有设备来源和容量集合引用继续指向原 ID。旧账号报文重放时应用已登记的更正，账号归属冲突仍回滚整批。

执行顺序与对账指标见[子代理回补手册](../../../../docs/test/codex-subagent-backfill.md)。

Cursor Dashboard 的同设备多个账期合并为历史集合，不与 cursor_local 再次相加；另一个设备复制账期只增加 provenance。原始 Session 无法确定时仍保持 unassigned_usage。

账号键来自 Provider + 原始 ID，邮箱不承担唯一关系。AccountBinding 只证明同设备/Provider/local scope 的关系；同 scope 不能改绑不同账号，其他设备同名 scope 不能关联本机历史。HMAC-only 观测在对应确认关系到达后可关联，原始时间不刷新；legacy_unassigned 不自动升级。传入的 AccountID 必须与该 scope 的已确认关系一致，整个 Home 的 Session/Token 没有账号字段。

used_percent 在两种数据库中统一保存到小数点后 6 位，MySQL 使用 DECIMAL(9,6)，SQLite 入库前同样规范化；它仍表达来源 used 语义，不是多机合计。其他精确 Token/微美元整数不舍弃精度。

## 生命周期 TPS capsule

Codex light_index 快照可选 throughput version 1 / basis closed_turn_lifetime_output。整体输出与活跃并集来自完整生命周期；最近最多 50 轮只供展示，不决定整体均值。只传哈希轮次键，不传 raw Turn ID/offset/generation/内容。输出不能大于本来源安全贡献输出之和，最多 50,000 轮，历史裁剪仅返回 history_filtered 未知状态。TPS-only 变化产生新 revision 与持久批次；tombstone 不带指标。

严格验证 nullable/零、有限原因、预算；未来 capsule version 426。保存在既有 source/canonical payload，中心复用 Go 计算及仲裁。先升级 Server 后升级 App，旧 Server 未知字段 400 会暂停并保留队列；旧客户端无 capsule 显示未上报。

## 生命周期缓存输入 capsule

Codex light_index 可选 cache_usage version=1 / basis=lifetime_cached_input，仅含整段 input_tokens/cached_input_tokens 的 nullable 十进制计数和有限缺失原因。已知计数与全部安全贡献对账；历史起点非零仅返回 history_filtered，不附范围外总量。无活动统计返回 rollup_missing。缓存大于输入保留计数，由中心显示不可用，不破坏其他事实。

capsule-only 变化产生持久新 revision，重启续传相同正文；metadata fence 和 tombstone 均去掉指标。未知版本 426，未知字段 400，旧 Server 拒绝时队列保留。先升级中心，再升级 App；旧 App 未上报保持未知。参见 [设计](../../../../docs/design/details/multi-machine-reporting/cache-hit-rate.md)。

## 大快照分片与全量补传（TOO-523）

快照在保留全局 Contribution/Invocation ID 后拆分，所有片段使用相同来源、revision、采集时间与 capsule。`chunk` 携带从 0 开始的 index、count、完整 SHA-256、完整贡献/调用计数。Helper 按最多 1,000 条事实切片，原子预留整个 revision 与全部不可变批次；每个请求仍不超过 8 MiB。只有全部片段确认后才推进 acknowledged_revision。

中心按已鉴权设备、来源与 revision 暂存片段；每设备暂存上限为 2,048 片 / 256 MiB，单快照 64 MiB。重复 batch 返回原确认；同片段不同内容、同版本不同清单返回 409。收齐后持久保存最终批次及后台任务，由中心后台校验相同元数据、完整计数、摘要、稳定 ID 和完整 capsule。后台分批构建不可见版本，最终短事务同时替换来源、投影指针、capsule 与最终 batch receipt；确认后再逐片清理暂存。未收齐、损坏、乱序或进程重启不会暴露半份快照。新 revision 清理旧的未完成片段；过旧 revision 不覆盖当前事实。

最新 quota/Credits 独立于历史游标提取，在队列中优先于历史和 Session；某个 Provider 的导出失败不阻塞其他 Provider、账号事实和状态上报。`sync_state` 仅传有限错误枚举，`sync_checked_at_ms` 保留真实检查时间；采集时间与中心接收时间不被混用，linked_history 仍不是当前额度。

CoreService 新增 `FullSyncReporting(Empty)`，精确握手为 core-rpc-v9。手动全量补传重新导出当前已保存起点内的索引事实，清除本机去重摘要与导出游标，保留 revision、稳定事实 ID 和所有旧待传正文；不清空中心、不重扫 JSONL、不扩大范围。任务开始时间、排入快照数、确认批次数及 running/completed 持久保存在私有 reporting.db；关闭同步或退出 App 暂停，下次启用/启动续传。连续重复点击返回同一运行任务。状态中的 full_sync_state 供中心只读展示，无远程触发 API。

先升级中心再升级 App。中心仍接收不带分片/同步扩展的 v1 旧批次；旧中心对未知字段返回 400 时，新 App 暂停并保留队列，不截断事实。中心结构 v3 的新增表与已确认 v1/v2 自动升级步骤随 Server 交付；生产升级与真实 MySQL 验证另行执行。

## TOO-524 调用字段退出业务上报

新Helper导出与新队列不包含Invocation。中心不写调用表、不参与调用仲裁与统计；既有历史表保留，原生工具/技能功能保留。v1 Invocation与分片计数仍保留供升级前不可变待传队列、旧客户端摘要校验和重放；不能原位删掉旧正文中的字段。旧来源payload保留重放所需的原内容，canonical投影移除调用。三机需分别升级Helper，中心上线本身不能证明所有发送方已停止新调用导出。参见 [中心优化设计](../../../../docs/design/details/multi-machine-reporting/center-overview.md)。

## DSH

Provider 白名单新增 `dsh`，Session SourceKind 为 `dsh_local`；DeviceStatus 每批最多四个独立客户端。DSH 本机 Session ID 已由源 header ID 派生 hash，Home 继续使用安装级 HMAC。Contribution 输入包含未缓存、缓存读和缓存写，reasoning 为输出子集；采用 `event_cost`，USD 成本与 `:peak` / `:off_peak` 历史版本一同上报，中心不按当前价格重算。

`dsh_local` 也可携带现有 cache_usage/throughput v1 安全胶囊，生命周期基准与历史裁剪边界不变。无可验证官方额度或账户时不生成相关观测，不导出工具调用。Server 应先于 App 升级；旧中心拒绝 DSH 时保留不可变队列，不能当成成功确认。详见 [DSH 设计](../../../../docs/design/details/providers/dsh.md)。


## TOO-582 后台发布与实时额度隔离

所有新 Helper Session 超过 1,000 条事实就拆片；既有未分片批次与旧分片正文、ID、revision 不改写。中心单 Session 纯快照批次在达到 1,000 条事实、带 chunk 或将替换已有大投影时走持久后台发布；多 Session/混合事实的旧 v1 批次保持原子接收契约。

最终片保存并创建任务的事务不创建 receipt。处理中返回 HTTP 503 / `X-Pulse-Publication: pending` / `Retry-After: 5`；完整校验失败返回相同 503，header 为 `failed`。原始 batch ID 重试，在成功发布后返回原 receipt；不同语义正文仍为 409。旧客户端把 503 当可重试传输失败，不会误确认或丢弃队列。新 Helper 分别显示 processing/publication_failed，不能把已暂存、后台处理中或队列大小当成发布完成。

持久任务按已鉴权设备与原始 batch ID 去重。后台单 worker、四分钟总预算、五分钟租约与最终 token 核对；payload 每片 256 KiB BLOB，usage 每批 250 行，各数据库步骤有五秒 deadline。中断后按内容键幂等重建；短发布事务校验全部来源修订和 Session 元数据未变，变化则重算，不让旧计算覆盖新事实。现有多机去重、完整/部分保护、价格证据与 correction fence 复用同一仲裁函数。

schema v6 只追加任务、usage 版本、发布指针、payload 分段及引用表。旧内联来源/canonical 与旧 usage 保留并兼容查询；新查询只读取发布指针选定版本。后台只回收无指针引用的派生版本，payload 至少保留一小时且确认无引用；有处理租约时不回收构建数据。已确认分片逐片清理，未确认任务的分片不会因新 revision 到达而被删。

Helper schema v4 追加每批重试时间/有限状态。先提取并发送当前 quota/Credits，再导出账号用量、历史和 Session；Session 传输失败、处理中或永久校验失败仅推迟该批次，不阻塞其他批次。当前事实保留独立 64 批/16 MiB 容量，普通新队列保留 1,984 批/240 MiB 上限。升级前已满的 2,048 批/256 MiB 旧队列保留，仍可使用当前事实的独立 reserve，因此兼容期总上限可达 2,112 批/272 MiB。quota 不额外触发来源刷新，旧账号事实不改绑。

部署先升级中心再升级 Helper；迁移、接收确认、后台发布、统计与真实额度更新分别验收。完整补传仅在所有不可变批次获得最终确认后完成。

## 计费 Credits 余额扩展（TOO-702）

鉴权 `GET /api/v1/sync` 返回 `paid_credits: true` 表示支持本扩展；缺失/false 时 Helper 不发送新字段，不能因为升级 Helper 破坏旧中心。可选 `Batch.paid_credits` 每批最多 100 条，与 Reset Credits 的 `credits` 独立。每条包含稳定 `id`、`provider=codex`、已确认的 `account_id`、非 default 的 `local_scope` 和 `snapshot`。

snapshot 包含 `limitId`、`state=known|unavailable|invalid`、可空十进制字符串 `balance`、可空 `hasCredits` / `unlimited`、原始 UTC 毫秒 `observedAtMs`。已知余额最多 30 位整数、18 位小数，规范化尾零；0 与缺失不同。未知/非法状态不携带数值或布尔值。账号必须匹配同 collector 的已确认关系；相同事实 ID 内容不能改变，receipt 重放不刷新观测或接收时间。导出最近 30 天每日每 bucket/状态最后观测，独立于 Session cursor，超预算明确失败。

中心按账号/bucket 合并原观测，不相加设备余额。同时间冲突保留未知。没有实际扣费事件，不新增消耗数字或美元换算；`estimatedUsageCreditsMicros` 不进入实际消耗合同。

## Antigravity (AGY)

Provider 白名单新增 `agy`，Session SourceKind 为 `agy_local`，配额来源新增 `agy_ls_rpc`；DeviceStatus 每批最多五个独立客户端。

- AGY Contribution 沿用 Uncached Input 语义映射：`input_tokens = uncached_input + cache_read`、`cached_tokens = cache_read`、`output_tokens = outputTokens`、`reasoning_tokens = thinkingOutputTokens`（输出子集，不重复计费）、`total_tokens = uncached_input + cache_read + outputTokens`；采用 `event_cost`，携带版本化公价估算微美元与费用版本（Helium 使用 `agy-api-2026-12-20`，既有价目保留 `agy-api-2026-11-25` 及适用的阶段后缀），未知模型保持 `unpriced`。不导出工具/技能调用。
- `agy_local` 支持 `cache_usage` 与 `throughput` v1 安全胶囊（`duration_source` 允许 `step_metadata`），生命周期基准与 `history_filtered` 边界与 Codex / DSH 一致。
- AGY 配额按 `agy.gemini`、`agy.argon`、`agy.carbon`、`agy.claude_gpt`（未知池 `agy.pool.<slug>`）× `primary` / `secondary` 上报多配额池观测；账号使用 64 位 SHA-256 `account_scope` 摘要与标准化非敏感 `plan`，严禁携带邮箱原文、CSRF Token、完整路径或任何对话正文/思考过程。多机观测按账号/设备/窗口保留，不在中心相加百分比。
- 鉴权 `GET /api/v1/sync` 返回 `multi_provider_account_usage: true` 表示中心支持多 Provider（含 `agy`）与多窗口时长的 `Batch.account_usage`。缺失/false 时 Helper 不发送非 Codex 账号周期用量，避免升级 Helper 破坏旧中心。`AccountTokenFact.reasoning_tokens` 可空，与 AGY `Contribution.reasoning_tokens` 保持一致以复现相同 `ContributionID`；AGY 口径校验 `total_tokens = input_tokens + output_tokens`。
- AGY 被用户显式禁用（`provider_disabled`）时仅上报 `status="disabled"`，不将设备多机同步状态降级为 `partial` 错误。Server 应先于 App 升级；旧中心拒绝 AGY 时保留不可变队列，不能误当确认。

消费范围允许在同一 `source_epoch` 下拆成多个不连续区间。跨身份边界的首笔增量在其消费时刻留下缺口，不属于任一完整事实集合；不能合并跨缺口的配对区间。每段继续独立核对完整事实数量和 digest，沿用现有能力与版本。

TOO-769 调整：容量算法和结果仅在中心，Core 不增加预测 RPC。`capacity_evidence_v1` 的可选 `models` 仅适用于 `provider=agy,pool_id=agy.account`，最多64个当前模型，每个包含 `id`、`name` 以及最多256个 `observations`（`at_ms`、可空 `used_percent`、`reset_ms`）。可选 `aliases` 最多16项，仅用于来源明确提供的别名到当前model ID映射；不同型号不能重复占用同一别名。可选 `pool_id` / `pool_name` / `pool_basis=official_group_description`、`pool_members`（最多128项）和 `windows`（最多2项）仅用于官方成员声明及档位映射。共享组ID以 `agy.group:` 开头，不同池不能声明同一成员；窗口只接受 primary/300 和 secondary/10080，每个最多256个观测，缺少reset保留0。重复窗口、猜测分组依据及冲突成员拒绝。

这些是夹读确认后的结构化事实，不含原始响应或凭据；来源没有明确声明时不推断共享关系。中心只在已核对的账号/Home/规则完整范围内使用观测训练；示例预算假设在中心定义，不作为来源额度事实、已消费金额或实测样本上传。未提供明确时长时不得推断 5h/周窗。旧证明可省略 models；旧能力协商与 outbox 继续兼容。

真实数据复查补充：`account_usage_windows_v2` 同步最多28天、每个逻辑窗口最近4个仲裁后实际周期的消费事实（包括已结束周期），保留原稳定事实ID及账号绑定范围；旧周窗队列不重写。容量完整范围与这些保留周期对齐，规则变化仍切断范围。AGY可以单独上报 `(t,t]` / 0 facts 的当前目录；它不提供消费训练覆盖，中心按独立目录读取并排除其训练预算。目录和实际消费必须来自同设备/Home/规则。

## OpenCode 2 汇总

`opencode / opencode_local` 使用既有 Session 和 Contribution。后台 Session 使用脱敏标识及空标题，`project_id` 为 `unknown`。模型可使用 `provider / namespace/model`；发现文件路径或 URL 时，采集端保留用量并将模型归为未知，中心拒绝携带这种模型值的批次。输入包含缓存读写，输出包含推理，总量为输入加输出。已知 Token 的价格字段保留空值和 `unpriced`。未确认计数保留 NULL。该来源只提供用量和设备采集状态，中心继续按来源修订与 canonical 仲裁发布。采集端读取 `GET /api/v1/sync` 的 `opencode_summary_v1` 后发送此来源。

### 子代理继承用量更正

中心通过 `codex_owned_usage_v1` 声明支持此修订。新 Helper 在与旧计量结果不同的贡献中发送 `codex_ownership`，包含原始分项、原序号及判定依据。完全继承的贡献保留原 ID 和零用量。原有含推理输出的身份重建规则继续生效。两个采集器、旧报文和已确认批次重放均沿用同一事实身份。

`matched_parent_prefix` 表示子会话开头的累计与单次计数均匹配已登记父日志中分叉前的观察。`matched_parent_balance` 表示首次请求之前的累计余额能在父日志回查。`first_request_only` 表示只能确定源记录给出的单次消费，首条累计余额的归属未知。中心在同一发布事务内保留旧累计、推理修订后累计、最终自身消费和依据，原有账号与容量引用保持可查。

### 同一会话的 rollout 分页修订

中心以 `codex_rollout_pages_v1` 声明支持同会话的分页修订。Helper 对 `history_base` 指定的前序有效前缀接续计算。若旧版单页计数与接续增量不同，贡献使用 `codex_ownership.basis=matched_rollout_page`，保留旧计数、原事件时间和原贡献 ID。此依据可用于主会话。缺页期间的未知余额不构成修订依据。已确认历史继续按七日保护、来源仲裁和账号事实审计处理，较短的旧版快照不能覆盖已恢复的前页。预演及对账步骤见[同会话分页用量修订](../../../../docs/test/codex-rollout-pages.md)。
