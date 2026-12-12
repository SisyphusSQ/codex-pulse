# 模型价目、用量成本与账号订阅

## 目标与范围

在现有中心增加独立价目表，账号内额度/节奏与全局用量/成本分别呈现；按已选方案1，账号为独立入口，用量集中为概览/模型/采集来源。覆盖 Codex/ChatGPT、Cursor、Grok；复用现有 Go 成本计算、历史价格证据、事实去重与账号仲裁。

- 价目表含模型价格和订阅与额度两个页签。公开目录覆盖可获得模型，不使用 Mac 当前展示隐藏规则；实际观测但无费率的模型显示未知。模型、计费平台、模式、单位、价格版本、来源和核对时间分别保留。
- 官方当前参考价与本机历史目录分别展示；当前价格不改写历史消耗。多模态保留其单位。金额显示两位，极小正费率显示阈值；底层精度不变。
- 用量页复用中心时间/来源/模型筛选，展示输入、缓存、缓存写入、输出、reasoning、总量、API 等价估算与上报费用；模型趋势使用真实日/模型数据，不比例分摊。Codex/其他 Provider 费用名称与 Mac 一致；unknown/partial/zero 保留。
- 账号列表和详情左右分屏。各实际额度窗口摘要同时可见；选中窗口节奏在 Credits 长明细之前；库存、到期与 reset 分开，原始证据收进详情。
- 中心管理员可为已确认账号维护备注、手动套餐、每月续费日或会员到期日、IANA 时区。Web 统一维护，不回写 Mac。手动值独立存储，不被设备上报覆盖；同邮箱不合并。
- 月续费日 1–31，短月按月末，经过日期后滚动下月；完整到期日保留过期状态。日期由 Go 计算，不把 quota reset 或 Credits expiry 转成会员日期。

## 实现边界与失败语义

新增 catalog 只读域、subscription 设置域，遵守 Starter controller/service/repository/DO/DTO/VO。所有接口要求 admin；写接口复用 Cookie、精确 Origin 与 CSRF，严格字段白名单与乐观修订控制。不存在账号返回 404，非法字段返回 400，修订冲突返回 409，未读取成功不得提交默认覆盖。

订阅设置新增单独表，MySQL 为目标、SQLite 为开发数据库；DDL 双 dialect 同步。2026-10-02 TOO-513 当时显式升级、校验旧版本摘要并保留原数据，HTTP 启动只检查、不代替该次升级。现行结构版本与启动迁移见 [结构说明](../../../../server/docs/sqls/schema/README.md)。目录作为可审核的版本化公开数据随代码交付，不在页面访问时抓取网页或使用 Agent 凭据。

统计继续按中心已接受事实复用整数定价：Codex 缓存是 input 子集、reasoning 是独立 output 类计数；Cursor cache read/write 独立，reported charge 中的费用不重复相加；Grok reported/estimated 分开。本机历史价格/费率仍为统计依据，不从当前价目重估旧记录。独立模型用量页不继承账号选择；无可靠关联的 Home 历史只属于全局/来源用量。

## 排除范围

三台 Mac 订阅日期双向同步、自动扣款或续费、Agent 登录与秘密托管、原始 JSONL/正文同步、修改本机采集生命周期、生产部署与正式发版。App 退出停止采集和上报，重开增量补采及续传。

## 开发完成与验证

- 管理员能读取三个平台价目，公开与历史目录及未知模型可区别，Token 与金额显示沿用 Mac。
- SQLite 设置保存/重启可读、同邮箱账号独立、清除与修订冲突正确；每月 31 日短月、今天、过期与时区计算与 Mac 规则一致。
- 新路由匿名/collector 拒绝，写入缺失 CSRF、非法账户与非法日期拒绝；设备上报不覆盖设置。
- 用量真实 API、模型日趋势与成本分类、未知与已知小计、价目跳转可操作；账号节奏主信息在明细之前，桌面和 390px 窄屏可用。
- 聚焦 Go/HTTP/Web 行为验证、类型检查、AntD lint、构建；本地 loopback 独立 SQLite 浏览器读回。原始证据位于忽略的 `.artifacts/multi-machine/catalog-usage/`。
- 同步 Server API、SQL、Web README、设计索引和 runbook。正式 MySQL/三机/生产验收由 TOO-477 等既有 Master 承接，本执行不将它们报为通过。

## 已批准设计中的模型缓存指标（2026-10-03）

正式模型分析增加统计范围和各模型的 `cache_hit_rate`，由 `statistics/usage` 返回 `basis=range_cached_input`，与会话的 `lifetime_cached_input` 明确区分。Codex 的全部已接受日桶都具有已知输入/缓存计数时，使用相同的缓存输入÷全部输入、basis points四舍五入口径；任一计数缺失、缓存大于输入或输入为零时不拿已知小计生成比率。跨会话累计使用大整数，不受int64或浏览器整数精度限制。当前其他平台及混合平台保持未知原因，不套用Codex的输入语义。

这只是只读查询的附加字段，不改变上报、表结构、历史成本、原生会话缓存指标或认证权限。旧中心缺少字段时Web保持未知，不在浏览器计算比率。


## TOO-523：模型按发布时间倒序（2026-10-03）

价目表默认全部目录按已确认的模型发布时间从新到旧显示，替换近期已使用优先和名称排序；保留近30天已使用筛选、平台/搜索/版本/单位和历史价格。常驻日期，发布来源可展开。Server 将官方 release notes/公告的日期作为独立内嵌元数据，所有计费条件共享对应型号的发布日；日期未知置后，不使用价格生效边界、核对日或型号序号推断。无数据库、原生计价算法或上报契约修改，不重估历史成本。

V0.15.1 正式订阅页复用批准的购买页层级：Codex、Cursor、Grok 平台标签，个人、团队与企业、地区与其他渠道分组，套餐卡内选择档位。价格、币种、账期、地区、额度说明、reset 和核对日期始终读取中心目录；样稿的示例在用标记和模拟价格不进入正式页面。年付只展示目录已有折算，未知保持未公开；SuperGrok Plus 保留其他来源，印度 Start 保留 INR/地区条件。模型价格主标签与账号额度入口保留。


## TOO-534：DSH 内的 Codex 模型

DSH 的 `openai-codex` 模型继续属于 DSH 客户端。中心价目表增加该路由适用的 OpenAI Standard 基础文本参考快照及历史价格版本，默认参考视图和历史视图均能查阅；已观测且已有参考证据的型号不再标成参考价未知。用量入口、模型/设备筛选与历史深链仍使用 `provider=dsh`。

实际费用由 Mac Helper 按请求时间和 DSH 互斥 Token 分量计算，上报 event_cost 与原 OpenAI 版本；中心保留上报结果，不套 DeepSeek 峰谷规则或用当前目录重算。旧已索引事实重新导出后按同一贡献身份的更高 revision 补齐费用，多机 unknown → known 副本不重复计数。Web 说明为“模型 API 公价估算”，区分 DeepSeek 峰谷价和 OpenAI 历史价，不能当成订阅实际扣费或额度。无需 API/DDL/权限变更；来源与验证见 [DSH](../providers/dsh.md) 和 [验证记录](../../../test/dsh-provider.md)。

## TOO-654：GPT-6.1 Terra

中心模型参考快照增补 Terra，保留旧条目核对时间与订阅目录；Standard 短上下文为默认，其他模式、长上下文、30 分钟/12 小时缓存写入展开查看。Batch/Flex 作为附加条件可见，不参与默认基础行选择。发布日期按官方 Changelog 的 2026-10-26 UTC 自然日独立记录。当前公开价不重估历史上报；Mac 和 DSH 继续使用不可变的 Standard 基础文本历史目录，费用补齐以同一贡献身份的更高 revision 上报。无 Core/Reporting contract 或 DDL 变更。

TOO-654 二次 Review：对于同一贡献身份的两份已知价格证据，只有目录版本标签不同，而模型、Token、计价模式、费率和金额全部一致时，允许作为等价证据参与 unknown → known 补价；保留各来源快照原始版本。实际费率、金额或模型差异继续标记冲突，不取较高/较低值，也不跨不可比较副本拼接。该规则覆盖 Codex rates 与 DSH event_cost 的分批升级。

## TOO-714 GPT-6.2 Astra 与 Sol

本地按 `openai-api-2026-11-17` 中的 Standard 基础文本价折算。Astra 的输入、缓存输入、输出每百万 Token 为美元 8／0.40／40，Sol 为 2／0.10／10。已索引用量按事实时间选价，发布日 UTC 日界作为日粒度估算边界。上报通过原贡献的更高修订补价。中心公开价另列批处理、速度、上下文及缓存保留条件，提供购买 Credits 费率和 Ultrafast 适用期。账号额度、历史上报及实时估算仍使用各自的事实来源。

## TOO-784 GPT-6.3 Astra

- **本机与历史成本**。按精确 ID `gpt-6.3-astra` 登记。第十一版 `openai-api-2026-12-11` 按[发布日](https://developers.openai.com/api/docs/changelog) UTC 零点起估算，核对时刻另记。每百万 Token 的 Standard 输入、缓存读取和输出分别为 8、0.40、40 美元。缓存读取从输入扣除，推理只计一次。无可靠单次请求字段时，不能从会话累计值推断长上下文、速度或缓存时长。DSH 的 openai-codex 按请求时间计价，OpenCode 维持自身口径。
- **补价与合并**。活动代中的已有用量由本机查询和导出按事实时间重新选价，沿用原贡献 ID。中心接收更高修订，保留旧来源证据、版本等价与真实冲突规则，继续执行历史冻结约束。当前公开价不改写已接受的历史成本。无需重建索引或修改 Core、Reporting 及存储结构。
- **中心公开价目**。独立快照 `reference-2026-12-12` 展示 [Standard、Fast 和 Batch](https://developers.openai.com/api/docs/models/gpt-6.3-astra)，每档区分短、长上下文及 30 分钟、12 小时缓存写入。仅单次输入超过 272,000 Token 才将整次请求按长上下文计价。另列[后台完成窗口折扣](https://developers.openai.com/api/docs/pricing)、[购买 Credits 的 Standard、Fast、音视频口径和 Business 限时条件](https://learn.chatgpt.com/docs/pricing)。价目可按名称、ID 或版本片段检索，进入用量时传递原始模型 ID。
- **推理与额度**。`turn_context.effort=persistent` 在新解析和检查点恢复时保留，`ultra` 仍是推理强度。旧记录折叠成 `custom` 后不能据此恢复原值。套餐内政策参考和购买 Credits 分开，见[容量设计](../quota/README.md)与[补价验证](../../../test/cost-ledger.md)。
