## Unreleased

## v0.22.8 - 2026-12-28

#### bugFix:
1. [TOO-811] 修复从 Antigravity 启动 Codex Pulse 并继承默认目录时，Orca 中的 AGY 用量可能未计入会话和账号周期统计的问题。

## v0.22.7 - 2026-12-25

#### bugFix:
1. [TOO-810] 修复 Antigravity (AGY) 在同一重置周期内归零重置时，节奏曲线前半段被截断、耗尽推算误判及周期内重置拉偏历史中位数基线的问题；完整保留重置前后轨迹与剩余额度上跳，推算从重置后起算，非 AGY 平台行为保持不变。

## v0.22.6 - 2026-12-20

#### bugFix:
1. [TOO-808] 修复 Codex 分支续写后历史分页不完整、继承用量重复计入和首笔请求漏计的问题。升级后按日志证据修订历史用量。
2. [TOO-808] 补齐 Exec、Agent 创建的线程等原先未收录的 Codex 会话。Mac 会话增加来源标记，中心会话页支持按来源筛选。

## v0.22.5 - 2026-12-20

#### bugFix:
1. [TOO-807] 修复 Antigravity 和 Orca Bot 的 Gemini Helium 用量显示为占位符、缺少参考费用的问题。升级后按每次生成的模型识别四个档位，为有完整计价依据的历史记录补价，保留切换前的模型归属。
2. [TOO-807] 修复中心按模型查询和额度预测时遗漏旧型号别名的问题。价目表可查看 Helium 的历史参考价，用量页支持筛选整个系列或单个档位。

## v0.22.4 - 2026-12-20

#### optimization:
1. [TOO-806] 降低 Mac 启动、定时刷新额度和增量同步时的 CPU 占用，保留原有采集和上报频率。首次启动会升级本机数据库。

## v0.22.3 - 2026-12-20

#### optimization:
1. [TOO-804] 复用未变化的额度历史，减少后台同步翻页和周期查询时的 CPU 占用与磁盘读取。

#### bugFix:
1. [TOO-804] 修复从未使用的自动发现来源缺失时全量同步无法结束的问题。已配置或有历史的来源暂时不可用时，保留同步进度，恢复后继续上报。
2. [TOO-802] 修复 Gemini 周额度重置时间短暂异常后，即使连续收到可信记录也无法恢复的问题。

## v0.22.2 - 2026-12-13

#### feature:
1. [TOO-786] Mac 上未安装 Antigravity CLI 时，设置和额度页会说明限制，并提供下载、安装和登录引导。

#### bugFix:
1. [TOO-786] 修复通过 Orca 使用 AGY 时账号识别和额度刷新中断的问题。恢复同账号观测后，自动将可以确认归属的历史用量补入对应的 5 小时和周窗口。

## v0.22.1 - 2026-12-13

#### bugFix:
1. [TOO-785] 修复通过 Orca 使用 AGY CLI 时用量漏采的问题。升级后自动补采仍可读取的历史记录，按原日期统计，跨目录的同一会话不会重复计量。

## v0.22.0 - 2026-12-12

#### feature:
1. [TOO-784] 支持 GPT-6.3 Astra，用量按模型归属，升级后自动补齐已索引记录的 API 估算成本。中心价目可查不同档位和购买 Credits 费率。账号页优先显示实测容量，样本不足时会标明符合条件的 Standard 参考情景。

#### bugFix:
1. [TOO-784] 修复长会话续写到第三页后无法确认前页、导致新用量和额度预测停更的问题。

## v0.21.7 - 2026-12-11

#### bugFix:
1. [TOO-783] 修复升级 OpenCode CLI 后模型有记录却缺少 Token 的问题。按消息实际保存的用量计量，升级后自动重读可用的历史数据库，补回原日期和模型下的 Token。

## v0.21.6 - 2026-12-10

#### bugFix:
1. [TOO-782] 修复同一 Codex 会话分页续写时历史累计被记入当前小时的问题，保留旧页的时间与模型归属，支持分页修订预演和中心去重对账。

## v0.21.5 - 2026-12-10

#### bugFix:
1. [TOO-781] 修正早期子代理继承父会话累计用量造成的年度总量和单日峰值虚高。保留分叉后的真实消费、账号归属与修订记录，历史回补支持逐日核对。

## v0.21.4 - 2026-12-10

#### bugFix:
1. [TOO-781] 修复含推理输出的 Codex 会话在上报时被吞吐量校验拒绝的问题，保留逐项来源证据与原有吞吐统计。

## v0.21.3 - 2026-12-10

#### bugFix:
1. [TOO-781] 补齐 Codex 多层子代理用量。任务详情支持查看自身、后代及合计，个人与项目汇总按会话去重。修正来源输出已包含推理时的重复计算，保留账号事实身份和采集器引用。

## v0.21.2 - 2026-12-09

#### bugFix:
1. [TOO-780] Codex Helper 同时读取未归档与已归档会话。会话从采集清单中缺失时，停止上报推断出的删除标记。
2. [TOO-780] 中心只自动修订最近 7 天的已确认用量，保留更早的历史并支持去重补传。增加归档误判的定向恢复与逐日对账入口。

## v0.21.1 - 2026-12-09

#### optimization:
1. [TOO-779] 减少 Codex 额度窗口和容量证明上报的重复扫描。分页续传只推进尚未完成的任务，活动索引没有变化时复用已计算的消费投影。

## v0.21.0 - 2026-12-08

#### feature:
1. [TOO-771] 在 macOS 和中心现有汇总中加入 OpenCode 2 的来源、日趋势、模型和活动用量。按原生 SQLite 五桶读数采集，部分覆盖保持可见，费用标为未计价。
2. [TOO-771] 通过 Reporting v1 增量发布 OpenCode 用量，支持中断续传、确认删除及跨设备事实去重。中心概览和用量保留来源、日期、时区及设备的筛选范围。

#### note:
1. [TOO-771] 本机 SQLite 升至 v44，偏好升至 v7。中心 schema 保持 v13，本版无新增 DDL。先更新中心，再更新 macOS App 与内嵌 Helper。Windows 专属余项和英文 Web 延期。

## v0.20.0 - 2026-12-07

#### feature:
1. [TOO-769] 仅在中心账号详情末尾的折叠区展示模型容量，整窗 100% 为主、剩余容量为辅，区分实测与参考估算。Codex 收窄至 GPT-6 Astra 起的近期型号，AGY 使用当前账号模型目录，Cursor/Grok 暂留空。移除 macOS、Windows 的预测 UI 和专用 RPC。

#### optimization:
1. [TOO-769] 修正实际窗口消费导出的跨平台文件命名与历史裁剪标记，保留四周期校准事实；AGY当前模型目录在消费覆盖不完整时仍可返回，耗尽时保留已知剩余0。
2. [TOO-769] AGY按官方共享组和档位声明处理5h/周窗，补齐隐藏档位价格、小样本参考及带依据的示例预算情景；参考假设不标作官方额度或实测。

#### bugFix:
1. [TOO-769] 流式读取 Codex 大压缩归档，保留校验和与来源身份检查；跨账号边界的晚到首笔消费只切断对应时刻，保留其他可信校准历史。
2. [TOO-769] AGY 备用目录的未初始化空摘要库不再误报消费覆盖不完整；真实读取失败和未知结构仍阻止校准。
3. [TOO-769] 中心容量训练沿用当前额度所选设备，避免另一设备的重复历史打断实测配对。

#### note:
1. [TOO-763] 中心数据库升至 v12，MySQL 和 seekdb 的文本列统一使用 utf8mb4。账号作用域保留大小写和尾空格差异。升级前需停止同库旧中心写入并备份。
2. [TOO-769] 中心数据库升至 v13，追加完整消费范围证明与 AGY 模型元数据；本机 v43 追加脱敏 AGY 模型额度观测。先备份并升级中心，再更新 Helper；短窗消费与证明经能力协商上报，旧队列保持兼容。实际 MySQL/SeekDB 升级尚未执行。

## v0.19.6 - 2026-12-05

#### bugFix:
1. [TOO-761] DSH 的部分请求缺少用量时，汇总仍显示已记录的 Token、模型和占比，并标注缺失请求数。

#### optimization:
1. [TOO-761] macOS 的 DSH 概览沿用 Codex 的图表顺序与分栏，保留最近会话与模型用量，移除技能和工具调用展示。OpenCode Go 的 deepseek-v4.1-flash 可按 DeepSeek Flash 公价估算，显示已定价请求的小计。

#### note:
1. [TOO-754] 本地 Helper 和中心 Server 的最低 Go 版本统一为 1.27.4，中心服务的 Docker 构建镜像也使用该版本。
2. [TOO-761] 本地 SQLite 升至 v42，记录缺少用量的请求时间，支持按日期范围统计。

## v0.19.5 - 2026-12-04

#### bugFix:
1. [TOO-752] 修复索引追加中断后已有数据被覆盖、并发查询读到不同代数据的问题。多台机器上报同一账号时，保留已确认的账号和套餐。
2. [TOO-752] 修复 macOS 切换 Codex 账号时，主窗口和菜单栏可能短暂把旧账号显示在新额度上的问题。
3. [TOO-752] 修复会话列表翻页后匹配总费用缺失、Grok 账期切换后概览或菜单栏继续显示旧额度的问题。macOS 读取设置失败时仍会刷新账号与额度，价格目录遵循模型的可见性设置。
4. [TOO-752] 修复中心清理旧失败任务时可能误删重传分片，以及多个额度窗口合计超过查询上限时整页加载失败的问题。

#### optimization:
1. [TOO-752] 首页、用量、额度、会话和项目查询直接编码为 Proto。四个非 Codex 来源共享查询与分页逻辑，桌面客户端使用 Helper 返回的额度、活跃统计和模型趋势。
2. [TOO-752] 中心批量写入账号与额度，优化统计查询和 Web 热力图；Windows 更新 API 凭据时保留正在运行的 Helper。

#### note:
1. [TOO-752] 本地 SQLite 升至 v41，中心数据库升至 v11。升级前分别备份本地与中心数据，结构升级后的回退需要匹配版本的数据库。

## v0.19.4 - 2026-11-27

#### feature:
1. [TOO-742] 将账号当前额度周期 Token 与按模型 Token 明细能力从 Codex 7 天窗口扩展为多 Provider 通用实现，完整打通 Antigravity（AGY）的本机周期用量导出、`/api/v1/sync` 能力协商、中心聚合查询与中心 Web 账号页展示。

#### bugFix:
1. [TOO-738] 修复 Windows Antigravity 采集句柄释放问题并补充免登录验收记录。

#### optimization:
1. [TOO-742] 对齐 Storybook 合成接口与多 Provider 账号模型用量预览（含 Codex 与 AGY 窗口切换及部分未知场景），并修复账号卡片中已记录 Token 数值与单位异常断行的问题。

## v0.19.3 - 2026-11-26

#### bugFix:
1. [TOO-740] 修复 Antigravity 账号胶囊随后台刷新跳变的问题，Ultra 套餐按真实档位 ID 区分 5× 与 20×，未知倍数不再误标为 20×。

## v0.19.2 - 2026-11-26

#### optimization:
1. [TOO-739] Antigravity 自动配额查询改为最小 5 分钟间隔，取消后台强制刷新；显式手动刷新仍可立即请求更新。

## v0.19.1 - 2026-11-26

#### optimization:
1. 移除 Antigravity 概览、总览卡片和额度详情页的“上次观测”标签及说明，以及额度详情页的黄色更新状态提示。

## v0.19.0 - 2026-11-26

#### feature:
1. [TOO-729] 支持 Antigravity 本机会话、子代理、模型用量、参考成本和多池配额，接入 macOS 和多机中心。
2. [TOO-724] 中心账号页可查看周期内各模型用量。

#### bugFix:
1. [TOO-729] Antigravity 会话按可归属的生成时间计算平均 TPS，缺少可靠时长时显示未知。

#### optimization:
1. [TOO-725] 中心按所选日期范围查询机器采集用量。

#### note:
1. 本机 SQLite 升至 v40、偏好升至 v6，中心使用 schema v10。升级前保留本机和中心备份。Windows 安装包延后。

## v0.18.6 - 2026-11-19

#### bugFix:
1. [TOO-715] 修复多机中心把主动关闭的来源计入异常的问题。启用的来源均正常时显示已准备，尚不可用的启用来源仍会显示异常。

## v0.18.5 - 2026-11-18

#### feature:
1. [TOO-714] 支持 GPT-6.2 Astra 和 Sol 的用量归因、Standard API 等价成本、历史补价上报和中心参考价，标明 Ultrafast 促销与后续费率。

## v0.18.4 - 2026-11-16

#### bugFix:
1. [TOO-711] 修复 Codex 文件无变化时扫描完成时间不更新、中心误报“采集陈旧”的问题；保留部分覆盖状态及已有用量事实。

## v0.18.3 - 2026-11-12

#### bugFix:
1. 修复中心 Credits 能力查询临时失败时被误判为 `protocol_rejected` 的问题。连接恢复后自动重试，继续上报待发用量。

#### note:
1. 已经停在 `protocol_rejected` 的设备，升级后请在「设置 → 多机中心」点一次「立即增量补传」，恢复自动上报。原配对和待发队列会保留。

## v0.18.2 - 2026-11-12

#### bugFix:
1. [TOO-705] 恢复断线和重启前可确认归属的 Codex 账号周期 Token 上报，账号页按实际消费时间汇总补传记录，保持切号隔离和多机去重。

## v0.18.1 - 2026-11-11

#### bugFix:
1. Credits 余额与历史记录统一显示带千位分隔的整数，省略小数且不向上取整；底层余额采集、存储与上报仍保留原始精度。

## v0.18.0 - 2026-11-11

#### feature:
1. [TOO-702] 支持 Codex 官方计费 Credits 余额、观测时间与近 30 天余额历史，贯通 Helper、原生客户端和中心上报；精确区分零、未知、无限额及来源冲突，同账号多机余额不相加。

#### optimization:
1. [TOO-702] 将中心账号页的计费 Credits 放到节奏/用量图下方，优先展示账号、额度窗口与用量趋势。
2. Storybook 全站页面、关键状态、公共组件和订阅预览复用当前 Web 组件、主题与样式，修复合成会话续期失败并补齐窄屏预览。

#### note:
1. [TOO-702] 官方暂未提供可验证的账号实际扣费流水；今日、7 天、30 天实际消耗保持未知，余额变化和估算用量不冒充实际扣费。
2. [TOO-702] 本机 SQLite 升级至 v39，中心追加 schema v8；先备份并升级中心，再更新客户端。结构升级后的二进制回退须配套恢复方案，不能用旧库覆盖升级后的新事实。
3. 客户端替换、中心部署、signed tag、GitHub Release 与固定更新源的上线顺序见 `docs/test/credits-rollout.md`。

## v0.17.8 - 2026-11-08

#### optimization:
1. [TOO-701] 首页同范围统计共享事实读取，Session 与项目详情仅补齐当前页来源；Credits 改为窄列排名后回读，配额 Token 可用性与精确汇总合并查询。
2. [TOO-701] 全局来源历史读取复用已有索引顺序，减少大正文排序；无发布时版本回收有界退避，保留年度口径、全部 Home 仲裁、发布指针与租约保护，无需结构迁移。

## v0.17.7 - 2026-11-08

#### optimization:
1. [TOO-700] 窄日期用量查询复用已有时间索引，减少历史读取；保留年度查询、定向筛选与来源仲裁，无需结构迁移。

#### bugFix:
1. [TOO-700] 模型与历史价格目录统一读取当前已发布事实，纳入新代际独有记录并排除被替代、未发布及删除会话的数据。

## v0.17.6 - 2026-11-08

#### optimization:
1. [TOO-699] 来源对账与按机器统计改为从字符串流严格解码快照，减少大正文的整份复制和内存分配，保留完整字段校验与仲裁。

## v0.17.5 - 2026-11-08

#### optimization:
1. [TOO-699] 精简 Server 年度等统计查询的无用返回字段，来源对账只聚合实际返回的总量与覆盖；保留全部必要历史、按日精确计价和多 Home 仲裁，无需结构迁移。

## v0.17.4 - 2026-11-08

#### optimization:
1. [TOO-698] 优化 Server 历史版本回收：跨代际批次后沿现有主键连续清理，减少重复历史扫描，保留发布指针、租约、取消与批次预算；无需结构迁移。

## v0.17.3 - 2026-11-08

#### optimization:
1. [TOO-697] 降低 Server 空闲发布轮询、版本回收与重统计开销，已发布分片改为独立有界批量清理；年度按访问每五分钟刷新，额度自动读取改为一分钟。
2. [TOO-697] 通过 schema v7 追加发布租约、清理排序、来源任务和 generation 查询索引；保留旧事实、鉴权与仲裁，支持已确认 v6 LF/CRLF 定义升级，部署前需保留一致备份。

## v0.17.2 - 2026-10-31

#### bugFix:
1. [TOO-678] 修复 Codex 历史日志只剩同名 Zstd 压缩副本时无法读取、Session 长期停在 pending 的问题；复用既有解析与安全快照，解压正文只保留在扫描内存中。
2. [TOO-678] 缺失与失败来源分别记录 deferred/failed，来源恢复后可回到 complete；完整扫描轮次按实际覆盖收敛 complete/partial，保留旧的有效统计。

## v0.17.1 - 2026-10-31

#### bugFix:
1. [TOO-677] 修复 Codex 额度重置时周期起点略晚于观测时间，导致多机上报持续停在协议拒绝的问题；等待有效周期观测，保留原始额度时间与其他数据同步。
2. [TOO-677] 支持修复或更新后通过“立即同步”显式重试协议拒绝，保留配对与待传正文，真实拒绝仍暂停自动重试。

## v0.17.0 - 2026-10-29

#### feature:
1. [TOO-657～TOO-673] 新增 Windows 11 24H2 x64 原生客户端，复用 Go Helper 和 CoreService，支持汇总、概览、会话、项目、额度、账号、设置与本机健康状态。
2. Windows 支持 Codex、Cursor、Grok 与 DSH 来源、API 订阅及可选多机中心配对与同步；运行数据、权限和采集生命周期继续由本机 Helper 管理。
3. Windows 提供当前用户自包含安装、托盘、登录启动与受控更新，App 和 Helper 成对发布，更新前等待进程干净退出并保留原有数据。

#### optimization:
1. 优化 Windows 中文浅色界面的信息层级、页面和托盘布局、图表与数字单位，保留 WinUI 原生控件及响应式布局。

#### bugFix:
1. [TOO-660] 修复 Windows 扩展路径导致的来源漏索引，以及切换到空 Codex Home 后错误回退旧数据的问题。
2. [TOO-665] 修复打开原生日历后切换语言可能导致的 Windows 客户端崩溃。

#### note:
1. Windows 发行包使用开发密钥签名，未进行 Authenticode 公信任签名；内置的开发更新源仅用于本机，公开用户需手动下载后续版本。
2. Windows 需要 Windows 11 24H2 或更高版本的 x64 系统；ARM64 与未列出的真实来源验收不在本次已验证范围。

## v0.16.5 - 2026-10-27

#### feature:
1. [TOO-654] 支持 GPT-6.1 Terra 的模型展示、历史 API 等价计价、DSH 路由及中心价目表，补齐不同模式、上下文与缓存保留条件。

#### bugFix:
1. [TOO-654 / #209] 动态额度窗口与跨客户端概览时间范围改用安全选择器，避免原生分段控件缩减选项时更新旧索引。
2. [TOO-654] 修复多机分批升级价格目录时，仅版本标签变化被误判为价格冲突、阻断混合会话 Terra 补价的问题。

#### note:
1. [TOO-654] 追加 `openai-api-2026-10-26`，按官方发布日 UTC 日界估算 Terra 基础文本价格；旧价格版本保持不变，不推定订阅实际扣费。

## v0.16.4 - 2026-10-15

#### bugFix:
1. [TOO-633] 确认账号切换后尽快刷新额度与 Reset Credits，手动刷新可越过普通网络退避，服务端明确限流仍保留等待并返回准确重试时间。
2. [TOO-633] 修复取消旧事务时 GORM 初始化失败可能关闭共享数据库连接池，避免切号后后续刷新持续失败。
3. 修复持续运行会话的账号周期 Token 漏报，按活动代 Token 消费时间选择近期补报候选，保留消费边界、稳定事实身份与账号隔离。
4. [TOO-598] 中心按同一只读快照流式读取来源与分片，修复大规模来源扫描超时，保留多来源仲裁、分片摘要及完整性检查。

#### note:
1. [TOO-633] 本机数据库升级至 schema v38，区分普通退避与服务端限流；升级前保留旧 App 和 runtime 备份，回滚旧 App 须同时恢复对应数据库。偏好与上报库版本保持不变。

## v0.16.3 - 2026-10-13

#### bugFix:
1. [TOO-569] 修复 Cursor Dashboard 历史用量修订仲裁与多机重复累计，支持按原来源身份对账和纠正历史记录。
2. [TOO-582] 中心持久接收大 Session 分片，后台分批构建并原子发布完整统计，修复最后一片超过请求预算导致续传长期阻塞。
3. [TOO-582] Mac 优先上报最新额度与 Credits，失败 Session 独立退避续传，并为当前事实预留队列容量；保留原批次、配对与历史积压。

#### note:
1. [TOO-582] 先升级 Server 再升级 Mac；中心追加 schema v6，本机上报库追加 schema v4。升级前保留数据库备份，旧服务回滚须恢复对应备份。
2. [TOO-582] 分片落库不等于发布完成，完整快照发布后才确认最终批次；处理中、失败和不可用来源继续显示真实状态。

#### script:
1. [TOO-582] macOS 中心部署等待原 LaunchAgent 与进程均退出后再启动，避免异步卸载导致 bootstrap 失败。

## v0.16.2 - 2026-10-10

#### bugFix:
1. [TOO-551] 中心批量写入账号 Token 事实与来源关系，修复大批次入库超时和补传队列阻塞，保留事务回滚、冲突拒绝与幂等确认。
2. [TOO-551] Mac 客户端在其他来源不可用时继续追赶可用 Session 分页，修复心跳正常但机器用量长期为零；实际传输、存储和协议失败仍退避。

#### note:
1. [TOO-551] 先更新 Server 再更新 Mac；无数据库或协议迁移，沿用原配对、配置与队列，不将不可用来源虚报为同步完成。

## v0.16.1 - 2026-10-06

#### optimization:
1. [TOO-534] DSH Codex 订阅模型按请求时间和 OpenAI 历史 API 公价估算美元费用，正确区分未缓存输入、缓存读取与输出，推理不重复计入。
2. [TOO-534] Mac 与中心展示实际价格版本及多供应方参考目录；已索引历史可通过后续同步补齐费用，贡献身份、Token 和旧队列保持不变。

#### note:
1. [TOO-534] 先更新 Server 再更新 Mac；无数据库或协议迁移，保留原配对、配置与上报范围。费用为 API 公价估算，缺独立请求时间或价格的记录继续未知，不代表订阅实际扣费或剩余额度。

## v0.16.0 - 2026-10-06

#### feature:
1. [TOO-533] 新增 DeepSeek Harness（DSH）客户端，Mac 与中心支持会话、项目、模型、Token、缓存、吞吐量、活动和来源健康，独立发现、启停与上报。
2. [TOO-533] DSH 按官方模型、历史生效时间和中国工作日峰谷规则估算美元费用；未知路由、价格或时间保留未计价，桌面账户实际扣费仍以官方账单为准。

#### optimization:
1. [TOO-530] 中心查询失败统一使用右上通知，保留已有数据和更新时间；共享后台故障去重，页脚提供失败详情及重试入口。
2. [TOO-533] 移除 Mac 独立调用统计页面，概览保留调用画像；状态栏仪表图固定满格，文字继续显示真实用量。

#### bugFix:
1. [TOO-533] 会话名称读取最新 DSH 官方标题记录，支持自动命名、手动改名和分支继承，并补齐已索引历史。

#### note:
1. [TOO-533] 先升级 Server 再升级 Mac；本地数据库升级至 v37、偏好升级至 v5，中心无新增数据库迁移。保留旧 App 和数据库备份，原配对与上报设置继续沿用。

## v0.15.3 - 2026-10-05

#### feature:
1. [TOO-529] 中心账号页展示 Codex 当前额度周期已记录 Token，Mac 上报携带已确认账号；切换账号分别累计，多机重复消费去重，未归属及过去消耗不回填。
1. [TOO-524] 新增中心 Grafana 运行大盘与 Prometheus 采集模板，展示资源、HTTP、上传、数据库与三机同步状态，设备待传快照按机器去重。
2. [TOO-527] 年度热力卡片常驻显示单日 Token 峰值、已观测最长连续天数和当前连续天数，与年度总量及成本一起展示。

#### optimization:
1. [TOO-529] 移除 GitHub CI Workflow，并关闭仓库 Actions 自动运行。
1. [TOO-526] 中心首页按卡片独立查询，重统计在 Server 内每分钟后台刷新，页脚统一说明更新规则；减少列表聚合与价目连接开销，保留既有统计和鉴权口径。

#### bugFix:
1. [TOO-525] 修复 SeekDB 年度活动查询超过期限导致首页 summary 返回 500，保留全年热力图、筛选条件和精确统计口径。
2. [TOO-526] 用量概览、采集来源列表和来源筛选隐藏已撤销机器，保留历史用量事实与全局统计。
3. [TOO-527] 当前连续天数按中心已收到的活动记录计算，历史无记录日期不再使已观测连续段显示未知；今天尚无活动时允许接续昨天。

#### note:
1. [TOO-529] 中心启动升级至 schema v5，追加账号消费、采集来源及周期能力标记；先备份并更新中心，再更新 Mac，旧服务回滚需要对应数据库备份。

## v0.15.2 - 2026-10-04

#### feature:
1. [TOO-524] 中心首页新增小时活动、星期与小时热力图、高消耗会话和各机器 Codex 用量；项目与会话显示采集机器，保留置顶全年活动及原版统计卡片。

#### optimization:
1. 中心额度保留最近四个已观测周期及最后有效值，按小时精简结束周期的重复观测；补传复用退役记录摘要，避免恢复已精简历史。
2. Web 首屏读取账号与额度摘要，按选中窗口加载节奏；统计和 Session 指标读取轻量快照投影，较大只读响应启用 gzip。

3. [TOO-524] 账号仅显示 Pro 7天、Plus 5小时与7天窗口，SQL排除未归因额度；移除来源证据入口，保留节奏与历史。
4. [TOO-524] 统计范围统一增加今天，表格默认按主要指标倒序；设备隐藏撤销授权并区分 APP 与管理浏览器。
5. [TOO-524] 移除中心工具与技能页面及新增上报，保留原生本机分析与旧不可变队列的幂等续传。

#### note:
1. 中心启动升级至 schema v4，新增派生指标表与精简幂等表；备份后显式启用 `server.quotaMaintenance`。旧二进制回滚需要对应数据库恢复，上报协议保持兼容；三机客户端需升级至本次版本以停止产生新的工具与技能上报。

## v0.15.1 - 2026-10-03

#### feature:
1. [TOO-523] 中心新增独立只读 Prometheus 指标、全年 Token/API 等价成本汇总、自然日模型柱状图及 SVG 图标。
2. [TOO-523] Mac 客户端支持当前已保存历史范围的全量补传，大快照分片上传并在退出后续传；中心展示有限同步进度与来源状态。

#### optimization:
1. [TOO-523] Web 操作反馈统一为通知；账号额度、Credits 与节奏保留最后有效观测和原更新时间，不因时间经过隐藏已有数据。
2. [TOO-523] 价目表按模型发布时间倒排，聚合基础与特殊计费条件；订阅按平台、个人、团队及地区渠道分类，保留模型价格、历史费率和 API 参考折算。

#### bugFix:
1. [TOO-523] 修复单会话事实超预算导致后续同步阻塞，隔离来源错误并优先上报最新额度与设备状态，全部片段确认后才推进完整快照。

## v0.15.0 - 2026-10-03

#### feature:
1. [TOO-475/476/477] 新增可选多机汇总中心：原生 App 独立上报结构化用量、账号额度、reset、TPS 与缓存事实，Web 提供模型、项目、会话、价目和设备授权；重复来源去重，退出 App 停止采集和上报。
2. 中心 Web 内嵌到单个 Go 二进制，支持开发与正式私有配置、启动自动表结构迁移、Tailscale 配对、macOS 常驻及数据库备份恢复；上报失败保留队列，不影响本机采集。

#### optimization:
1. 多机中心设置移到原生设置底部，支持保存 600 秒上报间隔；浏览器授权、恢复和二进制部署说明补齐。

#### script:
1. 根 CI 纳入独立 Server 与内嵌 Web 验证和部署打包；MySQL 8.0+ / SeekDB 备份入口隔离隐式登录文件并提供有界执行。

## v0.14.5 - 2026-10-02

#### feature:
1. [TOO-508] Codex 会话列表与详情展示缓存命中率，按已索引会话的缓存输入与全部输入 Token 计算；零输入、缺失或异常计数保留不可用语义。

## v0.14.4 - 2026-10-01

#### feature:
1. [TOO-492] 会话列表与详情展示已结束轮次的活跃期间平均输出 TPS、统计时长与覆盖度；缺失记录、未结束轮次和分叉继承历史明确提示，避免将空闲时间或未知用量计入平均值。

#### bugFix:
1. [TOO-474] 修复菜单栏周剩余额度刷新停滞：隔离额度与重置库存解码、有界中断静默 RPC、保留有效快照并支持暂态刷新器恢复；补齐私有脱敏诊断、首次故障记录与界面刷新状态。

## v0.14.3 - 2026-09-30

#### feature:
1. [TOO-471] 适配 GPT-6.1 Sol 模型展示与基础参考价格，支持已有 Token 用量按发布日补算 API 等价成本，并明确缓存写入费用不计入估算。
2. [TOO-471] 当前 Codex 参考价表隐藏 GPT-5.3 至 GPT-5.5 家族，保留历史价格用于过去用量的成本折算。

## v0.14.2 - 2026-09-29

#### optimization:
1. [TOO-470] 移除配额节奏图的历史范围填充，保留近四周期中位数虚线及其他节奏参考线。

## v0.14.1 - 2026-09-23

#### script:
1. 正式发行构建显式固定当前 macOS SDK，并校验 App 与 ZIP 中的 SDK 版本读回，避免发行包携带错误的 SDK 标记。

## v0.14.0 - 2026-09-23

#### bugFix:
1. [TOO-468] 修复图形界面启动时 Codex CLI/Node 路径不可用及版本号限制导致账号识别失败；改为按 App Server 实际能力校验，并优先尝试 Codex App 内置 CLI。

## v0.13.1 - 2026-09-23

#### feature:
1. [TOO-467] 同步 GPT-6、Grok 4.7 与 Cursor 模型参考价目表，保留事件发生时的历史费率边界，并在无法确定长上下文档位时维持未定价语义。

#### script:
1. 修复发行脚本读取 Xcode 27 SwiftPM 本地化资源包的路径，并保持对根目录资源布局的兼容。

## v0.13.0 - 2026-09-21

#### feature:
1. [TOO-465] 新增 Codex 独立账号额度页面：统一展示当前账号与历史账号的额度快照、周期、重置时间、采集时间和数据状态。
2. [TOO-465] 新增账号切换后的额度记录保留策略、显式清除非当前账号历史记录操作及迁移支持，并扩展 Core RPC、Go Helper/Store、Swift App、国际化和文档。
3. [TOO-465] 保持账号内部标识、凭据和原始响应不出现在公开界面。

## v0.12.8 - 2026-09-19

#### feature:
1. [TOO-463] 恢复账号切换后的配额节奏历史曲线：支持显式、可撤销关联迁移前 legacy 历史，在保持账号隔离与原始 observation 不可变的前提下恢复本周期前段、上一周期与历史基线。

## v0.12.7 - 2026-09-18

#### bugFix:
1. [TOO-461] 修复活跃会话同代际追加扫描被误判冲突导致 Token 持续停采，支持中断后续扫并保持重复刷新幂等。
2. [TOO-462] 移除已下线 Codex Spark 的当前额度、节奏与重置调度统计，保留通用 Codex 额度和历史模型用量。

## v0.12.6 - 2026-09-18

#### bugFix:
1. [TOO-461] 修复轻量 Token 索引在持续变化的会话列表中饥饿停采、Helper 本地连接异常缺少诊断与自动恢复，以及额度刷新反馈无法区分实际抓取和跳过的问题。

## v0.12.5 - 2026-09-17

#### optimization:
1. [TOO-460] 优化 Codex 额度与用量页后台刷新及账号确认节奏：按 Provider 隔离额度失效、保留已有数据并减少重复账号确认。

## v0.12.4 - 2026-09-17

#### bugFix:
1. [TOO-458] 修复 Codex 账户卡有界重试在异步闭包返回前释放自身 Task handle 导致的 `swift_task_dealloc` 闪退。

#### optimization:
1. [TOO-459] 降低后台轻量索引的周期性耗电：减少无变化轮次的全量写入与重复查询，为大文件追赶增加可恢复分片预算，并收敛索引通知与账户确认探测。

## v0.12.3 - 2026-09-16

#### bugFix:
1. [PR #156] 修复 Codex 菜单栏弹窗与额度页账户卡在账户读取失败、绑定切换或延迟旧快照返回时的显示一致性，避免展示过期或不匹配的账户身份，并支持有限恢复。

## v0.12.2 - 2026-09-16

#### bugFix:
1. [TOO-457] 修复 macOS GUI 最小 PATH 下无法启动 Node-backed Codex CLI，确保真实 Codex Home 的账号识别与额度读取正常。

## v0.12.1 - 2026-09-16

#### bugFix:
1. [TOO-457] 修复设置页重复加载导致的闪退，并避免调用取消被错误持久化为 Codex 账号确认失败。

## v0.12.0 - 2026-09-16

#### feature:
1. [PR #153] [TOO-445] 新增 Codex、Cursor、Grok 独立启停与 metadata-only 自动发现，贯通 Preferences、Go Helper、Core RPC、原生 macOS 设置/状态栏和禁用后的刷新、查询、凭据、账号及汇总隔离语义。

## v0.11.1 - 2026-09-05

#### optimization:
1. [PR #147] 优化汇总页与 Provider 概览页交互性能：将图表悬停状态收敛到局部视图，复用年度活动与趋势展示计算，并将 health invalidation 刷新限制为健康投影，减少滚动和悬停时的重复重算。

## v0.11.0 - 2026-09-05

#### feature:
1. [TOO-419] 新增 GPT-6 Astra exact-only 模型归因、展示名与 API 等价价格，同步 GPT-5.6 Sol 及官方 `gpt-5.6` alias 参考价格，补齐 `max` reasoning effort、不可变价格目录历史和已有用量升级计价。

## v0.10.0 - 2026-09-04

#### feature:
1. [TOO-418] 新增跨客户端 Dashboard 汇总视图：通过 `DashboardSummary` RPC 统一展示 Codex、Cursor、Grok 的 Token、API 等价估算成本、趋势、分布、模型 Top、独立额度状态与 365 天活动，并保留客户端覆盖度、partial/unknown 和客户端模型命名空间语义。

## v0.9.3 - 2026-09-03

#### bugFix:
1. 修复 Codex lightweight Token 计数器跨日、reset、缺失字段、文件追加与 parser 重建时的增量和恢复语义，并让 Cursor/Grok 按 Usage 事件时间归属日用量，保持 Session 生命周期总量、项目归因、partial/unknown 与 billing period 边界。

## v0.9.2 - 2026-09-02

#### bugFix:
1. 修复轻量索引在跨日期或 model 分桶后独立高水位增量出现 `cached_input_tokens > input_tokens` 时的查询与费用语义；保留精确 Token 与查询结果，将不可分解费用保持为 unknown，并补齐边界测试与设计说明。

## v0.9.1 - 2026-08-28

#### feature:
1. 新增跨 Provider 全局刷新：统一支持启动、唤醒、前台和定时场景下的 Codex、Cursor 与 Grok 本地/在线额度刷新，回显各组件的刷新、跳过和失败结果，并通过新的 Core RPC 贯通 Go Helper 与原生 macOS App。

## v0.9.0 - 2026-08-27

#### feature:
1. 将 Cursor Dashboard 用量按 Cursor Models、Other Models 和 unknown 分池展示，分别回显 Token、Dashboard 上报费用与 Cursor Token Rate，保持总量可对账；移除 Cursor 不支持的调用统计、项目排行和账期消费入口，并同步 Core RPC、原生 macOS UI、回归覆盖与 Provider 设计说明。

## v0.8.4 - 2026-08-27

#### bugFix:
1. 修复 Cursor Grok Bot 在官方周周期内重置额度后，节奏图误把新的用量起点当成周周期起点、导致横轴周期进度回退的问题；相同周重置边界复用已观测到的最早周期起点，并保留重置后的用量跳变。

## v0.8.3 - 2026-08-25

#### bugFix:
1. [PR #136] 修复从其他应用打开状态栏详情时意外激活 Codex Pulse 主窗口的问题；状态栏交互期间抑制主窗口重开，同时保留 Dock、「打开主窗口」和应用菜单的显式打开行为。

## v0.8.2 - 2026-08-25

#### bugFix:
1. [PR #135] 修复状态栏 Popover 已展开时再次点击状态栏图标无法收回详情的问题，并保持点击外部收回行为。

## v0.8.0 - 2026-08-23

#### feature:
1. 新增按 Provider 的额度手动刷新闭环：复用 `RequestQuotaRefresh` RPC 携带 `ProviderScope`，Codex 保持 Quota/Reset Credits 语义，Cursor 与 Grok 触发各自额度采集器，并在成功后失效快照、通知客户端重查，同时回显并校验有效 Provider 上下文。

## v0.7.3 - 2026-08-21

#### bugFix:
1. 修复 Grok billing 刷新覆盖配额历史采样、导致节奏曲线把周期起点 100% 直接连到当前用量的问题；按真实观测时间保留最近五个额度周期，让下降结束在首个实际采样位置，并正确呈现后续平台。

## v0.7.2 - 2026-08-20

#### optimization:
1. [Issue #127] 简化 health、metrics、retention 三类后台 runtime 的 worker 生命周期与停止等待逻辑，移除已由生产路径替代的重复 helper 和测试包装。
2. [Issue #127] 将 JSON 文档完整性与重复 key 校验集中到共享模块，供索引、日志解析、额度和偏好设置复用，并保持 malformed/duplicate 输入的 fail-closed 语义。

## v0.7.1 - 2026-08-20

#### optimization:
1. [PR #126] 统一额度风险进度条的绿、黄、红、灰语义，覆盖额度详情、概览、菜单栏、状态栏 Popover、Cursor 账单及 API 与订阅页面，同时保留模型、项目和工具等中性构成条的蓝色视觉
2. [PR #126] 优化配额节奏窗口选择器为独立一行的原生分段控件，避免紧凑宽度出框；概览同步展示全部可用额度窗口并限制最多 4 个

## v0.7.0 - 2026-08-19

#### feature:
1. 新增原生“API 与订阅”页面，贯通 DeepSeek 余额、OpenCode Go 5 小时/周/月额度、365 日活动热力图与余额趋势，并通过独立 Core RPC、私有凭据库和只读采样持久化保持真实零值与未配置语义。

#### bugFix:
1. 修复隔离空 Home UI smoke 误等待真实 Cursor 账号校验导致超时的问题；synthetic smoke 仅验证原生窗口、状态栏、Popover 和交互链，真实 Home live smoke 继续验证 Cursor provider。

#### script:
1. 更新原生 App smoke、项目静态检查和验证文档，固定第九页、来源数量及 API 订阅未配置的空数据契约。

## v0.6.1 - 2026-08-17

#### optimization:
1. [PR #120] 优化主窗口与状态栏的 Provider 切换体验：复用目标 Provider 的已知概览与今日用量快照，允许独立页面先于完整 Overview 加载，并在刷新期间保留可用数据
2. [PR #120] 优化 Cursor Provider 本地 snapshot 查询：进程内共享已提交快照，将本地扫描与 Dashboard 更新改为后台 single-flight 刷新，成功提交后失效缓存并发送统一 query invalidation

#### bugFix:
1. [PR #120] 修复状态栏概览仍等待不展示的 invocation/project 查询导致首屏延迟的问题，并补齐 Provider 切换、快照复用和刷新竞态回归覆盖

## v0.6.0 - 2026-08-17

#### feature:
1. [PR #117] 新增 Cursor Provider 支持，接入本地认证、Dashboard 查询、月度额度与会话元数据持久化，并贯通 Go Helper、Core RPC、原生 macOS 展示和状态栏摘要
2. [PR #117] 完善额度运行时生命周期、查询聚合、本地化文案、设计说明与发布前验收脚本，保留内容无关和本机隐私边界

## v0.5.4 - 2026-08-13

#### bugFix:
1. 修复 Wham 7 天窗口首次出现非零用量但继续沿用相同 `reset_at` 时，provisional 状态未结束，导致下一次真实重置把上一周期证据错误归入当前 generation、趋势线失真的问题；`quota-arbiter-v8` 在首次正用量处锚定周期，并通过启动投影重建从不可变原始观测恢复既有历史

## v0.5.3 - 2026-08-12

#### optimization:
1. 优化概览页年度 Token 活动刷新：新增 token-only Usage 查询与 v21 覆盖索引，按 IANA 本地自然日直接聚合 token，避免每 30 秒加载全年逐事件明细和无用的价格、模型拆分

## v0.5.2 - 2026-08-09

#### bugFix:
1. 修复额度节奏图在同一额度代际发生重置后历史周期的起点裁剪，并移除图表边界上的重复竖向网格线，保留边界百分比标签

## v0.5.1 - 2026-08-09

#### bugFix:
1. 修复正式发行包的 Sparkle build number 回退和固定 appcast 未同步问题，恢复 stable 与 preview 频道的单调递增更新序列，并补齐 v0.5.1 exact ZIP 签名与更新源

## v0.5.0 - 2026-08-09

#### feature:
1. 概览页新增调用画像，按当前概览范围并列展示 Tool 与 Skill Top 5、调用摘要和悬停详情；两列独立缩放并保留 unknown 与非 Token 归因边界，可一键进入同范围、全部来源的完整调用统计

## v0.4.1 - 2026-08-09

#### bugFix:
1. 修复在线额度来源在认证或响应 schema 连续失败后永久停更，以及系统睡眠期间在途请求被误记为超时的问题；所有非禁用失败改为 30 分钟封顶的持续退避，sleep 先取消并 drain 额度任务且不累计失败，wake 恢复同一 Home generation 后继续刷新
2. 修复 Codex 主动重置 7 天额度后，Wham 零用量阶段持续前移的 `reset_at` 被误判为多个空周期、挤掉真实上一周期趋势的问题；`quota-arbiter-v7` 将同一 provisional 阶段及首个非零用量归并为一个 generation，节奏查询统一采用仲裁后的 `window_generation`，保留未完整消耗的上一周期且不将其计入完整历史基线

## v0.4.0 - 2026-08-07

#### feature:
1. 新增工具调用与技能活动统计页，贯通 Codex Home 脱敏索引、Core RPC、Go 查询聚合和原生 macOS 展示；区分结构化事件与命令检测来源，保留 unknown 结果语义，并补齐工具失败、技能加载、趋势和隐私安全边界

## v0.3.6 - 2026-08-05

#### bugFix:
1. [PR #109] 修复重置卡触发周窗口换代后的 provisional reset 纠偏，要求同来源连续稳定确认并隔离上一代 jitter、provisional alias 与窗口角色切换；Reset Credits 只陈述当前库存，区分 unknown 与 known-zero，Proto 旧字段保留原 tag 并标记 deprecated

## v0.3.5 - 2026-08-05

#### bugFix:
1. [PR #108] 修复主窗口隐藏或关闭后重新打开时回到默认概览页的问题，保留用户当前所在页面；显式打开概览和设置仍分别进入对应页面，并增加导航回归测试

## v0.3.4 - 2026-08-04

#### bugFix:
1. 修复额度服务端用量回升或 Wham 7 天窗口 `reset_at` 小幅修正时，当前与历史趋势被整体判为无效的问题；`quota-arbiter-v5` 原样保留同来源、同周期内的合法用量变化，并将 Wham 7 天 reset 容差限定为固定锚点内 120 秒，其他窗口继续保持 5 秒；趋势图补齐周期起点和上一周期端点，只为两个周期的末点着色，并隔离本周期与上一周期的 Chart series；后端按相同值平台区间保留首尾，替代均匀 96 点抽样，避免丢失真实双向跳变

## v0.3.3 - 2026-08-03

#### bugFix:
1. [PR #105] 移除概览页年度热力图和 Token 活动图的悬停描边，避免悬停时出现额外边框
2. 修复额度节奏图的理想参考线与图例表达，区分当前周期、历史中位数和理想节奏，并增加几何回归测试

## v0.3.2 - 2026-08-02

#### optimization:
1. [PR #104] 将概览页年度热力图和星期小时热力图收敛为 Canvas，统一网格命中与无障碍顺序，降低滚动期间的 SwiftUI 状态开销并补充确定性测试

## v0.3.1 - 2026-08-02

#### bugFix:
1. [PR #102] 修复英文界面下额度节奏比较参数顺序变化导致的崩溃，并增加回归测试

## v0.3.0 - 2026-08-01

#### feature:
1. [PR #101] 补全中英文界面、侧栏和 Token 单位本地化，增加语言偏好与 locale 传递，并提供中英文 README

#### note:
1. [PR #101] 将 Go 指令更新到 1.26.2，并同步更新开发与验证文档

#### script:
1. 将 stable 默认发行策略调整为 `unsigned`，保留 ad-hoc 资产完整性、Sparkle、signed tag、Release、appcast 和公开读回门禁

## v0.2.2 - 2026-08-01

#### bugFix:
1. [PR #100] 修复额度成功恢复后 `auth_required` 状态下的 Reset Credits 未在下一调度周期唤醒的问题；分离额度与重置次数的刷新状态、错误提示和任务键，并为真实 HTTP 401/403 提供有限恢复窗口，本地缺少凭据时继续保持 `auth_required` 暂停

## v0.2.0 - 2026-07-31

#### feature:
1. [PR #98] 新增配额节奏中心及对应 Core RPC，按独立额度窗口聚合周期进度、近期消耗节奏和粗粒度耗尽时间预测，并让主界面与状态栏共享结果；无有效消耗数据时明确不预测

#### bugFix:
1. 更新 OpenAI API Standard 内置价格快照，将 `gpt-5.6-terra` 调整为 `$2.00 / $0.20 / $12.00`、`gpt-5.6-luna` 调整为 `$0.20 / $0.02 / $1.20`；新目录按验证时间 append-only 生效，后续成本折算使用新价且不改写此前历史

## v0.1.0 - 2026-07-30

#### feature:
1. [TOO-243] 完成 Go、Wails3 与 Vue 3 工程骨架初始化，固定前后端依赖、generated bindings 与 macOS 15 arm64 开发构建入口
2. [TOO-244] 新增 macOS 15+ thin arm64 应用 Bundle、冻结图标、ad-hoc 签名与单顶层 ZIP 打包验证闭环
3. [TOO-246] 新增 SQLite WAL 连接面、有界单写队列、独立只读池与应用 drain/close 生命周期，固定私有路径权限、authoritative cancellation 和可判定错误语义
4. [TOO-247] 建立 Session、Turn、Usage 六表 STRICT 事实与投影 Schema、原子 bootstrap 和 typed repository，固定来源 generation/offset 幂等、finality 与 unknown/null/真实零语义
5. [TOO-248] 建立 Source、Job、Health 与 Pricing 七表 STRICT 运行事实 Schema、原子 bootstrap 和 typed repository，固定 interrupted-only 恢复、健康生命周期与有限分类、不可变价格版本及敏感内容持久化边界
6. [TOO-249] 重构 SQLite 持久层为 Pure Go GORM adapter，新增版本化 migration、WAL 一致性备份与恢复、目录持久化发布及跨 core/runtime typed WriteUnit 原子事务
7. [TOO-250] 新增固定 24 小时运行数据保留、低优先级有界 maintenance 写入、append-only v2 查询索引与异常退出恢复集成矩阵，保证 GORM Pure Go Store 可分批清理并保留长期事实和恢复血缘
8. [TOO-251] 新增基于 confirmed root FD 的 Codex JSONL 文件发现、有限前缀 fingerprint 与 confirmed-home 范围内的两阶段来源对账，安全识别新增、增长、截断、移动、替换、删除和不可读状态
9. [TOO-252] 实现有界增量 JSONL Parser 与显式 Turn lifecycle，输出 allowlisted session/turn/nullable usage、content-free diagnostics 和完整恢复 checkpoint，支持坏行续读、乱序事件及跨重启确定性恢复
10. [TOO-253] 实现增量索引的原子 checkpoint、generation 重建与幂等事实提交，支持 append、retry、truncate、replace 和 crash 恢复，并保证 GORM Pure Go SQLite 下 offset 不越前、旧快照原子切换及跨 Session usage 隔离
11. [TOO-254] 新增可解释、可重算的 Session、Project、Model 隐私归因与 schema v4 历史回填，固定路径摘要身份、模型别名、冲突/非法语义和不含绝对路径的安全查询投影
12. [TOO-255] 新增有来源的版本化 exact-only API 价格目录、整数微美元 Turn 成本和可原子重算的 Session/全局/Project/Model 日聚合，固定 unknown/partial、时区日界、持久化后严格对账与旧 generation 回滚语义
13. [TOO-256] 新增 append-only Session Index Repair 的零写入 dry-run、精确确认、数据库与索引双备份、受控 correction 和写后对账，固定 Store/index 漂移与本地不支持行的 fail-closed、原子 terminal success、审计失败及重新 dry-run 恢复语义
14. [TOO-257] 新增确认前 metadata-only Codex Home 探测与版本化私有 Onboarding preferences，固定三来源路径规范化、physical identity 与结构竞态 fail-closed、显式隐私确认、并发取消、重启及 durability-unknown 恢复语义
15. [TOO-258] 新增版本化 typed Preferences、v1 原子迁移与单 Codex Home 切换协议，固定 private CAS/execution lease、显式数据策略、Home generation fence、并发 owner、bootstrap journal 与取消/崩溃恢复语义
16. [TOO-259] 新增 Discover、Fast Bootstrap、History Backfill 与多 pass Reconcile 四阶段可恢复首次索引，固定 schema v6 typed plan、confirmed Home 读取、权威 source checkpoint、generation admission/Drain 和 fresh reconcile 闭合语义
17. [TOO-260] 实现持久 Live/Backfill 双队列与协作式 ScanBudget，固定实时优先与历史公平、单重型 owner lease、真实 IO 预算、可观测 cycle 及跨崩溃 target 恢复语义
18. [TOO-261] 实现持久暂停续传、休眠唤醒、来源对账与故障恢复状态机，固定 Home generation fence、可取消有界退避、typed 用户动作、应用事件串行化及 target/cycle 原子恢复语义
19. [TOO-305] 重构 scheduler 周期唤醒为 robfig/cron v3.0.1 每秒 trigger，固定重叠跳过、首错 fence、panic 脱敏、Stop drain 与持久调度状态边界
20. [TOO-262] 新增本地 Codex JSONL quota observation 的严格解析、物理 source provenance、GORM Pure Go schema v9 持久化与 coalesced replay receipt，固定 partial window、schema drift、文件替换、checkpoint rollback 和隐私边界
21. [TOO-263] 新增受控 Wham quota 客户端、内存凭证租约与 GORM Pure Go schema v10 原子记录，固定 exact-key/null/partial 校验、禁止 redirect、七类失败、短重试和 last-known-good 语义
22. [TOO-264] 建立可重建的 quota 窗口代际校验与 Local/Wham 可信仲裁投影，隔离异常、旧代际和冲突 observation，保留 last-known-good 与完整 evidence 解释
23. [TOO-265] 新增只读 Reset Credits 事实与动态汇总、可信 quota reset 计算和 robfig cron 驱动的持久刷新退避，固定 Retry-After、60 秒手动节流、claim generation fence、崩溃恢复与迟到 attempt 隔离语义
24. [TOO-266] 新增单 SQLite snapshot 的 Quota Current 只读查询合同，稳定组合窗口、来源、可信 reset、Reset Credits 与刷新状态，固定 null/真实零、last-known-good、冲突解释、投影恢复和敏感 identity 隔离语义
25. [TOO-306] 装配在线 Quota 与 Reset Credits 应用运行时，新增 confirmed Home 调用期凭证租约、崩溃 journal 恢复、local/quota generation drain 与 lifecycle、settings、manual、shutdown 闭环
26. [TOO-267] 建立版本化 `query-v1` 公共查询契约，统一有界分页、allowlist 排序筛选、IANA/DST 本地日转 UTC、JavaScript 安全整数、unknown/真实零及 content-free 错误与 partial/unavailable 语义
27. [TOO-268] 新增 active 成本账本驱动的日周月 Usage/Cost 趋势与 Session/Project 有界查询，固定安全归因、opaque cursor、unknown/真实零、partial 降级及 pricing evidence 对账语义
28. [TOO-269] 新增 Quota、Source、Job、Health 与 Settings 只读查询，固定 GORM 单快照分页、敏感字段裁剪、来源单侧 partial、有限 recovery action 与 JavaScript 安全数值语义
29. [TOO-270] 新增唯一 allowlist Wails 查询 façade 与生成式 TypeScript DTO/枚举/错误契约，装配真实 Usage、Quota、Runtime 与共享 Preferences 查询，固定可取消调用、panic 脱敏和失败生成不覆盖既有 bindings 的门禁
30. [TOO-271] 新增版本化 typed Wails 失效事件与 13 项 Vue Query 缓存契约，固定 durable commit 后通知、有限无事实 payload、事件风暴合并、丢失事件有界重取、唤醒全量恢复及卸载清理语义
31. [TOO-272] 建立 Liquid Glass 语义 token、可拖拽 Wails 应用壳、六项导航与 zh-CN i18n 基础，新增 Button/Card/Table/Empty/Error/Skeleton 共享组件及材质、对比度、动效和辅助技术降级语义
32. [TOO-273] 新增真实概览页面与异步 ECharts 趋势图，支持本地日范围、额度与 Reset Credits 新鲜度、Token 构成、API 等价成本、每日明细、近期活动及索引健康的独立 loading/empty/partial/stale/error 语义
33. [TOO-307] 新增 Session 详情的 content-free Turn usage/cost 有界时间线，固定 AEAD opaque cursor、安全归因、active/complete、unknown/真实零、priced/unpriced、Store 跨重启分页及完整页精确/截断页下界对账语义
34. [TOO-274] 实现 Sessions 的可恢复筛选与稳定分页、generated DTO 列表/详情及无正文 Turn 用量成本时间线，补齐安全错误恢复、隐私、键盘焦点、跨日查询和 macOS 原生视觉验证
35. [TOO-308] 新增 Project 精确 Session 数、30 日趋势及 Session/Model 贡献双页查询，固定 GORM 单快照对账、active generation 绑定 AEAD cursor、unknown/NULL 稳定分页与内容无关隐私边界
36. [TOO-275] 实现 Projects 聚合、置信度筛选、稳定分页与详情下钻，支持本地日范围、日级趋势及 Session/Model 贡献，并固定跨日 cursor 隔离、安全错误恢复和不暴露项目路径的隐私边界
37. [TOO-276] 实现 Quota 来源、仲裁与 Reset Credits 页面，展示可信窗口、Local/Wham evidence、冲突与失败状态，新增受节流的双来源手动刷新，并固定 unknown/真实零、不可信重置倒计时及敏感 identity 隔离语义
38. [TOO-277] 实现本机状态与 Settings 页面，新增有限运行控制、Home 两阶段切换和 Session Index Analyze-only 检查，固定局部 unavailable/stale、危险操作确认、权威缓存失效、并发 latest-plan 与敏感路径隔离语义
39. [TOO-278] 统一六页面的有限全局状态、route 错误恢复、缓存事件恢复与键盘焦点语义，补齐局部 partial/live region、危险操作 modal 隔离、平台辅助功能降级和可审计视觉回归证据
40. [TOO-279] 新增 Pure Go GORM runtime metrics 采集与单快照 Job、Scheduler、Source 低基数事实，使用 gopsutil 和 robfig cron 提供 30 秒/5 秒采样、24 小时完整序列、查询延迟与 dropped 恢复语义，并以持久 resume-consumed 标记防止 interrupted Job 在 retention 后错误复活
41. [TOO-280] 新增 typed Health Evaluator、schema v14 有限健康事件与 robfig cron 周期评估，固定持续窗口、暂停/休眠 lane 抑制、唯一优先级、精确事件所有权、原子 observe/resolve/reopen 和 stale projection 语义
42. [TOO-281] 实现 runtime、已解决健康事件、已完成 Job 与来源尝试的固定 24 小时 GORM 分批清理，新增低优先级 PASSIVE WAL checkpoint 和 robfig cron 启动补跑、小时周期、有限退避及运行投影，保证引用保护、取消重算、实时读写优先和应用关闭隔离
43. [TOO-282] 接入七组件 Health Projection 只读查询、主导航健康摘要与唯一全局 Banner，固定权威优先级、影响原因时间、有限恢复入口、缓存失效重取、上次可信和查询失败语义
44. [TOO-283] 新增最近 24 小时 Data Health 二级页面与只读查询，展示七组件健康、current/open 优先的任务事件、CPU/RSS/DB/WAL/磁盘/队列趋势，并固定有限安全恢复、独立评估时间、键盘焦点和敏感信息隔离语义
45. [TOO-287] 新增 macOS AppKit 原生动态额度状态项，按真实 Quota window 自动显示本周单行或 5 小时/本周双行，固定可信、陈旧、冲突、不可用、真实零与独立健康升级语义，并提供主线程安全更新、事件合并、最后可信降级和完整辅助功能标签
46. [TOO-288] 新增 420×760 冻结版 Popover，复用主线程安全的原生状态项 click/anchor 动态展示真实额度窗口、Reset Credits、今日 API 等价成本和最近会话，固定局部查询降级、隐藏取消、缓存保留、持久主窗口跳转及缺失 5 小时窗口不显示占位的语义
47. [TOO-289] 新增 AppKit 原生右键菜单与 typed 窗口命令，支持隐藏/最小化主窗口激活、有限页面深链、双来源权威刷新、原生 About 及 fail-closed shutdown/drain，并固定 `Cmd-W` cancel+hide 生命周期
48. [TOO-290] 新增 AppKit display/Space/wake/appearance typed observer 与有界 Popover 恢复，完善原生状态项实时辅助标签、键盘焦点、Escape 关闭、跨屏 point 坐标 clamp 和 observer/callback 释放，并提供隔离平台事件与 packaged accessibility 回放
49. [TOO-291] 新增 Sparkle 2.9.4 原生 Adapter、typed 更新状态机与应用生命周期装配，固定主线程回调、取消/进度/错误语义、受审 framework 供应链 pin，以及 arm64 Bundle/ZIP 的内嵌、rpath、版本与签名验证
50. [TOO-292] 实现默认每小时的 robfig cron 更新检查、连续失败有界退避与 Settings 更新交互，支持真实版本摘要、签名、进度、下载确认、取消、跳过和稍后，并固定 Sparkle choice、wake、事件合并及等待安全安装的边界
51. [TOO-294] 实现 Quit 与 Sparkle Install 共用的安全关闭状态机、scheduler/Wails admission fence、SQLite 有序关闭和单实例 wake/takeover，固定 timeout 后后台 drain、失败阶段可观察、final reply 恰好一次及崩溃锁回收语义
52. [TOO-295] 实现 migration startup gate 与只读恢复服务图，新增私有备份摘要冻结、可取消重试和二次确认恢复、content-free 审计告警及 SQLite 在线保全与原子文件交换，固定失败不推进版本、canonical path 不缺失和唯一副本不覆盖语义
53. [TOO-296] 建立显式本地发布流水线与真实 Sparkle N-1 升级矩阵，覆盖 Ed25519 签名、替换重启、schema 迁移、坏签名、离线、information-only、migration failure 回滚、恢复态安全安装及 HOME/PID 零残留门禁
54. [TOO-300] 建立统一隐私与敏感字段审计合同，以 synthetic canary 验证 parser、GORM Pure Go SQLite TEXT/BLOB、备份与公共投影，冻结 generated DTO、进程内缓存、启动日志、可编辑设计源、视觉证据和 packaged App regular/symlink 边界，并以独占 lease 保证只清理本轮产物
55. 将 Go 运行时迁移为经认证的 `grpc-go` + Protobuf Unix Domain Socket Helper，冻结 34 项 Core RPC、失效订阅与迁移恢复合同，并移除 Wails、Vue、Go AppKit 与 Sparkle 运行面
56. 重做原生 macOS 状态栏额度摘要，提供 A 基准圆环、B 缺口圆环、D 仪表弧三种可切换样式，按真实额度窗口显示 remaining 与严格同周期 Token，并将旧电池、倒计时、双条和纯圆环偏好迁移到默认 A
57. 将原生 Popover 的最近会话替换为周额度周期项目 Token Top 5，独立绑定通用周额度精确 UTC 范围，并在分页前排除未归类的“其他”项目
58. 将配额页每日 Token 趋势改为真实模型日明细堆叠柱，新增中文数量级纵轴与鼠标悬停详情；模型合计无法与当日总量对账时仅展示总量并明确标记明细不可用
59. 将原生 macOS 版本提醒升级为 Sparkle 2.9.4 应用内更新：stable 与 prerelease 共用带 channel 的签名 appcast，发行 Bundle 内嵌 Framework、HTTPS feed 与 Ed25519 公钥，Swift 在用户确认安装前以 `client_restart` 安全关闭 Helper，只有 clean drain 才允许替换重启；同时新增带 `/Applications` 拖拽入口的首次安装 DMG、exact GitHub Release ZIP 签名、双资产 SHA-256、密钥匹配、全局 build number 与发行包读回门禁
60. 新增原生 macOS“登录时启动 Codex Pulse”设置，以 `SMAppService.mainApp` 的系统状态作为唯一真相，支持注册、取消、待系统批准、外部状态漂移刷新和稳定错误提示
61. 在原生“额度与用量”页新增当前 OpenAI API 模型参考价格：Go Helper 通过独立版本化 RPC 返回 exact-only 完整目录，Swift 以默认可见的原生四列表格展示 `gpt-5.3` 及后续有效模型的输入、缓存输入和输出费率，旧 `gpt-5` / `gpt-5.1` / `gpt-5.2` 家族不进入展示，无后缀 `gpt-5.6` 作为 `gpt-5.6-sol` 的官方 alias 也为避免重复而隐藏，但价格仍保留用于历史成本折算；同时保留官方来源、订阅账单边界及 unknown/真实零语义

#### optimization:
1. [TOO-285] 完善 AppIcon、ICNS 与 Tray Template 资产闭环，新增冻结源校验、严格灰阶 1x/2x 派生、macOS bundle/ZIP 资源读回及可重复导出与 live smoke 证据
2. [TOO-298] 优化首次全量索引的 GORM 有界批量冻结、1MiB 读取与分阶段 quota 投影，使用增量 evidence 写入保持首屏后 quota 持续可查询；单次约 6.55GB 真实 Home 样本首屏约 36.4 秒、full bootstrap 约 18.08 分钟，正式阈值与后半程 arbitration 读放大优化留给 TOO-299
3. [TOO-299] 优化首次初始化为生产幂等入队、4MiB 读取、schema v15 quota 过滤与排序索引及增量投影读回，并在 robfig cron 的零 yield cycle 间连续推进且保留 live 抢占和 mutable Home final reconcile；约 6.56GB 真实只读 Home 三轮首屏 p95 约 38.4 秒、full bootstrap p95 约 15.3 分钟，资源、查询、隐私和清理门禁均通过
4. 退役 repo-local harness 控制面、计划状态模板和重复 review gate，保留产品测试并将本地开发、PR/CI 与真实 Home 验收拆分为独立验证入口
5. 优化原生 macOS App 首次窗口为优先 `1440×900` 内容区并按当前屏幕可见区域约束居中，避免概览被侧栏覆盖；统一剩余额度进度条为健康绿色、预警黄色和紧急红色，stale/suspicious 的 last-known-good 继续按剩余量着色并用独立状态点标记可信度，未知或不可用数据保持系统灰色
6. 将菜单栏 Popover 的常规高度由 `640 pt` 增至 `680 pt`，并在紧凑屏幕按可用高度回落，增加首屏可见内容且避免越出屏幕
7. 优化额度重置展示，在相对倒计时之外补充本地时区的具体恢复时间点，降低跨天窗口的理解成本

#### bugFix:
1. [TOO-242] 修正 Wails3 版本探针未捕获 stderr 且未保留 CLI 退出状态的断言，避免 post-merge 验证稳定失败或误报成功
2. [TOO-309] 修复 Tray 与 Popover 在 5 小时额度无有效值时仍显示占位行的问题，隐藏 null primary 且保留真实 `0%` 与后续动态恢复
3. [TOO-310] 修复更新跳过与稍后操作先消费 Sparkle choice、后写偏好造成的半成功窗口，以既有 skip/snooze 偏好承载 durable intent，新增不确定写入读回与启动/available 自动 reconcile，保证存储失败不丢失当前更新且 native failure 可跨重启恢复
4. 修复通用额度与模型专属额度同周期时显示成相同“7 天”的问题，解析 `additional_rate_limits` 的 `metered_feature/limit_name`，经 schema v19、Core Proto 与 Swift presentation 保留额度身份，并让状态栏稳定优先通用额度
4. [TOO-298] 修复真实 rollout 的 session-local turn ID、quota 事件时间回退与重叠 active turn 兼容性，保持 source offset、事实引用和 SessionCurrent 的严格一致性
5. [TOO-302] 修复真实 N-1 升级 fixture 停留在旧 schema v13→v14、rollback marker 可被重建和 helper/进程清理失败被忽略的问题，改为当前 v14→v15 migration、权威事实读回与可传播的 identity-checked cleanup
6. 修复原生 Popover 最近会话按 Token 而非最近活动排序、轻量 Session API 等价成本恒为 unknown 的问题，复用 model/token/pricing catalog 口径返回会话成本，并将剩余未知值改为明确文案
7. 修复轻量索引中“其他”项目列表可见但详情用 `project_id` 过滤后必然查不到、以及大项目 Session 分页 cursor 缺失 generation 导致详情 unavailable 的问题；内部详情改按稳定 `dimension_key` 查询，并用 metadata/token-scan 代际约束 opaque cursor
8. 修复模型专属额度选中无名称的 Local observation 后泄露内部 `limit_id` 的问题，从同额度最新 accepted observation 补全 `limit_name`，并在名称仍不可用时回退为“模型专属额度”
9. 修复 7 天滑动额度在旧 reset 尚未到期时已重置、但更晚 `reset_at` 被误判为 `reset_regression` 的问题；以 `quota-arbiter-v2` 接受通过时长与时钟校验的新代际，继续隔离同 reset 的 used 回落和向过去移动的 reset
10. 修复原生 macOS preview 发行包只保留可执行文件 linker ad-hoc 签名、导致整个 App bundle 严格验签失败且 Gatekeeper 不提供“仍要打开”的问题；改为 inside-out ad-hoc 签名，并在打包前和 ZIP 解压后读回完整签名
11. 修复首次安装缺少 runtime preferences 时 Helper 不会绑定任何数据源、界面持续显示空数据的问题；默认 `${CODEX_HOME:-$HOME/.codex}` 现在经过 metadata-only probe 与 path/device/inode 二次校验后自动持久化，额度与重置额度采集默认开启，已有或自定义 Home 仍保持不覆盖与显式切换确认
12. 修复 Swift production 构建使用 `-gnone` 时多条 async 路径触发 task-stack 逆序释放并以 `freed pointer was not the last allocation` 终止的问题；改用最小 line tables 编译后再 strip 调试段，继续以 C prefix map 与最终二进制扫描阻止本机路径泄漏，并在发行打包前以同一 production 编译参数运行 App 回归测试
13. 修复从 Finder 启动时系统最小 `PATH` 找不到 Codex CLI、导致 Helper 在创建 CoreService socket 前退出的问题；App Server 现在解析受控的绝对可执行路径，并将首次 metadata 不可用降级为可观察、可重试的局部失败
14. 修复 Wham 同一逻辑额度的 `reset_at` 在数秒内抖动时被误判为 `reset_regression`、进而让状态栏整体丢失余量颜色的问题；`quota-arbiter-v3` 将不超过 5 秒的向后抖动归一到该代际最大 reset，仍严格隔离超过边界的回退，并让状态栏以余量色和可信度状态点分别表达数值与数据状态
15. 修复时段活动图横轴标签在紧凑宽度下重叠的问题，按可用空间稳定控制标签密度

#### note:
1. [TOO-242] 固定 Wails3 `v3.0.0-alpha2.117` 与 macOS arm64 工具链能力基线，补充可复现 runbook、平台 adapter 边界和依赖升级准入规则
2. [TOO-297] 冻结 v0.1 全链路验收矩阵、证据责任与失败重测规则，并新增逐场景完整性 gate 和六类负向回归

#### script:
1. [TOO-245] 新增本地与 GitHub PR CI 共用的统一验证入口、项目约束负向检查和 macOS 15 arm64 clean-state gate
2. [TOO-284] 新增 macOS arm64 资源开销与 synthetic 故障注入 harness，机械校验 application collector duty、查询延迟、RSS、WAL 及权限、磁盘、锁、坏行、网络、休眠和进程中断恢复矩阵
3. [TOO-286] 新增锁定 Wails3 版本的 Tray、附着窗口与 NSStatusItem 能力探针，真实验证 template、左/右键菜单、窗口生命周期及几何读回，并冻结 AppKit adapter 缺口与 fallback
4. [TOO-293] 新增 Sparkle 2.9.4 EdDSA 本地发布工具链，支持 stdin 私钥签名 arm64 ZIP、纯文本 release notes、appcast 与审计 manifest，并通过内核独占锁、原子目录交换、先验签后解压及失败注入固定秘密隔离和旧产物保留语义
5. [TOO-298] 新增显式 opt-in 的真实 Codex Home 只读验证器，使用隔离 Pure Go GORM SQLite 闭环验证 bootstrap、UTC 成本账本、公共查询、quota、Tray、隐私扫描与安全清理
6. [TOO-302] 新增显式 opt-in 的 M11 更新恢复验证入口，聚合更新选择、安全 drain、单实例接管、磁盘/只读/备份故障、全相关包 race 与真实 Sparkle 五场景，并绑定逐场景提交版证据
7. 新增原生 macOS arm64 preview 发行构建入口，注入统一 App/Helper 产品版本，校验 production Bundle 元数据、macOS 15 最低版本、ZIP 单顶层结构与 SHA-256；普通 App 启动改用用户级私有持久 runtime，development smoke 继续显式使用隔离临时目录
8. 将 stable channel 与 macOS 发行信任等级拆分，允许在用户显式授权、Gatekeeper 风险披露和 Sparkle 更新密钥可用时发布 `unsigned stable`，同时保留 signed-notarized 可信分发门禁
9. 为经明确授权跳过测试的 unsigned stable 增加 `--skip-app-tests` 构建开关，默认发行构建仍执行 production App 测试，资产机械完整性检查不受影响
