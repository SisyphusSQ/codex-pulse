# TOO-769 中心模型容量验证

## 当前交付范围

预测算法仅在 `server/internal/quotacapacity`，Core 无预测 RPC，macOS / Windows 无预测 UI、状态或调用。Helper 保留事实采集与 Reporting。中心 `/quota` 选中账号的最后一个内容为“模型额度容量预估”，默认收起，展开才请求。

Codex 仅7个目标型号：GPT-6 Astra、Sol、Luna，GPT-6.1 Sol、Terra，GPT-6.2 Astra、Sol。AGY 使用当前账号 `clientModelConfigs`，有明确官方成员声明与档位映射时按共享池和5h/周窗处理；无声明时保留模型自有额度，不用名称或相同比例分池。Cursor/Grok 不返回预测行。

主口径为整窗100% Token / API 等价值，当前剩余为辅。实测优先，参考估算必须有同池已校准预算；价格不能代替预算。倍率没有实测基准时为空；耗尽保留已知整窗容量，剩余为0。独立 Credits 按当前余额计算，不混入订阅窗口。

## 聚焦验证入口

- 中心：在 `server/` 运行 `go test ./internal/quotacapacity ./internal/service/quota_srv ./internal/service/reporting_srv ./internal/repository/mysql/quota_repo ./internal/repository/mysql/schema_repo`。
- Helper 与协议：在根目录运行 `go test ./api/codexpulse/reporting/v1 ./internal/reporting`；本机存储仅运行 `go test ./internal/store -run 'Test(Capacity|.*AGYCapacity)'`，AGY采集器运行相关 QuotaCollector 测试。新本机v43为追加脱敏模型事实表，历史migration不变。
- Web：在 `server/web/` 运行 `npm run typecheck`，以及 QuotaCapacity / Quota / ReviewApp / reviewApi 的聚焦 Vitest。检查折叠区是详情最后一个内容、默认收起、点击可展开收起、整数精度、独立未知、账号/设备筛选。
- Proto生成检查应确认Core contract与主线一致；预测算法不得被Helper/App导入。中心schema v13使用临时SQLite验证，并核对MySQL DDL结构。

## 完整页面验收

[完整账号 Storybook](http://127.0.0.1:6007/?path=/story/too-769-capacity-accounts--account-page) 复用正式 `QuotaAccounts` 页面。展开账号末尾容器，检查完整账号上下文、模型行主次、窗口标签、实测/参考标识及Credits。再检查AGY和390px故事。所有故事标明合成样本，所有API请求由适配器截获，不连接真实中心。

## 实际验证边界

聚焦验证输出位于忽略目录 `.artifacts/too-769/`。本轮不运行 `make verify` 或全仓race长测；未执行实际MySQL/SeekDB迁移、部署、签名、公证或发布。Storybook只能证明集成和渲染，不能证明真实账号预测准确率。

此前三端实现阶段的原生App构建/Windows构建结果不作为本轮中心算法准确率证据；此前真实Home smoke的 session_detail/core_unavailable 失败也不改写为通过。当前算法需要持续累积可信消费区间。AGY没有共享预算或明确时长的来源仍显示待校准或模型额度窗，不伪造5h/周窗。

## 本轮已取得的证据

- Reporting协议与导出测试通过；AGY当前模型元数据可持久化并进入同一已确认账号的上报批次。
- 中心算法、quota/reporting服务、quota repository与schema聚焦测试通过；追加AGY链路测试验证未发布不能训练、发布后得到模型整窗容量、不同账号和设备不继承目录或结果。
- Web聚焦40项通过；后续预览文案和AGY夹具调整的20项复查通过，TypeScript和Ant Design检查通过。
- Helper/Core/App受影响Go包编译通过，架构检查及Go/Swift Proto生成检查通过；原生预测和专用Core RPC源码无残留。
- 官方iab浏览器已查看完整账号页和390px成稿，确认容器处于账号详情最后，展开/收起及主次数字可读。Storybook为合成数据，未冒充真实中心或真实预测准确率。

补充验证：本机 v42 → v43 迁移保留原配额数据的测试通过，正式 Web 构建通过；5h / 周窗在同一模型下保持独立容量的展示测试通过。AGY 最终故事只显示当前两个模型自身的额度，不再复制到各个池。

## 2026-12-07 真实账号复查

[真实账号验证结果](too-769-real-accounts.md)：15个大压缩归档全部恢复，346个Codex会话完整索引；AGY空备用摘要库问题修复，45个会话消费覆盖恢复。Codex七个目标型号已产生真实容量，两种实测校准、五种参考估算，14项整窗/剩余数学关系与63项隔离断言通过，HTTP鉴权符合契约。AGY仍缺少足够的模型额度变化和纯消费区间，容量保持待校准；尚未验收样本外预测准确率。本机真实账号页使用独立中心与私有App，正式上报设置不变。

## AGY 参考估算补齐

算法 v3 增加小样本费用比及带显式依据的参考预算情景。检查 `reference_budget` 必须同时显示“示例预算假设，非官方额度”和纯输入价格依据；假设5h $150、周 $600不能当作官方额度或跨池借用预算。真实账号20个当前型号、2个官方组、4个窗口产生40行容量，其中28行自动使用同池小样本费用比、12行仍为示例预算；80项整窗/剩余比例、12项假设与价格换算、90项身份/池/设备控制通过。检查滚动保留区间后仍能使用最新同源完整声明升级估算，不拼接相互覆盖的旧代次。缺少reset时保留0，并在界面提示重置时间未提供。详见真实账号报告后续记录。

## TOO-779 上报性能验收

基线为 v0.21.0 / `6c6311e9`。两版在 sqmc03（Apple M4 Pro，Go 1.27.4）串行使用相同合成夹具。夹具包含 128 个会话、61,440 条活动代 Token 记录和 5,120 条可归属消费事实。

| 场景 | 基线 | 优化后 | 变化 |
| --- | ---: | ---: | ---: |
| Codex 容量检查，输入无变化，单次 CPU 时间中位数 | 233.213 ms | 0.525 ms | 444.39 倍，CPU 时间减少 99.77% |
| Codex 容量检查，输入无变化，单次耗时中位数 | 169.567 ms | 0.363 ms | 467.23 倍，耗时减少 99.79% |
| Codex 容量检查，从空缓存重算，单次耗时中位数 | 168.478 ms | 91.034 ms | 1.85 倍，耗时减少 45.97% |
| 完整上报循环，18 轮回放，进程用户态与内核态 CPU 时间中位数 | 11.231 s | 2.540 s | 4.42 倍，CPU 时间减少 77.38% |

重复检查的分配量从约 140.7 MB/op 降至 71.7 KB/op。完整回放包含真实导出器、SQLite、上报队列和回送 receipt 的本机 HTTP 接收端。两版各有 141 次上传，交付相同的 128 个会话、5,120 条账号窗口事实及同一份容量证明。账号窗口事实 ID 集合摘要与容量证明摘要一致。请求快速续跑的轮次从 16 降至 8。

容量基准入口为 `go test ./internal/store -run '^$' -bench '^BenchmarkCodexCapacityEvidence$' -benchtime=900ms -count=5 -benchmem`。测旧版时，把同一份 `internal/store/capacity_test.go` 放入基线源码后执行同一命令。CPU 复测在每次预热后连续调用 24 次容量检查，用 `getrusage` 记录进程用户态与内核态 CPU 增量，取五次运行的中位数。完整循环回放取三次运行的中位数。回放源码、夹具生成器及原始输出位于本机忽略目录 `.artifacts/too-779/`。

容量检查大于 100 倍的判定使用同夹具的基线 CPU 时间中位数除以优化后中位数。

sqmc03 的真实 Codex Home 对照使用同源索引快照、独立私有 runtime 和本机回执端。整段记录包括 Helper 的用户态与内核态 CPU。空闲 90 秒降低 81.27%，持续使用 90 秒降低 61.75%，512 个会话补传降低 79.73%。按这组固定工作量合计由 260.98 降至 67.94 CPU 秒，降低 73.97%，为 3.84 倍。持续使用时两版各完成 42 次 RPC 和一个写入真实 Home 的 Codex 回合，新增会话尚未在该采样窗口内进入活动索引。
