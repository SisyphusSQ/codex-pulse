# 中心构建、运行与备份恢复

适用内嵌 `server/web` 的 Go Server 单体部署。本机 App/Helper 的 UDS、pipe 鉴权和数据库保持原架构。只有 Server 常驻；退出 App 后采集与上报停止，下次启动增量补采。以下路径均为部署示例，不是已部署环境。

## 构建与首次启动

在仓库 `server/` 运行：

```sh
make web-install                 # npm ci，写 web/node_modules；首次或锁文件变更时
make package-center             # 先构建 Web 并内嵌到 Go；写 bin/center，含二进制、deploy、scripts 和本文
make run-center                 # 自动初始化/升级，再开始监听
```

开发/正式两套 MySQL 配置见[环境配置](../../config/README.md)，账密填写在被 Git 忽略的本地副本。当前采用二进制部署，不安装或运行 Docker。服务启动成功后，在另一个受信任终端运行与 Server 相同配置的 `db bootstrap`，随后浏览器输入管理员码。`db check` 保留为可选的只读结构诊断。

`package-center` 拒绝覆盖已有打包目录；重打包时用 `PACKAGE_DIR=/新目录`，保留旧产物并避免残留旧资源。

默认 SQLite 写 `.runtime/pulse.sqlite`，父目录 0700、文件 0600；不读 Agent Home。`db bootstrap` 只在受信任终端显示一次性短期管理员码，不将码放入日志、URL、截图或文档。浏览器访问 `http://127.0.0.1:8080/`，输入码后签发 collector 设备码，原生设置中配对并明确启用。关闭报告时本机统计继续运行。配对和 HTTP 许可不会自动打开上报。

浏览器没有授权时也可直接打开该地址，服务先显示公开授权表单，业务数据仍受保护。自定义部署的 `db bootstrap` 必须显式传入运行中 Server 的同一 `--config`，避免把码生成到另一个数据库。配对码有效 10 分钟且单次消费，浏览器会话采用 14 天滑动有效期并绑定入口：有效期内打开或刷新页面，先 GET /api/v1/session 恢复会话，再携带 Origin/CSRF POST 同一路由续期，数据库与 HttpOnly Cookie 同步延长到服务端当前时间之后 14 天。GET 保持只读；连续 14 天不续期、过期或撤销后不能续期，续期失败显示可重试错误。旧有效会话无需迁移或重新配对，采集 App 授权不受影响。所有浏览器授权失效时可再次通过服务端 CLI 生成管理员码恢复，无须重新 `db init`；详见[首次授权与访问恢复](../../README.md#首次浏览器授权与访问恢复)。

正式构建先生成 `web/dist`，再通过 Go `embed` 编入二进制；`make build`、`release`、`build-center` 与六平台目标均包含这一步，不需要另行构建/部署前端。运行时无需 Node、Vite 或 Web 目录，页面、assets 与 API 使用同一服务入口。直接运行 Go 构建或测试命令前先执行 `make web-build`，缺少内嵌资源时编译失败。`web/dist` 不提交。

CORS 默认 `["*"]`，不许可跨域 Cookie；内嵌 Web 使用同源 Cookie。`server.origins` 仍为精确入口白名单，浏览器状态变更继续校验 Origin/CSRF。可将 `corsOrigins` 改为精确 Origin 列表（许可跨域凭据），或显式 `[]`（跳过 CORS）。旧配置须删除 `server.webDirectory` 与 `APP_SERVER_WEBDIRECTORY`，不再部署外置 Web 目录。

HashRouter 深链接形如 `/#/quota`。静态入口只开放 GET/HEAD `/` 与 `/assets/*`，不提供目录列表、源码 map、隐藏文件或任意 SPA API 兜底。业务接口仍要求授权。更新时切换并重启整个二进制，页面与 API 始终来自同次构建；Web 不含秘密。二进制默认版本为 `dev-<commit>`（有工作树改动附加 `-dirty`），正式中心版本需另行发布；原生 App 的 tag 不等于中心已发布。管理端页脚及 GET `/api/v1/version` 读回构建、上报/TPS 协议及 schema；不返回环境或仓库 URL。

## 网络与常驻

* HTTPS：复制 `deploy/https-sqlite.yml` 或 `https-mysql.yml` 到仓库外私有配置；替换实际域名。Nginx 示例只信任同机环回代理，覆盖 forwarded headers，TLS 证书由现有部署方式管理。Server 本身监听环回 HTTP，`allowHTTP:false`，仅 HTTPS Origin 对外有效。
* 私网 HTTP：从 `private-http-sqlite.yml` 起步；Tailscale 使用 `tailscale status --json` 按 HostName 确认当前目标 IP，再同时填写具体监听 IP 和精确 HTTP Origin，不猜历史 IP，不监听 `0.0.0.0`。显式 `allowHTTP:true`，同样设备码/用途/撤销/CSRF。浏览器会话绑定入口，HTTP 和 HTTPS 分别配对；不会自动降级。未经 HTTPS 或 Tailscale 加密的 LAN 链路使用者须明确承担明文传输属性。
* `deploy/codex-pulse-server.service` 仅为 Linux 非 root 服务示例；安装前准备用户、0700 数据目录、0600 配置/env 文件和实际路径。MySQL 密码用私有 env `APP_DATABASE_PASSWORD` 或私有配置，禁止 shell trace。未安装/启动任何系统服务。macOS 可由现有服务管理方式启动相同命令，不向原生 App 添加 LaunchAgent。
* SIGINT/SIGTERM 停止接收并在 `server.shutdownTimeout` 内关闭请求和依赖；超时显式失败。`/health` 仅存活，`/ready` 含数据库检查，不代表数据完整、采集在线或配额新鲜。
* 登录 session 返回 500 时，先排查 `/ready` 和真实数据库进程，不重新初始化或配对来掩盖数据库故障。SQMC04 的 SeekDB 已由用户 LaunchAgent `com.suqing.seekdb` 管理，不应与旧的直接启动脚本并用；此次恢复、实际验证和适用边界见[数据库进程恢复记录](2026-10-04-session-db-recovery.md)。
* 请求 8 MiB、配对/管理 4 KiB；队列、查询、分页及 TPS 预算见 API 文档。日志仅 method/route/status/request_id/duration，示例按 20 MiB、30 份、7 天轮转。默认不自动删除统计、配额、收据或撤销记录。备份保留期由操作者按磁盘预算管理，确认可恢复的新副本后再明确删除指定旧备份；不是自动清库。

## SQLite 备份与恢复

数据库和备份都含允许的账号/项目/标题元数据与 Pulse 凭证摘要，必须私有保存；备份不含原始 JSONL、Agent 密钥或 Home。备份命令有默认 2 分钟整体截止，可用 `--timeout 5m`，允许 5 秒至 10 分钟。在线备份使用 SQLite `VACUUM INTO` 一致快照，不能直接复制活跃主文件而漏掉 WAL。

```sh
umask 077
mkdir -p /private/center-backups       # 示例：操作者改为自己的私有目录
chmod 700 /private/center-backups
bin/codex-pulse-server --config /private/server.yml db backup /private/center-backups/snapshot-001
```

目标目录必须不存在，成功包含 `center.sqlite`（0600）和 `manifest.json`（schema、构建标识、时间、SHA-256）。失败不产生完成副本。不要把备份或私有日志提交。备份可在线运行，但禁止同时变更结构。

恢复前正常停止待切换的中心，保留原库、配置和二进制。将私有恢复配置的 `database.path` 指向新目录中的**不存在文件**，其他网络配置保持实际入口：

```sh
bin/codex-pulse-server --config /private/restored-server.yml db restore /private/center-backups/snapshot-001
bin/codex-pulse-server --config /private/restored-server.yml db check
bin/codex-pulse-server --config /private/restored-server.yml db bootstrap
bin/codex-pulse-server --config /private/restored-server.yml http
```

v12 恢复入口接受格式 1 的 SQLite v11 或 v12 备份。对于 v11，先核对清单和快照中的版本，在同目录的临时副本检查已登记摘要并升级到 v12。原备份保持可用于旧版本恢复。

恢复校验源与复制后摘要、当前结构及 SQLite integrity；在同目录临时库完成撤销与关闭后原子发布，拒绝覆盖任何已有目标。失败不切换入口。旧管理员/采集授权及未消费设备码全部失效，防止备份复活后来撤销的凭证；原统计、reset/observedAt、收据 digest/receivedAt 不改为当前值。使用新管理员码和新设备码重新配对；App 的旧授权报告 reconnect_required 并保留待确认队列。既有收据继续提供幂等依据，不把重配当作历史事实丢弃。

恢复只能回到备份截至的事实；备份之后已确认并被客户端移出队列的批次可能需要重新导出，不能只靠“队列为空”声明数据齐全。用设备来源、本地范围和中心总量核对；必要时在明确历史范围下重新导出，事实去重保持幂等。未观测的配额历史不重造。

## MySQL 运行与备份入口

目标 MySQL 8.4 / InnoDB / utf8mb4，建专用数据库；DEV 已验证 SeekDB 1.2 的 MySQL 协议链路，具体证据见[联调记录](../../../docs/test/multi-machine-reporting.md)。SQL 唯一事实源 `docs/sqls/schema/v12_mysql.sql`，由启动迁移器自动初始化或升级后读回。运行用户需要该专用库的业务读写及交付迁移所需 DDL 权限，限制在本库；备份用户按用途独立授权。`https-mysql.yml` 默认 TLS true，系统信任库需信任实际数据库 CA 且证书主机名匹配；不关闭校验或自动降级。现有 Engine 对 UTC 时间、ClientFoundRows 和有界连接/读写等待统一配置。

```sh
bin/codex-pulse-server --config /private/mysql-server.yml http
# 服务启动成功后，另一个终端使用相同配置：
bin/codex-pulse-server --config /private/mysql-server.yml db bootstrap
bash scripts/mysql-backup.sh backup /private/mysql-client.cnf pulse_center /private/center-backups/mysql-001
# 先准备新的专用空库 pulse_center_restored，禁止对活动库执行。
bash scripts/mysql-backup.sh restore /private/mysql-client.cnf pulse_center_restored /private/center-backups/mysql-001
bin/codex-pulse-server --config /private/mysql-restored-server.yml db check
```

### 大快照的数据库包大小

v0.15.1 分片传输的单个 HTTP 请求仍不超过 8 MiB，收齐后会把完整来源与 canonical 快照写入数据库；完整快照上限为 64 MiB。因此 MySQL 协议实例的 `max_allowed_packet` 应配置为至少 128 MiB，为完整值和协议开销留出空间，不能只按 HTTP 分片大小配置。该变量由数据库管理员设置，影响该实例的新连接；应用业务凭证不因此获得全局管理权限。按数据库自身机制持久化配置，并在新连接及数据库维护重启后读回；不要为刷新中心连接而重启共享数据库。

```sql
SHOW GLOBAL VARIABLES LIKE 'max_allowed_packet';
-- 仅由数据库管理员执行；变更前记录原值与影响实例。
SET GLOBAL max_allowed_packet = 134217728;
-- 重新连接后再读回；中心重启刷新自身连接池。
SHOW SESSION VARIABLES LIKE 'max_allowed_packet';
```

2026-10-03 正式部署发现 SeekDB 的原上限为 16 MiB，一份已暂存 21,135,425 字节的真实快照在最后分片到齐后返回 HTTP 500/数据库连接 EOF。调整到 128 MiB 并只重启生产中心后，原队列自动重试成功，完整接收 23,238 条贡献和 41,221 条调用，暂存归零；未清队列或扩大上报 contract 预算。变量属性参考 [OceanBase 官方说明](https://en.oceanbase.com/docs/common-oceanbase-database-10000000003681766)。

使用 MySQL 8.0+ `mysql`/`mysqldump`、`shasum` 和 GNU `timeout`；缺少 GNU timeout 时使用部署包内 Python 3 超时入口，不安装工具。MySQL 8.0 的隐式登录文件通过独立不存在的 `MYSQL_TEST_LOGIN_FILE` 隔离，不沿用个人 `.mylogin.cnf`；dump 关闭 column statistics，兼容已验证的 SeekDB。客户端配置复制自 `deploy/mysql-client.example.cnf` 到 0600 私有文件，密码不进入 argv。仅处理自己的受信任备份，不接受上传 SQL；恢复凭据限制为指定新库，禁止全局权限。备份单事务/quick/hex-blob/no-tablespaces/GTID OFF，不与 DDL 并行；输出与错误日志私有，整体 10 分钟截止。恢复先校验摘要并检查目标空库，不使用 `--force`，禁 LOCAL 文件导入和非交互客户端命令，恢复后撤销旧授权。MySQL DDL/导入失败可能留下部分新库：保留诊断，不启动、不切换、不假装事务回滚；修复后另建新空库重试。

恢复后读回 schema/checksum、表结构、业务数量/来源/NULL/零、quota/reset/TPS、收据幂等和授权撤销；再 bootstrap、浏览器及三设备重配、核对真实数据，才可切换。历史 DEV 演练使用 MySQL 8.0.46 客户端与 Python 超时入口完成 dump，恢复到新空库后对账 14 张业务表、收据、版本、摘要及旧授权撤销情况。独立 MySQL 8.4 验收和生产恢复切换仍需单独验证。[DEV 备份恢复记录](../../../docs/test/multi-machine-reporting.md)

官方选项依据：[mysqldump](https://dev.mysql.com/doc/refman/8.4/en/mysqldump.html)、[mysql 客户端](https://dev.mysql.com/doc/refman/8.4/en/mysql-command-options.html)。

## 升级、回滚和数据操作区别

空库可直接启动 v12。存量库升级前先停止同库旧 Server 及其他写入，保存一致备份和匹配的二进制、配置。MySQL 迁移器在同一连接上取得命名锁，先按目标排序规则检查受影响的完整主键与唯一键，再按表执行 DDL，读回结构，最后在事务中完成必要的业务回填与版本标记更新。遇到冲突，在私有环境按报错的表和索引列出原始键值，保留全部行并确认处置方案。[v12 检查范围](../sqls/schema/README.md#v12-字段排序与迁移读回)

`database.migrationTimeout` 同时限制 HTTP 启动迁移和 `db init`、`db upgrade`，默认为 2 分钟。根据隔离副本上预检扫描、DDL 和回填的实测耗时在相应的服务配置中设置预算，或设置 `APP_DATABASE_MIGRATIONTIMEOUT`。普通请求与只读 `db check` 使用 `contextTimeout`。释放 MySQL 命名锁使用独立的 15 秒预算。

DDL 权限不足、超时或预检冲突会使启动失败。保留现场和备份。使用相同配置运行 `db check`；如报告不兼容，可在对应库只读执行 `SELECT version, checksum FROM pulse_schema WHERE id=1` 确认标记。旧版本标记表示升级尚未完成，先前成功的 DDL 可能已经生效。修正原因后，重启或使用 `db upgrade` 继续，复核 `db check` 和 `/ready`。若故障发生在最后的锁释放阶段，先核对是否已经写入 v12 标记，再决定是否需要继续升级。独立演练记录见 [TOO-763](too-763-seekdb-collations.md)。

从历史版本升级时，v9 建立全局用量的发布指针，v10 从各机器现存来源回填 Codex 范围索引。v11 将索引扩展到其它 Provider，增加会话角色投影与按键回收队列，并调整 MySQL 联查列的排序规则。采集队列在中心就绪后继续上报。检查 `/ready`、`db check`、对应版本的用量对账与采集续传。

回滚先停服务，核对旧二进制对应结构。结构未变可切回完整旧产物；结构不兼容则恢复对应旧快照到新位置，和匹配二进制/配置成对切换，仍撤销恢复授权并重配；不盲降 schema、不删除原库、不隐瞒备份后数据缺口。

| 操作 | 后果 |
| --- | --- |
| 关闭 App 上报 | 本机统计继续；不发新批次，历史队列保留 |
| 退出 App | Helper 退出，无持续采集或上报；下次增量补采 |
| 撤销客户端 | 拒绝后续访问；中心已接收事实保留，不等于删除数据 |
| 清理待确认队列 | App 明确确认后允许修改历史范围；不是清理中心历史 |
| 删除中心历史/备份 | 当前无自动入口；必须独立说明范围与恢复后果 |
| 恢复/回滚 | 保留快照内事实，旧授权失效；备份后事实须对账 |

## Master 整体联调入口

Execution 只记录开发证据，Master TOO-475/476/477 承接正式验收。SQLite 确定性检查使用 synthetic/empty Home，Web 证据使用合成账号与记录。按三个实际主机分别绑定真实 Home + 0700 runtime，读回物理身份；验证配对开关、上传/重试/幂等、重复来源、网络断开/撤销/超预算、退出停止/重启补采、账号隔离、NULL/零/reset/节奏和 TPS 生命周期对账。真实 Home 运行不得上传超白名单内容。

记录逐项 Pass / Fail / Blocked / Not Run，不用构建替代三机、真实 MySQL、HTTPS 代理部署或 CI。生产部署、签名、公证与发布在本阶段未执行，不启用已关闭 CI。开发证据见根仓 `docs/test/multi-machine-reporting.md` 及本目录运行交付摘要。

## 二进制升级与可选 Dockerfile

构建新二进制到新的产物目录，保留旧二进制与配置；停止中心后切换并重启，浏览器刷新重新获取当前页面和 hashed assets。资源在运行期间只从二进制读取，重新执行 Vite build 不会改变正在运行的服务。回滚核对数据库结构后切回旧二进制与对应配置；旧版外置 Web 模式还须保留旧配置和资源，不能拿新版严格配置直接启动旧版。

本阶段不安装或运行 Docker。Dockerfile 可保留为构建描述；以下仅为可选说明，构建上下文是仓库根目录：

```sh
docker build -f server/Dockerfile -t codex-pulse-server:local .
```

Dockerfile 在 Node 阶段执行锁文件安装和 Web 构建，Go 阶段内嵌这些资源；最终镜像只包含 Server、运行配置与系统信任库，无 Node 或外置 Web。部署前按实际入口、可信代理和数据库配置调整私有配置；镜像构建不初始化数据库、不签发码、不执行迁移。二进制运行时自动准备或升级受支持的表结构，不要求使用者在启动前运行建表或升级命令。

## 结构v1至v2订阅设置升级

本节是 2026-10-02 TOO-513 的历史升级步骤，只描述结构 v1→v2，不是现行启动迁移。下列迁移语义保持该次记录。该次 MySQL 实机验收 Not Run 不改写后来的 SeekDB 读回，也不把后来的读回写成这次 v1→v2 已在 MySQL 实机通过。现行结构版本与启动迁移见 [结构说明](../sqls/schema/README.md)。

升级前保留常规数据库备份，切换当前新二进制及原配置并重启；启动自动完成受支持的 v1→v2 迁移，HTTP 在迁移完成后才监听。升级器只接受已确认v1摘要，增加pulse_account_settings，校验全部字段后提交v2标记。SQLite升级在事务内，MySQL DDL不可假设回滚。失败保留实际结构，检查错误后重入；不要手改标记或删除旧事实。升级后通过db check、保留表数量/记录读回及订阅保存验证。旧备份回退须匹配旧二进制与结构，不盲降schema。该次 MySQL 实机验收仍待环境。

macOS 常驻命令与权限、版本目录及回滚说明见[部署 README](../../deploy/README.md#macos-常驻)。配置使用绝对路径；正式 Tailscale 绑定与精确 Origin 同步，不开启公网监听。

## v0.15.1 的部署顺序与指标

先部署中心 Server/Web（schema 3），再更新 Mac App/内嵌 Helper；旧客户端可以继续向新中心发送原格式事实。新客户端的分片/状态字段不应先发往旧中心。中心与 Mac 发行产物使用同一冻结 commit，Web 不单独部署。

启用指标后，采集器以专用 Bearer Token 读取 `/metrics`。同时设置 `server.metrics:true`，并配置 `server.metricsTokenFile` 指向部署机器私有普通文件（0600，32–256 位非空白字符），不复用浏览器/设备凭证；只读 Token 不能调用业务 API。DEV 与生产分别生成凭证，不写入配置样例、发布包或日志。生产抓取 target 使用现场确认的 Tailscale 入口，凭证经采集器私有文件读取，不放 URL。指标反映运维、连接池和设备最近同步状态，不暴露账号、标题、用量金额或原始内容。

启动前保留一致备份和原配置/发行目录，升级后读回 schema、实际版本、ready、既有事实及授权。v3 不能直接用 v0.15.0 二进制回滚；需要旧快照时恢复到新库并重新配对，保留原库供备份后事实对账。

## Codex 归档用量定向恢复

先部署已启用历史保护的中心，再在同一统计时间范围和时区记录恢复前总量，并保留可用备份。以生产仍保留的发布代、归档文件存在及本机归档状态核实会话。清单只列经过核实的目标，格式为 JSON 数组，每项包含 `session_key`、`source_id`、`revision`、`digest`。后两项取自当前删除来源标记。将清单保存在私有目录，权限 0600，避免将会话标识及来源摘要加入仓库或 Issue。

```sh
bin/codex-pulse-server --config /private/server.yml db restore-codex-archive --manifest /private/recovery.json --timeout 5m
bin/codex-pulse-server --config /private/server.yml db restore-codex-archive --manifest /private/recovery.json --apply --timeout 5m
```

默认预览。检查 `eligible`、`facts`、`total_tokens` 和 `tokens_by_day` 后再提交。默认按 Asia/Shanghai 输出日增量，可通过 `--time-zone` 指定。报告覆盖恢复会话的全部已发布事实，年度对账取落在相同 365 天窗口内的日期。中心在相同会话锁下核对删除来源版本、留存的 canonical 快照与发布代事实，只恢复命中的来源、机器索引和会话可见性，保留现有用量代与回执。

全部目标通过预览后执行。每个会话独立提交，遇到版本变化或数据错误停止，之前的提交仍有效。复核变化后可重用清单，已可见项计入 `already_active`。再按固定时区和范围核对年度总量、每日增量和未涉及平台，刷新后台缓存后读取页面数值。

## Cursor Dashboard 历史投影对账

Cursor Dashboard 在完整分页成功后原子提交整个账期；会话 metadata 缺失不代表该
账期用量事实不完整。Helper 导出时据此标记 `Complete`。中心同时兼容旧 Helper
已收到的 `cursor_dashboard` 来源：同一来源的新 revision 可以正式替换近 7 天的用量事实，
包括 Token 修正后 contribution ID 改变或数量减少。其他部分来源仍不能抹去
已接受事实；多机副本依旧按事实身份仲裁，不相加、不按 Token 总量取最大值。
不同账期保留已观察历史，Dashboard 与本地 Cursor 摘要不重复累计。

部署修复后的中心二进制，先备份中心数据库或需要重建的 Cursor 投影，再预览：

```sh
bin/codex-pulse-server --config /private/server.yml db reconcile-cursor --timeout 5m
bin/codex-pulse-server --config /private/server.yml db reconcile-cursor --apply --timeout 5m
```

默认不写入。每行 JSON 是一个完成分页的结果，包含 `processed`、`changed`、
`applied` 和 `next`。预览的 `changed` 是预计变更数，执行时则为实际变更数。
每个会话持有与实时上报相同的锁，以独立事务重建 canonical payload、会话元数据、
usage 和 canonical capsule；失败会话整体回滚，之前已完成的会话保留。
原始来源 payload/digest/revision、批次回执、项目关联和其他 Provider 均不修改。
没有来源事实的会话遵循现有删除语义，不从别处推测用量。

遇到错误或期限到达，用最后输出的 `next` 续跑；失败会话未推进游标：

```sh
bin/codex-pulse-server --config /private/server.yml db reconcile-cursor --apply --after <next> --timeout 5m
```

`--page-size` 为 1..128，默认 32；总期限不超过 10 分钟。重复运行应显示
`changed: 0`（期间新上报可能触发新的变化）。对账结束后重启中心以清除读取缓存，
再按相同日期、时区、Provider 比较来源事实、中心 usage 与网页。
冲突标记仅在副本事实一致后消除；真实冲突不能因对账被隐藏。

本轮 Credits 的客户端/中心升级、版本 tag、Release 和固定 feed 顺序见[上线流程](../../../docs/test/credits-rollout.md)。
