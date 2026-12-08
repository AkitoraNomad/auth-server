# Auth Server

基于 Go 的 OAuth2 授权服务器，提供用户认证、客户端管理与独立的 React 管理控制台。

## 文档导航

| 文档 | 内容 |
|---|---|
| [配置与运行](docs/SETUP.md) | 环境要求、`config.yaml`（含 JWT 密钥/文件路径）、数据库初始化、本地开发与 Docker 部署 |
| [API 概览](docs/API.md) | OAuth2/身份端点、管理 API、分页与错误约定、令牌与权限边界 |
| [管理前端](auth-server-webui/README.md) | `/admin-page/` SPA 配置、开发代理、构建嵌入与认证交互行为 |
| [测试指南](test/README.md) | 单元测试、隔离安全回归、PostgreSQL/Redis 实时集成与浏览器回归 |
| [路线图](ROADMAP.md) | 近期验收目标与后续协议/会话规划 |

## 核心功能

- **OAuth2**：授权码 + S256 PKCE、Refresh Token、机密客户端凭据；支持公共/机密客户端、精确回调匹配与 Scope 限制。
- **用户认证**：邮箱密码与 Telegram 登录、Telegram 自助注册、Cloudflare Turnstile 校验、Argon2id 密码哈希。
- **管理控制台**：用户、客户端、管理员与会话管理，支持分页检索、启停控制、密码重置与客户端 Secret 重置。
- **令牌与会话**：JWT / Opaque Access Token、刷新轮换与重放检测、用户级强制下线与服务端全局退出。
- **管理权限**：服务端内置管理客户端、管理 Scope 签发与续签校验、实时管理员资格检查及 15 分钟近期凭据认证要求。
- **部署与验证**：支持 Go 单二进制嵌入管理 SPA、Docker 多阶段构建、Go race 测试、隔离安全探针与真实服务浏览器回归。

> **当前边界**：已提供 Discovery、JWKS、Introspection 与 UserInfo（当前仅返回 `sub`），尚不支持完整 OIDC / ID Token；会话撤销按用户粒度生效，尚无单会话管理。外部资源服务验签与撤销感知边界见 [API 文档](docs/API.md#令牌与权限)。

## 架构与目录

后端基于 Go、Gin、PostgreSQL 与 Redis；管理前端位于 [auth-server-webui/](auth-server-webui/)，基于 React、TypeScript、Vite、Tailwind CSS 与 daisyUI。

```mermaid
flowchart LR
    Client[业务客户端 / 管理 SPA] -->|OAuth2 + PKCE| Server[Auth Server]
    Server --> PostgreSQL[(PostgreSQL)]
    Server --> Redis[(Redis)]
```

| 目录 | 职责 |
|---|---|
| `internal/oauth2/` | OAuth2 授权、令牌签发、刷新轮换与撤销校验 |
| `internal/http/` | 登录/授权页面、OAuth2 端点与管理 JSON API |
| `internal/store/` | 数据访问、内置管理客户端与管理权限策略 |
| `auth-server-webui/` | `/admin-page/` 管理控制台前端 |
| `db/`、`template/`、`assets/` | 数据库建表脚本、服务端页面模板与静态资源 |
| `test/` | 隔离安全回归、真实服务集成与浏览器自动化测试 |

## 快速开始

**环境依赖**：Go 1.27.3+、Node.js 24.16+（24.x）、pnpm 12.16.1、PostgreSQL、Redis、Cloudflare Turnstile 配置。

1. 按 [配置与运行](docs/SETUP.md) 准备 `config.yaml`、初始化数据库并创建首位管理员。
2. 在项目根目录启动后端（默认监听 `8080`）：

```bash
go mod download
OAUTH_ISSUER=http://localhost:5173 go run .
```

3. 另开终端启动管理前端（Vite 监听 `5173` 并代理后端请求）：

```bash
pnpm --dir auth-server-webui install --frozen-lockfile
pnpm --dir auth-server-webui dev
```

4. 浏览器访问 `http://localhost:5173/admin-page/`。

> 服务仅读取当前工作目录的 `config.yaml`，不会自动加载 `.env`。

## 构建与部署

将管理前端构建产物嵌入 Go 二进制：

```bash
pnpm --dir auth-server-webui build
go build -tags embedspa -o auth-server .
OAUTH_ISSUER=http://localhost:8080 ./auth-server
```

- `-tags embedspa` 仅嵌入管理 SPA；运行时仍需 `config.yaml`、`template/` 和 `assets/bulma.min.css`。
- 容器部署可直接使用多阶段构建的 [Dockerfile](Dockerfile)。
- HTTPS 反代、持久签名密钥（支持内联 `sec` 或文件 `sec-file`）与容器挂载说明见 [部署指南](docs/SETUP.md#部署)。

## 测试

```bash
go test -race ./...
python3 test/securityaudit/run.py
```

真实 PostgreSQL/Redis 集成与浏览器回归见 [测试指南](test/README.md)。CI 覆盖 Go race/vet、隔离安全回归、前端 lint/build、依赖检查以及独立服务集成测试。

## License

[MIT](LICENSE.txt)
