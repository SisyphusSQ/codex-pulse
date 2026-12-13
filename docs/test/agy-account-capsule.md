# AGY 账号胶囊回归验收

目标：后台/显式刷新时保持已确认账号展示连续，退出/切号不沿用旧身份；套餐按 LS tier ID 区分 Ultra 5× 与 20×，未知倍数不猜测。

## 聚焦入口

- Go：`go test ./internal/agyprovider/... ./internal/providerrefresh/...`。
- Swift：`swift run --package-path app/macos codex-pulse-app-tests --agy-account-only`，使用 synthetic Codex/AGY Home。覆盖同账号刷新、切号、退出及状态 provider 缓存/迟到结果。
- 真实 Home 原生验收：构建 development App；显式 `CODEX_HOME` 与 mode 0700 私有 `--runtime-directory`；以 `--agy-account-smoke` 启动。可通过绝对路径 `CODEX_PULSE_AGY_ACCEPTANCE_DIR` 保存私有原生视图快照。该入口只验收 AGY 弹窗，等待账号为 Ultra 5×，执行两轮显式刷新及后台更新观察，采样账号是否消失/变动、弹窗 frame 是否变化；结束后输出计数并停止 Helper。局部验收暂不安装关闭弹窗的外部事件监听，避免查看证据终止观察；不覆盖弹窗关闭行为。

本入口会读取真实 Session/JSONL，并可能更新私有 runtime、SQLite、偏好和 App Server housekeeping；必须先说明副作用。截图可能含邮箱，仅存本机忽略的 `.artifacts/`，不得提交或上传至公开 PR。

## 结果边界

账号倍数采用 `g1-ultra-lite-tier → 5×`、`g1-ultra-tier → 20×`；通用 Ultra 名称没有足够的倍数证据。真实账号不在验收期间主动切换；切号/退出通过聚焦 contract 回归覆盖。窗口截图与采样日志共同判断，不能以单张截图替代连续刷新证据。

提交/发版阶段复用已有证据，不重复测试。所有 source、产物、Release 与三机安装结果另行记录。

## CLI 与周期归属（TOO-786）

1. 在隔离目录用合成数据运行 `go test ./internal/agyprovider ./internal/reporting -run 'AGY|CLIQuota|AccountSandwich|QuotaCLI'`。检查 LS 空身份、CLI 采集中切号、LS 与 CLI 账号不同、失败和禁用。新证据落库后，同账号确认区间内的旧消费只补一次，切号空档不归属。
2. macOS 的 `codex-pulse-app-tests` 默认入口包含 CLI 安装测试。核对缺少时的“目前不支持”、不可信下载地址、校验失败、未签名归档、已存在文件以及安装后重新检测。真实下载应使用私有临时目录，保留当前用户已有的 CLI 和授权。
3. 线上验收分别记录两个 Gemini 窗口的账号、采集设备、时间、新鲜度、剩余比例和重置时间。以同账号、同一截止时间，将 `/api/v1/quotas?provider=agy&view=summary` 的已记录 Token 与账号事实、已发布用量按消费 ID 去重对照。逐窗使用左闭右开区间，同时核对各设备的明细和共享事实。两个窗口可以覆盖同一批记录，不能把它们相加。

开发阶段已用临时数据库副本确认有效登录能恢复两个窗口、保留同账号套餐，并在分页导出时补回可确认的历史事实。安装逻辑已在私有临时目录完成官方 Apple Silicon 包的下载、校验和无覆盖安装。实际发布和设备结果另记在 TOO-786。
