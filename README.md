# CPA / Keeper 定制补丁交接说明

本仓库内容：

- `cpa/`：CLIProxyAPI 额度保护补丁的**完整文件**（基准版本 v8.1.23；直接覆盖到上游源码树同名路径即可编译，换其他上游版本需三方合并）
- `keeper/`：cpa-usage-keeper Fast 2.5× 计价补丁的**完整文件**（基准版本 v2.2.2）
- 下文为移植、构建、部署与验收说明

---


## 一、上游代码仓（补丁基于这些上游版本）

- CLIProxyAPI: https://github.com/router-for-me/CLIProxyAPI （当前补丁基于 tag `v8.1.23`）
- CPA Usage Keeper: https://github.com/Willxup/cpa-usage-keeper （当前补丁基于 tag `v2.2.2`）

下载方式（把版本号换成新目标版本即可）：

```bash
curl -sL https://codeload.github.com/router-for-me/CLIProxyAPI/tar.gz/refs/tags/v8.1.23 | tar xz
curl -sL https://codeload.github.com/Willxup/cpa-usage-keeper/tar.gz/refs/tags/v2.2.2 | tar xz
```

## 二、补丁内容

### 1. CPA：Codex 套餐额度保护（quota-guard）

- 行为：每次给请求挑选本地 Codex OAuth 账号前，先向 `https://chatgpt.com/backend-api/wham/usage` 发一次只读探测（5 秒超时，校验响应新鲜度）。
- 判定：窗口 `used_percent >= 100 - reserve-percent`（默认 0.5），或额度无法验证时，跳过该账号继续挑下一个；全部不可用时返回错误，且不会悄悄切到要花钱的付费路由。
- 开关：在 `config.yaml` 配置 `oauth.providers.codex.quota-guard.enabled`。

涉及文件（相对上游 v8.1.23 源码树，本仓库 `cpa/` 目录即这些文件的完整副本）：

- `sdk/cliproxy/auth/codex_quota_admission.go`（核心选择器包装，新增文件）
- `sdk/cliproxy/auth/codex_quota_admission_test.go`（新增）
- `sdk/cliproxy/auth/conductor_selection.go`（`pickNextLegacy` / `pickNextMixed` 外包一层）
- `internal/runtime/executor/codex_websockets_executor.go`（暴露 `CheckCodexPlanQuota` 方法）
- `internal/runtime/executor/helps/codex_plan_quota.go` + `codex_plan_quota_test.go`（额度探测与判定）
- `internal/config/config_types.go`、`internal/config/parse.go`（YAML 配置项与校验）
- `internal/config/codex_quota_guard_test.go`（新增）

### 2. Keeper：Codex Fast 别名自动 2.5× 计价

- 行为：`executor_type=CodexExecutor`、`model_alias` 以 `-fast` 结尾、价目本身不是 Fast 且不是图片/音视频类模型（排除 image/audio/video/realtime/tts/transcrib）、且没有针对该别名的显式规则时，自动叠加 2.5×。
- 优先级：面板里建的显式 `model_alias` 规则（包括倍率 1 的豁免）永远优先。以后新增 `xxx-fast` 别名不需要再手工建规则。

涉及文件（相对上游 v2.2.2 源码树，本仓库 `keeper/` 目录即完整副本）：

- `internal/pricing/resolver.go`（`matchingRuleMultiplier` 加默认 Fast 倍率逻辑）
- `internal/pricing/snapshot.go`（保留倍率为 1 的别名规则，用于显式豁免）
- `internal/pricing/test/codex_fast_test.go`（11 个测试用例）

## 三、如何移植到新版本（升级时照此做）

以 CPA 为例，Keeper 完全同理：

```bash
# 1. 拿上游新源码
curl -sL https://codeload.github.com/router-for-me/CLIProxyAPI/tar.gz/refs/tags/<新版本> | tar xz
cd CLIProxyAPI-<新版本>
# 2. 覆盖补丁文件（先解出归档对比上游，手动合并冲突——上游若改过同段函数需三方合并）
tar xzf cpa-v8123-source-changes.tar.gz -C .
# 3. 构建 + 测试（用 Docker 避免本机依赖问题）
docker run --rm -v "$PWD:/work" -w /work golang:1.26-bookworm sh -c \
  'go build ./... && go test -count=1 ./internal/config/... ./sdk/cliproxy/auth/... ./internal/runtime/executor/...'
docker run --rm -v "$PWD:/work" -w /work golang:1.26-bookworm sh -c \
  'CGO_ENABLED=1 go build -ldflags "-s -w -X main.Version=<版本>-quota-guard.N -X main.Commit=<版本>-guardN" -o CLIProxyAPI ./cmd/server'
```

Keeper 额外一步：前端内嵌，先 `cd web && npm ci && npm run build`，再 `go build ./cmd/server`（musl 构建用 `golang:1.26-alpine` + `apk add build-base`）。

注意：只用本仓库的全量文件直接覆盖会丢掉上游同文件的新改动。正确做法是以它们为参考做三方合并（旧补丁文件 vs 旧上游 vs 新上游）。

## 四、打包成镜像 + 部署

CPA（Dockerfile）：

```dockerfile
FROM eceasy/cli-proxy-api@<与上游版本对应的 digest>
COPY --chmod=0755 CLIProxyAPI /CLIProxyAPI/CLIProxyAPI
ENV CPA_CODEX_QUOTA_GUARD=1
```

Keeper（Dockerfile）：

```dockerfile
FROM ghcr.io/willxup/cpa-usage-keeper:<版本>
COPY --chmod=0755 cpa-usage-keeper /app/cpa-usage-keeper
```

在服务器上 `docker build -t local/cli-proxy-api:<tag> .` / `docker build -t local/cpa-usage-keeper:<tag> .`，然后改 `docker-compose.override.yml` 的 `image:`，`docker compose up -d --no-deps <服务名>`。

## 五、验收清单

- `go build ./...` 通过；CPA 跑 `go test ./internal/config/... ./sdk/cliproxy/auth/... ./internal/runtime/executor/...`；Keeper 全量 `go test ./internal/...`（含 11 个 Fast 用例）
- 真实请求一个 `-fast` 别名模型，Keeper 新事件成本 / 基础价 = 2.5000
- quota-guard 开（`enabled: true`）时，把 reserve-percent 调到接近当前用量，应看到账号被跳过；关（`enabled: false`）时请求直通
