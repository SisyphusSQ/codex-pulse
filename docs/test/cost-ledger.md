# Pricing、Turn Cost 与 Daily Rollup 验证 Runbook

## 当前验证结果

- 记录时间：2026-07-14 CST
- 对应 Issue：TOO-255
- 当前结论：`PASS`；implementation review 的 2 High + 1 Medium 已按 TDD 修复并由原 subagent 复审清零；CHANGELOG 与 data-model 已同步，focused/count=20、Pure Go race/coverage、全仓 test/vet/race、harness/project/version/diff 和完整 `make verify` 全部通过；不同 subagent final scope review `blocking_findings=0`；PR #16 已合并为 `7c464af`，main post-merge verify 与 Linear Done 已完成。
- Actions：`actions_disabled_by_user`，本 runbook 不启用、查询、触发或等待 GitHub Actions。
- Release：不适用；普通 Execution Issue 不创建 tag、release 或签名产物。

### 2026-07-22 原生轻量索引 follow-up

- 当前未提交 follow-up 结果：`PASS`。light parser v2、Schema v17、追加式 pricing catalog、轻量 UsageCost 聚合、generated Go/Swift contract 与原生按模型统计已完成；focused tests、`go test ./... -count=1`、完整 `make verify` 和真实 Home live gate 均通过。
- 真实 live 输出只保留 `usage_models=5`、`usage_cost=known` 等脱敏状态；SQLite 只读聚合为 Schema v17、`quick_check=ok`、pricing version `2`。同一 development App 常驻后，当前 `933/933` 条 scan 全部升级到 parser v2、active/complete。不记录真实路径、会话名称、原始 JSONL/payload 或日志。
- 完整 `make verify` 的 empty Home smoke 返回 `usage_models=0 usage_cost=unknown`；unit/contract/CI smoke 不依赖真实用户数据。

## 目标

- 证明内置 price catalog 是有来源、带日期、不可变、exact-only 的整数快照。
- 证明 final turn usage 可以得到可手算的 API 等价微美元成本；provisional、unknown、缺失 token 和缺失价格不会伪装为零。
- 证明 session、global day、project day、model day 使用同一 generation 严格对账。
- 证明 IANA timezone、DST、nullable token、partial priced subtotal、同名 project 与安全 attribution 语义稳定。
- 证明 rebuild 的 replay、故障、取消、overflow 和重启不会暴露半成品或覆盖旧 active generation。
- 证明生产成本路径使用 GORM-first Pure Go SQLite，不依赖 `gorm.io/driver/sqlite` 或 `github.com/mattn/go-sqlite3`。

## 副作用与输出位置

- Go tests 只在 `testing.T.TempDir()` 下创建 synthetic SQLite、WAL/SHM 与 migration backup，正常结束由测试清理。
- 命令会使用本机 Go/npm/Wails 缓存；`make verify` 可能生成 ignored 的 `frontend/node_modules/`、`frontend/dist/`、`.task/` 和 `bin/`，closeout 只清理本轮产物。
- 确定性 gate 不读取真实 Codex Home、真实应用数据库、真实项目路径内容或凭据，也不联网抓取价格；2026-07-22 本机 live gate 经用户明确授权复用既有私有 runtime 和真实 Codex Home，仅写正常派生索引/housekeeping，并只提交脱敏聚合。

## 价格快照与免责声明

内置价格历史包含不可变的 `openai-api-2026-07-14`（`effective_from_ms=0`）、`openai-api-2026-07-22`（自 `2026-03-17T00:00:00Z` 生效）、`openai-api-2026-07-29`（自 `2026-07-29T00:00:00+08:00` 生效）与 `openai-api-2026-07-31`（自本次官方页面验证时间 `2026-07-31T10:20:48+08:00` 生效）；币种 `USD`，价格单位 `microUSD / 1,000,000 tokens`。第二个版本增补 `gpt-5.4-mini`，第三个版本不改费率，只把完整当前目录固定到通用官方价格页来源，第四个版本只下调 `gpt-5.6-terra` 与 `gpt-5.6-luna`；运行时按时间顺序安装本地快照，不联网抓价，也不修改旧版本。

| exact model key | input | cached input | output | 官方证据 |
| --- | ---: | ---: | ---: | --- |
| `gpt-5-codex` | 1,250,000 | 125,000 | 10,000,000 | [GPT-5 Codex](https://developers.openai.com/api/docs/models/gpt-5-codex) |
| `gpt-5.1-codex` | 1,250,000 | 125,000 | 10,000,000 | [GPT-5.1 Codex](https://developers.openai.com/api/docs/models/gpt-5.1-codex) |
| `gpt-5.1-codex-max` | 1,250,000 | 125,000 | 10,000,000 | [GPT-5.1 Codex Max](https://developers.openai.com/api/docs/models/gpt-5.1-codex-max) |
| `gpt-5.2-codex` | 1,750,000 | 175,000 | 14,000,000 | [GPT-5.2 Codex](https://developers.openai.com/api/docs/models/gpt-5.2-codex) |
| `gpt-5.3-codex` | 1,750,000 | 175,000 | 14,000,000 | [GPT-5.3 Codex](https://developers.openai.com/api/docs/models/gpt-5.3-codex) |
| `gpt-5.4` | 2,500,000 | 250,000 | 15,000,000 | [GPT-5.4](https://developers.openai.com/api/docs/models/gpt-5.4) |
| `gpt-5.4-mini` | 750,000 | 75,000 | 4,500,000 | [GPT-5.4 mini](https://developers.openai.com/api/docs/models/gpt-5.4-mini) |
| `gpt-5.5` | 5,000,000 | 500,000 | 30,000,000 | [GPT-5.5](https://developers.openai.com/api/docs/models/gpt-5.5) |
| `gpt-5.6` / `gpt-5.6-sol` | 4,000,000 | 400,000 | 20,000,000 | [GPT-5.6 Sol](https://developers.openai.com/api/docs/models/gpt-5.6-sol) |
| `gpt-5.6-terra` | 2,000,000 | 200,000 | 12,000,000 | [GPT-5.6 Terra](https://developers.openai.com/api/docs/models/gpt-5.6-terra) |
| `gpt-5.6-luna` | 200,000 | 20,000 | 1,200,000 | [GPT-5.6 Luna](https://developers.openai.com/api/docs/models/gpt-5.6-luna) |
| `gpt-6-astra` | 10,000,000 | 1,000,000 | 50,000,000 | [GPT-6 Astra](https://developers.openai.com/api/docs/models/gpt-6-astra) |
| `gpt-6-sol` | 2,000,000 | 200,000 | 10,000,000 | [GPT-6 Sol](https://developers.openai.com/api/docs/models/gpt-6-sol) |
| `gpt-6-luna` | 100,000 | 10,000 | 500,000 | [GPT-6 Luna](https://developers.openai.com/api/docs/models/gpt-6-luna) |
| `gpt-6.1-sol` | 2,000,000 | 100,000 | 10,000,000 | [GPT-6.1 Sol](https://developers.openai.com/api/docs/models/gpt-6.1-sol) |

初始和当前目录 source URL 为 [OpenAI API Pricing](https://developers.openai.com/api/docs/pricing)，`2026-07-22` 增补版本对 `gpt-5.4-mini` 保留其官方 model page 来源。`gpt-5.2-codex-max`、`gpt-5.3-codex-spark`、Pro、日期 snapshot 和其它未逐项确认的 key 保持 `unpriced/model_not_listed`；不借 prefix/default 或相似名字猜价。长上下文、regional、cache-write、Batch/Flex/Fast mode 倍率不在当前 JSONL 事实 contract 中，也不参与估算。

`PricingCatalogCurrent` 只读查询与历史 `UsageCost` pricing evidence 分离，返回当前 exact-only 完整目录、基础计价口径、单位和来源。原生“额度与用量”页在无用量时仍默认显示四列价格表，只展示 `gpt-5.6` 及后续有效模型，不在模型用量行重复价格；`gpt-5` 至 `gpt-5.5` 家族（含 `gpt-5.4-mini`）不展示，无后缀 `gpt-5.6` 作为 `gpt-5.6-sol` 的官方 alias 也为避免重复而隐藏，但这些 exact 规则继续保留在 catalog 中供历史成本折算；带 `luna` / `sol` / `terra` 后缀的 `gpt-5.6` 模型正常展示。unknown 保持“暂无”，真实零仍是 `$0.00`。这组数值仅用于 API 等价折算，不代表 Codex 订阅账单。

所有金额只是公开 API 单价下的本地等价估算，不代表 OpenAI/Codex 实际账单、订阅配额或应付款。

### 2026-09-05 Astra 与 Sol 价格更新（TOO-419）

- `openai-api-2026-09-03` 只新增 `gpt-6-astra`，继承 7 月 31 日的完整费率。以 [Astra 发布说明](https://openai.com/index/gpt-6-astra/) 的发布日按 UTC 日界 `2026-09-03T00:00:00Z` 生效；这是本地基础估算的日粒度边界，不声称 API 精确开放时刻。
- `openai-api-2026-09-05` 在本次官方核验时刻 `2026-09-05T02:06:34Z` 生效，将 Sol 与官方 `gpt-5.6` alias 同步下调为 `$4 / $0.4 / $20`。未知的历史促销起点不回填。官方说明促销至少持续到 2026-11-21，不能据此自动猜测结束后的价格。
- 两版 `verified_at_ms` 均为 `1788573994000`，source URL 使用通用官方价格页；旧四版及已发生的历史价格保持不变。当前共六版 catalog。
- 轻量成本查询按每个 timed delta 的时间选择已安装目录；因此升级后已有 Astra 用量可直接从 unknown 变为有价，不改 token/checkpoint，不需要重扫 JSONL。模型展示名为 `GPT-6 Astra`，价目表沿用现有动态可见性规则。
- `max` 与 `ultra` 为可保存及恢复的 reasoning effort；其它未知值仍映射 `custom`。不升级 parser version 触发历史全量重扫；过去已存为 `custom` 的档位不追溯改写。
- 继续只估算 Standard 短上下文基础 input/cached/output（reasoning 使用 output 单价）；长上下文、cache-write、regional 和其它服务层级均不扩展。
- 新回归：`TestAstraCatalogUpgradePricesExistingTokensWithoutRescan` 证明已有 1M input、200k cached、100k output、50k reasoning 从无价变为 `$15.70`，Session 与模型成本一致且 checkpoint 不变；生效前 1ms、exact 边界、Sol alias 与未知近似 key 单独覆盖。

### TOO-419 真实 Home 验收结果

2026-09-05 定向 Go 回归与完整 `make verify` 均通过，覆盖全仓 Go race/vet、Proto 一致性、Swift client/transport/App tests 与 isolated Home smoke。

2026-09-05 已完成 Codex 定向 Live E2E：显式真实 `CODEX_HOME`、本卡新建 `0700` 私有 runtime；preferences 的 canonical path/device/inode 与 HomeProbe 一致，App/Helper 环境和 Helper 参数读回匹配，鉴权仍走继承 pipe。

- 原生“额度与用量”页可见 Astra `$10 / $1 / $50`、Sol `$4 / $0.4 / $20` 与当前 `openai-api-2026-09-05` 快照；真实 Astra 模型展示名正确、Token 为正且费用可计算。
- 等价 Codex 定向 `--ui-smoke --skip-cursor-provider-smoke --skip-live-lifecycle` 通过：`primary_pages=loaded`、`usage_models=3`、`usage_model_reconciled=7`、`usage_cost=known`、`project_detail_cost=known`、`details_read=3`、`unavailable=none`、`ui_pages=10`、`shutdown=clean`。
- Go typed repository 在 App 退出后回读其派生库：物理 Home 身份匹配，三条 Astra/Sol exact 价格匹配，真实 Astra 用量为正且估算成本为已知正数。App/Helper 退出且 UDS 清理。
- Cursor/Grok 的真实数据与 Dashboard 不在本卡验收范围；用独立空目录隔离。系统睡眠/唤醒 lifecycle、远端 CI、合并、正式签名/公证与发版未执行。这里只保存脱敏结论，原始证据在 ignored `.artifacts/too-419/`。

### 2026-09-23 TOO-467 跨客户端参考价格

Codex 追加不可变完整目录 `openai-api-2026-09-22`：以 GPT-6 Sol/Luna 发布日的 UTC 日界 `2026-09-22T00:00:00Z` 为本地估算生效边界，`2026-09-23T00:31:48Z` 核验 [OpenAI API Pricing](https://developers.openai.com/api/docs/pricing) 与 [API Changelog](https://developers.openai.com/api/docs/changelog)。发布日只提供日粒度边界，不代表精确开放时刻。Standard 短上下文每百万 token 的 input/cached/output：`gpt-6-sol` 为 `$2/$0.20/$10`，`gpt-6-luna` 为 `$0.10/$0.01/$0.50`。旧版本与其他模型费率不变；`gpt-6` 和相似后缀仍无价。长上下文、cache-write、区域和 Fast 等不属于现有 Codex 成本契约。

Cursor 当前参考目录 `cursor-docs-2026-09-23` 按 [Cursor Models & Pricing](https://cursor.com/docs/models-and-pricing) 的首页及“显示更多模型”全部可见行核对，补 Grok 4.7 四档、Claude Fable 5.1、Claude Opus 5.5 与其 [Fast mode](https://cursor.com/docs/models/claude-opus-5-5)、Gemini 3.8 Flash、Muse Spark 1.3，以及折叠列表的 Claude/Gemini/GPT/GLM/Kimi 型号；修正 Grok 4.5 Fast 的 output 为 `$18`、GPT-5.6 Sol 为 `$4/$5/$0.4/$20`（input/cache write/cache read/output）。旧版 `cursor-docs-2026-08-16` 费率用于核验时刻之前的已有型号事件；Grok 4.7 自公开发布日 UTC 日界可匹配，其他新列出的型号从本次核验时刻才估算，不猜测更早价格。价目表的 `-` cache write 是未知，不是零。Cursor Grok 4.7 的 500k 档按单条 Dashboard 事件的 prompt token 总量是否超过 256k 判定，Fast 档要求 model key 明确标识；Auto、区域加价、Cursor Token Rate 和订阅用量池仍按原有边界单独处理。

Grok 当前参考目录 `xai-docs-2026-09-23` 对照 [xAI Pricing](https://docs.x.ai/developers/pricing)，列出 Grok 4.7、Grok Build 0.1、现行 Grok 4.6/4.5/4.3/4.20 的短档与 `≥200k` 长档，并列出仅在 Grok Build 与 Cursor 可用的 Grok 4.7 Fast。长档行只用于展示；Grok Build 的 `modelUsage` 是聚合 token，无法证明每次 prompt 的档位，聚合 input 达到 200k 时保持 estimated unknown。Fast 只在事件明确给出 Fast model key 时估算，动态 `grok-build` 别名不猜底层费率。完整 `costUsdTicks` 仍作为 reported cost 独立呈现。按 [xAI 旧型号迁移说明](https://docs.x.ai/developers/migration/may-15-retirement)，旧 `grok-code-fast-1` 与 `grok-4-0709` 别名重定向后不继续套用其原价。

本次开发期聚焦验证覆盖现价、历史价、精确键、边界及已有 Codex token 升级补算；完整 `make verify`、真实 Home UI 验收、CI、签名与发布未在本条记录中宣称完成。

### 2026-09-30 TOO-471 GPT-6.1 Sol 适配

追加第八版不可变目录 `openai-api-2026-09-29`，新增 `gpt-6.1-sol` 的 Standard 基础文本 `$2/$0.10/$10`（input/cached/output，每百万 Token）。生效边界为 [官方发布日](https://deploymentsafety.openai.com/gpt-6-1-sol/respecting-auto-review) UTC 日界 `2026-09-29T00:00:00Z`（`1790640000000`），只提供日粒度本地估算；核验时刻为 `2026-09-30T06:40:21+08:00`（`2026-09-29T22:40:21Z`，`1790721621000`）。价格证据见 [官方模型页](https://developers.openai.com/api/docs/models/gpt-6.1-sol)，目录来源继续使用通用官方价格页。旧七版、旧型号费率和 metadata 保持不变；无后缀 `gpt-6.1` 与未核实 snapshot 继续无价。

按本卡用户 review 补充，当前 Codex 参考价表隐藏 GPT-5.3 至 GPT-5.5 家族（含 5.4 mini），只改变展示，历史目录及成本折算继续保留。

2026-09-30 用户在真实 Home development App 中确认新模型价格、用量展示及旧型号隐藏符合预期，并明确授权交付当前分支。原生页面读回确认参考价表仅保留七个可见型号，GPT-6.1 Sol 名称、正 Token 与 API 折算成本可见；退出 dev App 后其进程及私有 Socket 已清理。交付收尾按约定未重复执行测试，沿用下列开发期证据。

Go 增补 `GPT-6.1 Sol` 名称，轻量查询从已存模型 key 生成展示名，已有 timed delta 追加目录后可获得费用，不改变 Token/offset/generation/checkpoint，不重扫 JSONL。成本说明的中英文版本明确缓存写入费用未计入；官方缓存写入 `$2.50`、超过 272K 单次输入及 Fast/Batch/Flex/区域差异不在当前估算范围，不用聚合 input 或 context-window 容量推断调用档位。max/ultra 及动态 limitId 沿用现有解析和额度 contract。

聚焦验收入口：`TestGPT61SolCatalogPreservesHistoryAndIndependentCopies`、`TestGPT61SolExactPricingBoundaries`、`TestGPT61SolCatalogUpgradePricesExistingTokensWithoutRescan`、`TestTokenScannerRestoresGPT61SolAndSwitchesModels`、`TestCurrentReturnsGPT61SolStandardPrices` 及 Swift App executable tests。升级 fixture 的 1M input（200k cached）、100k output、50k reasoning 应得到 `$3.12`，Session/项目/模型一致且 checkpoint 不变；生效前 1ms 无价，6 Sol 的 `$0.20` 缓存价格不变。

2026-09-30 开发期验证：pricing/attribution/pricingcatalog 包测试、TokenScanner 聚焦回归及 Store 的 GPT-6/Astra/6.1 价格聚焦测试通过；`swift run --package-path app/macos codex-pulse-app-tests --pricing-only` 通过。Swift App 整套 executable tests 在既有 `testWeeklyOverviewTrendUsesDailyAxisAndRangeCopy` 的日期文案断言失败，未修改的 main 基线测试在同一环境复现，因此不宣称 Swift 整套通过。

Codex 定向真实 Home UI smoke 通过：新建 `0700` 私有 runtime，preferences canonical path/device/inode、App/Helper 的 CODEX_HOME 环境及 Helper 参数匹配，`primary_pages=loaded`、`usage_cost=known`、`project_detail_cost=known`、`unavailable=none`、`ui_pages=11`、`shutdown=clean`。App 退出后只读确认派生库安装八版 catalog，6.1 exact 三类价格正确且已索引真实 6.1 正 Token 用量；鉴权 token 继续走继承 pipe，Socket 清理完成。本次 smoke 的 `codex_account_card=unavailable`，未把它描述为账号卡验收通过；未执行账号切换、系统睡眠/唤醒或 Cursor/Grok 专项验收。真实原始输出不提交，仅在 ignored `.artifacts/too-471/` 保存脱敏摘要。完整长测、CI、正式签名、公证与发布未执行。

## 固定公式与 unknown 语义

```text
numerator = (input_tokens - cached_input_tokens) × input_rate
          + cached_input_tokens × cached_rate
          + output_tokens × output_rate
          + reasoning_tokens × output_rate

estimated_usd_micros = round_half_up(numerator / 1_000_000)
```

所有 component numerator 先精确求和，最后只 round 一次。cached input 是 input 的子集，先从 input 扣除；Turn 级 `cached_input_tokens > input_tokens` 拒绝计算。轻量索引 timed/daily 增量按 input 与 cached 独立高水位计算：累计 checkpoint 仍可合法，但跨日期或 model 分桶后单个增量可能出现 `cached > input`。该分桶费用保持 unknown/not computed，token 与项目行继续返回；不得记为已知 0、clamp 后再计入总额，也不得把整个 Usage/Project/Session 查询变成 unavailable。`pricing.Calculate` 对负数和 `ErrCostOverflow` 仍 fail closed。Codex JSONL 的 reasoning 是独立于 output 的计数，两者使用同一个公开 output rate，不重复包含。

| 场景 | 结果 |
| --- | --- |
| 全部 token 已知且 rate 完整 | `priced`，金额允许真实 `0` |
| 任一 token 为 `NULL` | `unpriced/missing_token` |
| 正 token 类别缺少 rate | `unpriced/missing_price_component` |
| 没有生效 catalog | `unpriced/catalog_not_effective` |
| 版本存在但 exact key 未列出 | `unpriced/model_not_listed` |
| model attribution 缺失/冲突/非法 | `missing_model` / `conflict_model` / `invalid_model` |
| 没有 attribution row | `unpriced/missing_attribution` |
| 轻量索引分桶 `cached_input_tokens > input_tokens`（累计 checkpoint 仍合法） | 该分桶费用 unknown；查询成功返回精确 token；包含它的项目、Session 与页面级汇总费用同样 unknown；合法分桶费用不变 |

rollup 中任一成员缺失某 token component 时，该 component 与 `total_tokens` 为 `NULL`；其他完整 component 仍保持整数和。只要存在 priced turn，金额保存 priced subtotal 并同时返回 unpriced count；完全没有 priced turn 时金额为 `NULL`。

## Synthetic Fixture Matrix

1. 1M input（其中 1M cached）+ 1M output + 1M reasoning 的 `gpt-5.2-codex`，手算结果 `28,175,000 microUSD`。
2. all-zero、missing token、缺失 rate、negative 和 `int64` overflow；合并 numerator 的 half-up 边界。
3. provisional usage 排除；final 的 missing、conflict、invalid、future safe model 分别保留固定 reason。
4. catalog 生效前、v1 边界、v2 边界与只命中 prefix 的 model，证明 `[from,to)` 和 cost exact-only。
5. `Asia/Shanghai` 23:59:59.999/00:00，以及 `America/New_York` DST fall 日界。
6. 同 display name、不同 stable project ID；unknown/conflict/invalid dimension 不合并；typed JSON 不含 synthetic raw cwd/model marker。
7. nullable token、partial subtotal、session/global/project/model turn/priced/unpriced/token/cost 对账。
8. generation 一致 replay、冲突 replay、trigger fault、context cancel、aggregate overflow；精确校验 batch/state `RowsAffected`，并在切换前读回 turn cost 与四类 rollup 重新对账；失败后旧 active 保持且失败 generation 为零行。
9. canonical/alias 与同 stable project identity 的 provenance/display 差异采用确定性的保守 `mixed` 语义，不因合法归因演进中止 rebuild。
10. Store close/reopen 后 active generation、turn cost 和 daily rollup 完整读回。
11. fresh schema、v4→v5、STRICT/FK/partial unique index、SQLite `NULL` 三值逻辑对抗测试与 v1-v5 checksum freeze。

## 验证命令

### 1. Pricing、migration 与 cost focused

```bash
CGO_ENABLED=0 go test ./internal/pricing ./internal/store -count=1
CGO_ENABLED=0 go test ./internal/pricing -count=20
CGO_ENABLED=0 go test ./internal/store \
  -run 'Test.*(Pricing|Cost|Rollup)' -count=20
```

成功判据：catalog、手算、rounding、schema v5、unknown、timezone、rebuild、rollback、restart 和 strict reconciliation 全部稳定通过。

### 2. Race、coverage、Pure Go 与 GORM boundary

```bash
CGO_ENABLED=0 go test -race ./internal/pricing ./internal/store -count=1
CGO_ENABLED=0 go test -cover ./internal/pricing ./internal/store -count=1
if CGO_ENABLED=0 go list -deps ./internal/pricing ./internal/store | \
  rg '^(gorm.io/driver/sqlite|github.com/mattn/go-sqlite3)$'; then
  exit 1
fi
if rg -n '\.(Raw|Exec)\(' internal/pricing \
  --glob '*.go' --glob '!**/*_test.go'; then
  exit 1
fi
if rg -n '\.(Raw|Exec)\(' internal/store \
  --glob 'cost_*.go' --glob '!cost_*_test.go'; then
  exit 1
fi
```

成功判据：race/coverage 退出码为 0；实际编译依赖不含 official driver/mattn；production pricing/cost 文件不使用 GORM `Raw`/`Exec`。DDL/CHECK/index 与 test fault/schema introspection 是隔离例外。

### 3. 全仓本地门禁

```bash
go test ./... -count=1
go vet ./...
go test -race ./...
make verify-architecture
git diff --check
make verify
```

成功判据：所有命令退出码为 0；Wails 链接可出现仓库已记录的 macOS SDK deployment-target warning，但不得有 test/vet/race/gate 失败。Actions 不属于本轮 gate。

## 当前实测证据

| Gate | 当前结果 |
| --- | --- |
| pricing/store focused | PASS：catalog、calculator、schema v5、rebuild/rollup/rollback/restart，以及 safe provenance merge/静默 persistence fault 测试通过 |
| 2026-07-22 light parser / Schema v17 | PASS：模型 checkpoint、跨 batch model 继承、parser bump rebuild、v16→v17 append-only migration 与旧 checksum 冻结通过 |
| 2026-07-22 light Usage cost / model | PASS：cached 子集手算 `$1.29`、unknown/unpriced partial、全局模型排序/对账和 Proto/Swift contract 通过 |
| 2026-07-22 real Home live | PASS：`usage_models=5`、`usage_cost=known`、Schema v17、`quick_check=ok`、当前 `933/933` 条 scan 为 parser v2 active/complete；只保留脱敏计数/状态 |
| SQLite nullable CHECK | PASS：missing component + forged total、complete components + missing total 均被拒绝；同 timezone 第二个 active 被拒绝 |
| production GORM boundary | PASS：`internal/pricing` 与 production `internal/store/cost_*.go` 没有 `Raw`/`Exec` |
| 实际依赖链 | PASS：`CGO_ENABLED=0 go list -deps` 未命中 official driver/mattn |
| count=20 / Pure Go race / coverage | PASS：cost/rollup focused 与 pricing 各 20 次；Pure Go race 通过；pricing 100%、store 80.0% statement coverage |
| full repo test/vet/race | PASS：全仓全部通过；仅出现已登记的 macOS deployment-target linker warning |
| architecture/version/diff | PASS：当时的架构检查、精确 Wails `v3.0.0-alpha2.117`、`findings=[]` 与 diff check 通过 |
| `make verify` | PASS：post-integration 重跑 Go/vet、前端 typecheck/test/build、generated stability、thin arm64/minOS 15、ad-hoc app/ZIP 全部通过 |
| implementation subagent review | PASS：原 2 High + 1 Medium 均 closed，`blocking_findings=0` |
| post-integration / final scope review | PASS：不同 subagent 终审无 finding，`blocking_findings=0`，scope/changelog/version/GORM/隐私边界通过 |
| PR / merge / post-merge | PASS：PR #16 合并为 `7c464af`；main 必要门禁与清理通过，Linear 已读回 Done |

## 失败处理

| 失败 | 停止条件 | 恢复方式 |
| --- | --- | --- |
| catalog/手算不符 | 价格、version/source/date、公式或 rounding 任一不符 | 先核对官方 model page，再增加冻结 fixture；不得用近似模型猜价 |
| unknown 变成零 | unpriced reason 丢失，或无 priced turn 的 subtotal 变为 `0` | 先增加最小 nil/zero fixture，再修 calculator/mapper |
| rollup 漂移 | 任一 session/global/project/model count、token 或 cost 不等于 turn 集合 | 不切换 generation；修 accumulator/reconcile 后重跑步骤 1 |
| 半成品可见 | fault/cancel/overflow 后 active 改变或失败 generation 留行 | 修 transaction/switch 顺序，并重跑 rollback/restart fixture |
| 隐私泄漏 | typed snapshot 出现 synthetic raw cwd/model marker | 停止交付；只消费 safe attribution，重跑 privacy fixture |
| race/dependency/GORM gate | race 非零、实际依赖命中 CGO driver、production cost 出现 `Raw`/`Exec` | 修复后从步骤 2 开始并最终重跑步骤 3 |
| 全仓门禁 | 任一 test/vet/harness/project/version/verify 非零 | 记录最早失败命令与脱敏摘要，修复后从受影响 gate 重跑 |

## 清理与回写

- 只清理本轮产生的 ignored build/package artifacts，不删除仓库外本地归档、已有 `.artifacts/runs/` 或其他未跟踪内容。
- closeout 前把 PENDING 更新为真实结果；未执行的 gate 不得写成 PASS。
- Issue/PR 记录 `actions_disabled_by_user`，普通 Execution Issue 不触发 release。

## GPT-6.1 Terra（TOO-654）

追加第九版不可变目录 `openai-api-2026-10-26`，exact key `gpt-6.1-terra`，Standard 基础文本 input/cached/output 为每百万 Token `$1/$0.05/$5`。发布日来自 [官方 API Changelog](https://developers.openai.com/api/docs/changelog) 的 2026-10-26 条目，`effective_from_ms=1792972800000` 为 UTC 日界，只代表日粒度估算。核对时刻 `1793067098166`，价格来自 [官方模型页](https://developers.openai.com/api/docs/models/gpt-6.1-terra)。旧八版 metadata 与费率不变；未知 suffix、snapshot 和无后缀 `gpt-6.1` 仍无价。

本机维持 Standard 基础文本 API 等价估算，不根据型号或聚合 Token 推断 Fast、长上下文、缓存写入保留时间或订阅扣费。中心公开参考目录单独列出这些已核实条件，缓存写入区分 30 分钟/12 小时；当前目录不重估已接受历史费用。DSH `openai-codex` 按请求时间复用此版本，仍属 DSH，input/cache/output 使用互斥分量，output 已含 reasoning。

回归入口：`go test ./internal/pricing ./internal/attribution ./internal/lightindex ./internal/store ./internal/query/pricingcatalog ./internal/reporting ./internal/dshprovider -run 'GPT61|Terra|Current|TestDSH|TestReportingExport|TestTokenScannerRestores|TestNormalizeModel'`。Terra 升级测试先装旧八版、写入已结构化 Token，再两次安装新目录；验证概览、会话、项目统一从无价变为 `$1.56`，检查点及 Token 不变。样例为 100 万 input（含 20 万 cached）、10 万 output、5 万独立 reasoning。补报测试验证排队旧批次不可变、新 revision 使用相同贡献身份；中心三设备副本与重复批次不重复累计。

本次聚焦入口通过；完整 CI、生产、三台真实设备 E2E 与长期运行不由这些测试证明。相关证据与限制见 [TOO-654 验证记录](too-654-terra-segmented.md)。

## GPT-6.2 Astra 与 Sol（TOO-714）

2026-11-18 在真实 Codex Home 各运行一条 App Server 会话。同一私有 runtime 先用旧 Helper 索引，再启动新 Helper，读回 App 与 Helper 环境、参数和偏好中的 Home 物理身份。核对本地会话、项目、上报导出和临时中心 HTTP 查询。

| 模型 | Token | 升级前 API 等价成本 | 升级后 API 等价成本 |
| --- | ---: | ---: | ---: |
| GPT-6.2 Astra | 32,333 | 未计价 | 203,470 微美元 |
| GPT-6.2 Sol | 37,566 | 未计价 | 47,228 微美元 |
| 项目合计 | 69,899 | 未计价 | 250,698 微美元 |

升级后沿用原代际、扫描位点、贡献 ID 和 Token。临时中心接收已持久化队列中的修订 1 和 2，先得到未计价，再得到已计价。修订 2 按原批次重试的回执相同。第二采集器随后提交未定价的修订 3，中心仍为 2 个会话、69,899 Token、250,698 微美元，无冲突。中心使用环回 SQLite，使用不同但覆盖同一事实的时间范围进行即时阶段对账，避免等待读缓存轮转。

回归入口为根 module 的 `go test ./internal/pricing ./internal/attribution ./internal/query/pricingcatalog ./internal/store ./internal/reporting -run 'GPT6|NormalizeModel|Catalog|Terra|CostRevision'`，与 server module 的 `go test ./internal/service/catalog_srv ./internal/service/reporting_srv ./internal/service/statistics_srv ./internal/http -run 'GPT62|Catalog|Terra|TestNativeCoreReporting|TestMixedSessionCatalog'`。Web 使用 `npm test -- src/pages/Pricing.test.tsx` 和 `npm run build`。原始证据位于忽略目录 `.artifacts/too-714/`。Windows 验证为 Helper 交叉构建，真实桌面验收在 macOS。

## GPT-6.3 Astra（TOO-784）

先使用隔离 Home 运行计价、归因、解析、检查点、轻索引、吞吐、DSH 与上报测试。覆盖生效日两侧、未知变体、切换模型、等待恢复、跨日、分页、分叉及计数器回退。中心覆盖不改价的版本升级、真实冲突、分片原子发布、七日冻结、迟到副本和重试。公开价目核对 12 个美元条件与 2 个购买 Credits 条件。账号预测见[容量验证](quota-capacity.md)。

真实验收必须显式绑定真实 Home，并用权限 0700 的私有运行目录。保存旧版核心数据库的一致性副本，排除正式上报配置和队列。先读旧值，再启动开发版 UI smoke，核对偏好物理身份、App 与 Helper 环境及数据库参数。每次按活动代独立复算，比较会话、同时间范围的项目与用量、上报修订和中心汇总。原始样本、会话标识和运行目录不得提交。

2026-12-12 本机复验选取同一条 6.3 → 6.2 → 6.3 混合会话，含 5 次请求。6.3 的 145,929 输入中有 61,312 缓存读取，输出 20，按模型汇总后四舍五入，新增 `(145929 - 61312) × 8 + 61312 × 0.40 + 20 × 40 ≈ 702261` 微美元。

| 比较范围 | Token | 旧版微美元 | 升级后微美元 |
| --- | ---: | ---: | ---: |
| 选定会话 | 188,167 | 337,904 | 1,040,165 |
| 同期项目，含并行消费 | 1,075,576 | 337,904 | 1,518,509 |

活动代、耐久偏移和贡献 ID 一致。原生 UI smoke 渲染 10 页并正常退出。隔离 SQLite 中心经本机 HTTP 收到选定会话的两个修订，未计价贡献由 4 降到 0。重复批次回执相同，另一采集端迟到的旧口径副本未覆盖已知成本。样本队列确认到修订 2，无待发批次。该证据只覆盖选定会话，未执行生产同步。

真实请求包含默认档、请求 Fast、Persistent 与换模。日志确认 `persistent`，未提供可靠速度档位。未验证实际 Fast 扣费、非零缓存写入、音视频及多小时连续运行。Windows Helper 交叉构建不代表 Windows 原生验收。
