# CPA + Keeper 补丁与部署

适用于 [CLIProxyAPI v8.1.23](https://github.com/router-for-me/CLIProxyAPI/tree/v8.1.23) 和 [CPA Usage Keeper v2.2.2](https://github.com/Willxup/cpa-usage-keeper/tree/v2.2.2)。本仓库只保存补丁涉及的完整源码文件（`cpa/`、`keeper/`），不是两个项目的完整源码。

- **CPA 自动 `-fast` 别名**：当前 Codex OAuth 凭证可用、且目录声明支持 `priority` 的普通 GPT 对话或编程模型，会自动出现同名 `-fast` 入口。不包括专用文本、图像、语音、转写和实时音频模型。只有选自动别名才会请求 `service_tier: priority`，原模型名的行为不变。
- **Keeper Fast 计价**：有基础价目时，符合条件的 Codex `-fast` 别名默认按 2.5× 估算。已有单独价目或明确的别名倍率时，不再默认叠加。这个数值不是上游账单。
- **CPA 套餐额度保护**：可用配置文件开关，下面的首次安装配置保持关闭。它不修改 ChatGPT 账号的设置。

## 1. 从 GitHub 获取镜像

目标机需要 Linux、Docker 和 Docker Compose v2 或更新版；**无需访问旧服务器，也不必在目标机上访问 Docker Hub 或安装 Go、Node.js**。GitHub Actions 构建镜像，目标机下载后离线导入。同一版本的 CPA 和 Keeper 已有部署时，可只替换需要更新的服务。

1. 先在目标机运行 `uname -m`：`x86_64` 选 `linux/amd64`，`aarch64` 或 `arm64` 选 `linux/arm64`。
2. 在 GitHub 打开 **Actions → Build patched CPA and Keeper → Run workflow**，选对应架构。需要仓库写权限；如果只有读取权限，先 fork 本仓库，在 fork 的 **Actions** 页面启用工作流，再手动运行。
3. 构建成功后，从运行详情页下载 `cpa-keeper-amd64` 或 `cpa-keeper-arm64` Artifact。下载需要登录 GitHub，并允许 GitHub 的 Artifact 下载域名。产物保留 7 天；到期后可重跑构建。也可以用 `gh run download RUN_ID -R OWNER/REPO -n cpa-keeper-amd64` 下载并解压，替换运行 ID、仓库名和产物名。
4. 将解压得到的 `images.tar.gz` 和 `images.sha256` 放在目标机同一目录。校验通过后再导入：

   ```bash
   sha256sum -c images.sha256 && docker load -i images.tar.gz
   ```

导入的镜像：

- `local/cli-proxy-api:v8.1.23-quota-guard-fast`
- `local/cpa-usage-keeper:v2.2.2-fast-alias`

如果目标机运行时真的只能访问 GitHub，镜像仍可导入和启动；Codex 登录、查额度和模型请求另需目标机能访问相应上游服务。

## 2. 部署到目标机

### 已有 CPA / Keeper：只换镜像

先备份 Compose、应用配置和持久化数据，保留旧镜像及其标签。**不要直接降级到本补丁的基准版本，也不要用首次安装示例覆盖现有配置。** 修改实际生效的 Compose 文件，将对应服务的 `image:` 换成上面的镜像名、设 `pull_policy: never`，保留原有端口、环境变量、网络和挂载。确认镜像生效后重建：

```bash
docker compose config --images
docker compose up -d --no-build --pull never
docker compose ps
```

如果只替换 CPA，把上面的 `docker compose up` 换成 `docker compose up -d --no-deps --no-build --pull never cli-proxy-api`（服务名以现有 Compose 为准）。

### 首次安装：建一个独立的部署目录

在**仓库之外**建部署目录，在该目录运行 `umask 077` 和 `mkdir -p cpa/auths cpa/logs keeper`。创建以下三个文件。每个 `REPLACE_WITH_…` 都换成自己生成的密钥，三个值彼此独立。真实文件、认证目录和数据目录只保存在目标机，不上传 GitHub。

`.env`：

```dotenv
CPA_MANAGEMENT_KEY=REPLACE_WITH_YOUR_CPA_MANAGEMENT_KEY
KEEPER_LOGIN_PASSWORD=REPLACE_WITH_YOUR_KEEPER_PASSWORD
```

`cpa/config.yaml`：

```yaml
server:
  host: ""
  port: 8317
management:
  allow-remote: true
  secret-key: ""
access:
  api-keys:
    - "REPLACE_WITH_YOUR_CPA_CLIENT_KEY"
oauth:
  auth-dir: "~/.cli-proxy-api"
  providers:
    codex:
      quota-guard:
        enabled: false
        reserve-percent: 0.5
observability:
  usage:
    usage-statistics-enabled: true
```

`compose.yaml`：

```yaml
services:
  cli-proxy-api:
    image: local/cli-proxy-api:v8.1.23-quota-guard-fast
    pull_policy: never
    restart: unless-stopped
    environment:
      MANAGEMENT_PASSWORD: "${CPA_MANAGEMENT_KEY:?set CPA_MANAGEMENT_KEY in .env}"
    ports:
      - "127.0.0.1:8317:8317"
    volumes:
      - ./cpa/config.yaml:/CLIProxyAPI/config.yaml
      - ./cpa/auths:/root/.cli-proxy-api
      - ./cpa/logs:/CLIProxyAPI/logs

  cpa-usage-keeper:
    image: local/cpa-usage-keeper:v2.2.2-fast-alias
    pull_policy: never
    restart: unless-stopped
    depends_on:
      - cli-proxy-api
    environment:
      CPA_BASE_URL: http://cli-proxy-api:8317
      REDIS_QUEUE_ADDR: cli-proxy-api:8317
      CPA_MANAGEMENT_KEY: "${CPA_MANAGEMENT_KEY:?set CPA_MANAGEMENT_KEY in .env}"
      AUTH_ENABLED: "true"
      LOGIN_PASSWORD: "${KEEPER_LOGIN_PASSWORD:?set KEEPER_LOGIN_PASSWORD in .env}"
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - ./keeper:/data
```

```bash
chmod 600 .env cpa/config.yaml
docker compose config --quiet && docker compose up -d --no-build --pull never
docker compose ps
```

`CPA_MANAGEMENT_KEY` 就是 CPA 面板的登录密钥：Compose 把它作为 `MANAGEMENT_PASSWORD` 传给 CPA，也把同一个值交给 Keeper。Keeper 网页另用 `KEEPER_LOGIN_PASSWORD`。`allow-remote: true` 是让同一 Compose 网络内的 Keeper 能访问 CPA；两个宿主机端口只绑定 `127.0.0.1`。要从另一台机器访问面板，用 SSH 隧道或已有的受保护入口，不要直接把管理端口暴露到公网。

## 3. 登录与验收

```bash
curl -fsS http://127.0.0.1:8317/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

1. 打开 CPA 的 `http://127.0.0.1:8317/management.html`，用 `CPA_MANAGEMENT_KEY` 登录，添加自己的 Codex OAuth 凭证。已允许设备码登录的账号也可运行：

   ```bash
   docker compose run --rm --no-deps cli-proxy-api \
     ./CLIProxyAPI --config /CLIProxyAPI/config.yaml --codex-device-login
   ```

2. 用 `access.api-keys` 中的**客户端密钥**查模型列表，不会产生推理用量：

   ```bash
   read -rsp 'CPA client API key: ' CPA_CLIENT_KEY; printf '\n'
   printf 'header = "Authorization: Bearer %s"\n' "$CPA_CLIENT_KEY" |
     curl -fsS --config - http://127.0.0.1:8317/v1/models
   unset CPA_CLIENT_KEY
   ```

   例如，若 `gpt-6-luna` 对账号可用且支持 Fast，列表应同时出现 `gpt-6-luna-fast`。不需要逐个配置。已有同名手工别名不会被覆盖，已有的模型排除规则和请求参数覆盖规则仍然生效。

3. 打开 Keeper 的 `http://127.0.0.1:8080`，用 Keeper 登录密码进入。可以在下一次正常调用 `-fast` 别名后查看用量和费用；模型要有基础价目才会显示相应的计价估算。

## 4. 维护与回滚

- **修改登录密钥**：在目标机改 `.env`，用 `docker compose up -d --no-build --pull never --force-recreate cli-proxy-api cpa-usage-keeper` 重建容器。仅 `restart` 不会读入新环境变量。
- **开关额度保护**：编辑 `cpa/config.yaml` 的 `oauth.providers.codex.quota-guard.enabled`，设成 `true` 或 `false`，然后用 `docker compose up -d --no-deps --no-build --pull never --force-recreate cli-proxy-api` 重建。打开时，CPA 跳过剩余套餐额度低于或等于 `reserve-percent` 或无法确认额度的 Codex OAuth 凭证；没有合适凭证时拒绝请求。
- **重算 Keeper 历史费用**：目标机已有历史数据时，确认基础价目后，在 Keeper 的价格设置选「重算历史费用」。没有保存 Fast 别名的旧记录不能据此区分是否使用了 Fast。
- **回滚**：将 Compose 的 `image:` 改回之前保留的镜像标签，运行 `docker compose up -d --no-build --pull never`。如果数据库已被新版本迁移，回滚前停写并保留当前数据库，再恢复与旧版本对应的部署前备份。不要执行 `docker compose down -v`。

## 源码与升级

[构建工作流](.github/workflows/build-images.yml) 下载指定版本的官方源码，把本仓库 `cpa/`、`keeper/` 的完整文件覆盖到对应相对路径，再使用上游 Dockerfile 构建。迁移到更新版本时，先在新版本源码上合并这些改动并重新测试，不要直接覆盖不同版本的同名文件。上游许可见 [CPA](licenses/CLIProxyAPI.txt) 和 [Keeper](licenses/cpa-usage-keeper.txt)。
