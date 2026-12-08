# 配置与运行

## 环境要求

| 组件 | 版本 / 说明 |
|---|---|
| Go | 1.27.3+ |
| Node.js / pnpm | Node.js 24.16+（24.x）、pnpm 12.16.1（仅构建或开发管理前端需要） |
| 数据库与缓存 | PostgreSQL（含 `psql` 客户端）、Redis |
| 第三方验证 | 必需 Cloudflare Turnstile site key / secret；Telegram 登录另需 Bot 配置 |

## 配置文件

在项目根目录创建 `config.yaml`。以下示例适用于 Vite 同源代理本地开发：

```yaml
host: 127.0.0.1
port: 8080
issuer: http://localhost:5173
trusted-proxies: []
db: ${DB:postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable&search_path=auth}
redis:
  host: ${REDIS_HOST:127.0.0.1}
  port: "${REDIS_PORT:6379}"
cloudflare:
  turnstile:
    key: ${TURNSTILE_SITE_KEY}
    secret: ${TURNSTILE_SECRET_KEY}
jwt: []
admin:
  redirect-uris:
    - http://localhost:5173/admin-page/callback
    - http://localhost:8080/admin-page/callback
  scopes: [manage:system, manage:clients]
  grant-types: [authorization_code, refresh_token]
```

### 配置加载规则

- **配置文件位置**：服务读取当前工作目录下的 `config.yaml`，**不会**自动加载 `.env`。可参考 [.env.example](../.env.example) 通过 shell `export`、VS Code `envFile` 或 Docker `--env-file` 注入环境变量。
- **环境变量占位符**：字符串和字符串数组元素支持 `${VAR}` 与 `${VAR:default}`（替换整个字段值，不支持字符串拼接）；整数和布尔值直接写在 YAML 中。
- **可选 Telegram 登录**：按需配置 `telegram.bot-name` 和 `telegram.bot-token`。
- **Schema 参考**：字段以 [internal/config.go](../internal/config.go) 为准，[config-schema.json](../config-schema.json) 供编辑器补全与参考，启动时不执行 JSON Schema 校验。

### JWT 密钥配置

`jwt: []` 仅适合临时开发：服务会在每次启动时随机生成新的 2048 位 RSA 密钥，导致重启后旧 JWT 和签名会话 Cookie 全部失效。稳定环境应配置持久密钥，支持 `RS256` 和 `HS512`：

```yaml
jwt:
  - kid: rsa1
    alg: RS256
    sec: ${JWT_PRIVATE_KEY}
  - kid: rsa2
    alg: RS256
    sec-file: ${JWT_PRIVATE_KEY_FILE:/etc/auth-server/rsa.pem}
  - kid: hs1
    alg: HS512
    sec-file: /etc/auth-server/hs512.key
```

| 规则 | 说明 |
|---|---|
| 读取优先级 | 优先直接使用 `sec`；当 `sec` 未配置或仅为空白字符时，再从 `sec-file` 读取 |
| 路径解析 | `sec-file` 支持 `${VAR}` / `${VAR:default}`；相对路径基于 `config.yaml` 所在目录解析 |
| 密钥格式 | `RS256` 同时支持 PKCS#1（`BEGIN RSA PRIVATE KEY`）和 PKCS#8（`BEGIN PRIVATE KEY`）PEM 私钥；`HS512` 读取文件内容并去除首尾空白/换行 |
| 失败行为 | 若 `sec` 与 `sec-file` 均为空、文件读取失败、文件内容为空、私钥解析失败或算法不受支持，服务在启动阶段直接报错退出 |
| 签名与多实例 | JWT Access Token 使用首个 `RS256` 密钥签名，会话 Cookie 签名基于 `jwt[0]` 的密钥派生；多实例部署须保持密钥配置一致 |

### 环境变量直接覆盖

以下环境变量会直接覆盖 `config.yaml` 中对应字段：

| 环境变量 | 作用 |
|---|---|
| `OAUTH_ISSUER` | 公网 origin，必须与浏览器访问的协议、主机和端口一致，不带路径前缀 |
| `ADMIN_CLIENT_DISPLAY_NAME` | 内置管理客户端显示名称 |
| `ADMIN_CLIENT_REDIRECT_URIS` | 逗号分隔的精确回调 URL |
| `ADMIN_CLIENT_SCOPES` | 逗号分隔的管理 Scope，必须包含 `manage:system` 和 `manage:clients` |
| `ADMIN_CLIENT_GRANT_TYPES` | 逗号分隔的授权类型，必须包含 `authorization_code`，另允许 `refresh_token` |

## 数据库与首位管理员

### 1. 初始化数据库

数据库结构定义见 [db/postgres.sql](../db/postgres.sql)（使用 `auth` schema；`db/mysql.sql` 为遗留脚本，当前运行代码仅使用 PostgreSQL）。

> **警告**：`db/postgres.sql` 包含 `DROP TABLE`，仅在空库或明确重置环境时执行，切勿在包含生产数据的库中直接运行。

```bash
export DB='postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable&search_path=auth'
psql "$DB" -v ON_ERROR_STOP=1 -f db/postgres.sql
```

### 2. 创建首位管理员

服务启动时会按唯一 `internal_key=auth-server-admin-spa` 自动注册并幂等更新内置管理客户端（ID 由数据库分配；普通客户端的 `internal_key` 为 `NULL`）。

自助注册仅支持 Telegram，首位邮箱密码管理员需通过 [db/seed_admin.example.sql](../db/seed_admin.example.sql) 创建（密码至少 12 个字符）：

```bash
go mod download
read -r -s PASSWORD
HASH=$(printf '%s' "$PASSWORD" | go run ./cmd/hash-password)
unset PASSWORD
psql "$DB" \
  -v admin_email='admin@example.com' \
  -v admin_display_name='Admin' \
  -v admin_password_hash="$HASH" \
  -f db/seed_admin.example.sql
unset HASH
```

- `cmd/hash-password` 从标准输入读取密码并输出 Argon2id PHC 哈希。
- SQL seed 不会覆盖已存在的 EmailPassword 密码。

## 本地运行

1. 确保已设置 `TURNSTILE_SITE_KEY`、`TURNSTILE_SECRET_KEY`，在项目根目录启动后端：

```bash
OAUTH_ISSUER=http://localhost:5173 go run .
```

2. 另开终端启动管理 SPA：

```bash
pnpm --dir auth-server-webui install --frozen-lockfile
pnpm --dir auth-server-webui dev
```

3. 打开 `http://localhost:5173/admin-page/`。

> - 若使用 `127.0.0.1` 或其他端口访问，需同步调整 `OAUTH_ISSUER` 与回调 URL。
> - Vite 默认代理后端至 `http://localhost:8080`，可通过 `BACKEND_URL` 覆盖。详见 [管理前端文档](../auth-server-webui/README.md)。

## 部署

### 方式一：Go 二进制嵌入 SPA

```bash
pnpm --dir auth-server-webui install --frozen-lockfile
pnpm --dir auth-server-webui build
go build -tags embedspa -o auth-server .
OAUTH_ISSUER=http://localhost:8080 ./auth-server
```

- `-tags embedspa` 会将 `auth-server-webui/dist/` 嵌入二进制，构建前须先生成前端产物；普通 `go build` 不包含 SPA。
- 运行目录仍需提供 `config.yaml`、`template/` 和 `assets/bulma.min.css`（根路径图片使用 `placeholder.jpg`，缺失时返回文字占位）。
- 管理静态资源缓存一年并标记 `immutable`，首页与深链使用 `no-store`，缺失 JS/CSS 返回 404。
- 独立静态产物也可由同源反向代理托管；后端当前不提供跨域 CORS 配置。

### 方式二：Docker 部署

[Dockerfile](../Dockerfile) 采用多阶段构建，自动编译前端与 Go 服务，并以非 root 用户 UID/GID `10001:10001` 运行。需将配置文件（以及 `sec-file` 引用的密钥目录）以只读方式挂载，并确保 `10001:10001` 可读：

```bash
docker build -t auth-server:local .
docker run --rm -p 127.0.0.1:8080:8080 \
  --env-file .env \
  -v "$PWD/config.yaml:/app/config.yaml:ro" \
  -v "$PWD/keys:/etc/auth-server/keys:ro" \
  auth-server:local
```

- 容器内 `config.yaml` 的 `host` 需设为 `0.0.0.0`。
- PostgreSQL 与 Redis 须配置为容器可达地址。
- `.env` 应包含 YAML 引用的全部环境变量；不要将密钥打入镜像或前端 `VITE_*` 配置。

### 生产运行约束

- **HTTPS 与反代**：Go 服务仅监听 HTTP，HTTPS 由反向代理终止；`OAUTH_ISSUER` 与精确回调 URL 须使用公网地址。
- **可信代理**：`trusted-proxies` 仅填写实际反向代理 IP/CIDR，默认不信任转发头。
- **Redis 持久化**：Redis 支持 `username`、`password` 和 `tls: true`，保存令牌、会话及撤销元数据，生产环境需开启持久化。
- **备份一致性**：同时备份 PostgreSQL 数据、配置文件与签名密钥，恢复时保持安全状态一致。
- **管理会话策略**：管理 SPA 的 Access/Refresh Token 仅存内存（刷新页面后重新授权，不持久化 consent）；管理写操作要求最近 15 分钟内通过凭据登录，普通刷新不延长窗口，超时需退出后重新登录。
