# Auth Server Admin SPA

基于 React + TypeScript + Vite 的管理前端，访问入口固定为 `/admin-page/`。

## 环境与配置

**环境要求**：Node.js 24.16+（24.x）、pnpm 12.16.1。TypeScript 固定在 `6.0.x` 以满足 `typescript-eslint` 当前 `<6.1.0` 的兼容约束。

参考 [.env.example](.env.example) 创建 `.env`（所有 `VITE_*` 均为构建/开发期公开变量，**不得包含任何 secret**）：

| 变量 | 默认值 | 说明 |
|---|---|---|
| `VITE_AUTH_BASE_URL` | 空（当前 origin） | 授权服务器基地址；开发期留空即可通过 Vite 同源代理访问 |
| `VITE_API_BASE_URL` | 空（当前 origin） | 管理 API 基地址；留空时复用当前 origin |
| `VITE_ADMIN_REDIRECT_URI` | `<origin>/admin-page/callback` | 授权回调地址，必须精确存在于后端 `ADMIN_CLIENT_REDIRECT_URIS` 中 |

- **动态客户端 ID**：登录前从 `GET /api/public/admin-config` 获取内置管理客户端的真实 `client_id`（不再配置 `VITE_ADMIN_CLIENT_ID`），并随 PKCE verifier/state 绑定到本次授权上下文，后续兑换、刷新和退出均使用同一 ID。
- **无客户端 Secret**：管理客户端为 public client，仅使用 S256 PKCE，不存在 `VITE_ADMIN_CLIENT_SECRET`。
- **同源约束**：修改 `VITE_*` 后需重启 Vite 或重新构建；后端当前无跨域 CORS 配置，不能通过填写跨域 Auth/API URL 直接做跨源独立部署。

## 本地开发

```bash
pnpm install --frozen-lockfile
pnpm dev
```

打开 `http://localhost:5173/admin-page/`。完整后端、PostgreSQL、Redis、Turnstile 与首位管理员初始化步骤见 [配置与运行](../docs/SETUP.md)。

### 开发代理与端口说明

- Vite 开发端口固定为 `5173`（`strictPort: true`），后端需配置 `OAUTH_ISSUER=http://localhost:5173` 以保持与浏览器 origin 一致；若改用 `127.0.0.1` 或其他端口，须同步更新后端 `OAUTH_ISSUER`、`ADMIN_CLIENT_REDIRECT_URIS` 与前端回调配置。
- 开发服务器默认将以下路径代理至 `http://localhost:8080`（可通过环境变量 `BACKEND_URL` 覆盖）：
  - `/assets`、`/oauth2`、`/login`、`/logout`、`/auth`、`/api`、`/registration`、`/userinfo`、`/introspect`、`/.well-known`
- `/admin-page/*` 由 Vite 本地托管，**不可**代理至后端，否则前端路由将失效。

## 构建、检查与嵌入

```bash
pnpm lint
pnpm build
```

`dist/` 为独立静态产物。如需将其嵌入 Go 单二进制（默认 `go build` 不包含 SPA）：

```bash
pnpm build
cd ..
go build -tags embedspa -o auth-server .
```

- [Dockerfile](../Dockerfile) 已通过多阶段构建自动完成前端编译与 Go 嵌入。
- Go 仅嵌入管理 SPA，运行时仍需外部配置文件、登录模板与 Bulma 样式，详见 [部署指南](../docs/SETUP.md#部署)。

## 认证与权限行为

### 令牌与 PKCE 生命周期

- **纯内存令牌**：Access/Refresh Token 仅保存在内存，不写入 `localStorage`；刷新页面会重新发起授权，且当前不持久化 consent（重新授权时需再次确认 Scope）。
- **授权上下文**：PKCE verifier/state、返回路径及创建时间暂存于 `sessionStorage`，10 分钟后失效，并在兑换成功或失败后清除。
- **回调防重放**：回调页会校验 `state`、防止重复兑换，并在兑换前从地址栏移除 `code`/`state`。

### 权限、刷新与退出

- **自动刷新**：API 请求统一附带 Bearer Token；收到 `401` 时自动尝试一次刷新，失败后跳转登录页；`403` 显示权限不足提示。
- **页面权限映射**：用户/管理员/会话页要求 `manage:system`，客户端页要求 `manage:clients`。前端仍通过 `GET /api/admin/me`（不额外要求管理 Scope）确认实际管理身份。
- **近期认证窗口**：管理写操作要求最近 15 分钟内通过凭据登录，普通 Token 刷新不延长窗口；超时后需退出并重新登录。
- **服务端退出**：退出调用 `POST /logout` 撤销用户全部现有授权及 SSO 会话。前端协调刷新与退出流程，进行中禁用重复点击，仅在服务端成功后清空本地 Token 并跳回登录页，失败时停留在当前页面并提示错误。

## 管理功能与路由约定

- **列表与分页**：用户、客户端、管理员和会话列表均支持查询、分页与启停状态筛选（接口返回 `{items, total, page, page_size}`；升级前端前请先同步后端与 `db/postgres.sql`）。
- **用户管理**：支持编辑、启停与密码重置；修改邮箱同步更新登录标识；密码重置仅支持已有邮箱密码登录方式的账号。
- **客户端管理**：支持配置编辑、启停与 secret 重置；`is_public` 类型创建后不可变（`PUT` 请求须携带原值，且不修改启停状态或 secret）；表单仅提供 `authorization_code`、`refresh_token` 及机密客户端的 `client_credentials`（已移除 `implicit`）；内置客户端按服务端只读 `internal_key` 保护。
- **会话管理**：列表返回用户记录，状态筛选指账号启停而非在线状态；撤销操作会终止所选用户全部现有授权与 SSO 会话（尚无单会话明细管理）。
- **安全变更生效**：安全变更会立即使旧授权失效，重新启用不恢复旧 Token；保存客户端配置不会覆盖并发设置的停用状态。
- **403/404 与深链**：Go 对无扩展名的 `/admin-page/*` 深链返回 HTML shell（HTTP 200），由 React Router 渲染权限页或 404；API 接口与缺失静态资源各自返回对应的 HTTP 状态码。

浏览器自动化回归与真实服务验证方式见 [测试指南](../test/README.md)。
