# Go Helper CI and Verification

## 权威入口

```bash
make verify
```

执行顺序：

1. `make verify-architecture`
2. `make verify-proto`
3. `make verify-go`（`go test -race ./...`、`go vet ./...`）
4. `make verify-swift-transport`（构建 Helper，校验 Swift Proto 与客户端传输）
5. `make verify-swift-app-smoke-isolated`（使用隔离 Home 进行 App smoke）

## 工具链

- Go 版本见根目录 [go.mod](../../../go.mod)。`make verify-architecture` 检查 Server 模块和 Docker 构建镜像是否使用同一版本。
- `protoc 34.1`
- `protoc-gen-go v1.36.11`
- `protoc-gen-go-grpc v1.6.2`

Proto 脚本在 `mktemp` 目录安装精确 Go generator，重生成后用 `cmp` 检查两个 Go stub；只有 `make generate-proto` 会覆盖工作区生成文件。

## CI 边界

GitHub Actions 已关闭，仓库已移除 CI workflow（见 [账号周期 Token 验收记录](../account-cycle-tokens.md)）。本地架构检查始终执行。如果恢复该 workflow，仍需满足以下约束。

Runner 固定 `macos-15`，checkout 与 setup-go action 使用 commit SHA，repository 权限仅 `contents: read`，dependency cache 关闭。工作流运行 `make verify` 并检查工作树漂移。真实 Home 验收另用 `make verify-live`，签名、公证与发布由发版流程管理。
