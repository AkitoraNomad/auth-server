# API 概览

实际路由与处理逻辑以 [gin_router.go](../internal/http/gin_router.go)、[管理 API](../internal/http/admin/api.go) 和 [管理操作](../internal/http/admin/management.go) 为准。

## OAuth2 与公开端点

| 方法与路径 | 认证方式 | 行为说明 |
|---|---|---|
| `GET/POST /oauth2/authorize` | 会话 Cookie | 授权码请求与授权确认/拒绝；仅支持 `code` + `S256` PKCE |
| `POST /oauth2/token` | 客户端凭据 / PKCE | 授权码兑换、令牌刷新、机密客户端凭据；按客户端限制 Scope 与 grant |
| `GET /.well-known/openid-configuration` | 无 | Discovery 元数据（尚不支持完整 OIDC / ID Token） |
| `GET /.well-known/jwks.json` | 无 | 发布已配置密钥的 JWK 集合 |
| `POST /introspect` | HTTP Basic（机密客户端） | 仅可查询自身签发的 Access Token；无效、已撤销或不属自身时返回 `active: false` |
| `GET/POST /userinfo` | Bearer 用户 Token / Basic + 表单 `token` | 需要 `profile` Scope，当前仅返回 `sub`；Basic 模式限同客户端查询 |
| `GET /logout` | 会话 Cookie | 返回当前会话的 CSRF Token |
| `POST /logout` | Bearer 或 Cookie + `X-CSRF-Token` | 撤销用户全部现有授权及 SSO 会话，成功返回 `204` |
| `GET /api/public/admin-config` | 无 | 仅返回内置管理客户端的实际 `client_id` |

> **客户端约束**：回调 URL 必须精确匹配，明文 HTTP 仅允许 loopback 地址。公共客户端不能使用 `client_credentials`；机密客户端在兑换和刷新时均须认证。

## 管理 API

管理页面入口位于 `/admin-page/`。所有 `/api/admin/*` 接口均要求：

1. 有效的**内置管理客户端**用户 Access Token；
2. 实时有效的**管理员身份**；
3. 写操作另需**最近 15 分钟内**通过凭据认证（刷新令牌不延长窗口）。

### 端点列表

| 资源 | 路径与方法 | 所需 Scope |
|---|---|---|
| 当前身份 | `GET /api/admin/me` | 无额外管理 Scope 要求 |
| 用户 | `GET/POST /api/admin/users`、`PATCH/DELETE /api/admin/users/:id`、`POST /api/admin/users/:id/password` | `manage:system` |
| 客户端 | `GET/POST /api/admin/clients`、`PUT/DELETE /api/admin/clients/:id`、`PATCH /api/admin/clients/:id/state`、`POST /api/admin/clients/:id/secret` | `manage:clients` |
| 管理员 | `GET/POST /api/admin/admins`、`DELETE /api/admin/admins/:user_id` | `manage:system` |
| 会话 | `GET /api/admin/sessions`、`DELETE /api/admin/sessions/:user_id` | `manage:system` |

> `GET /api/admin/sessions` 返回用户记录（不代表真实活跃会话明细）；`DELETE /api/admin/sessions/:user_id` 撤销该用户全部现有授权及 SSO 会话。

### 分页查询与通用约定

四个列表端点支持统一查询参数：

| 参数 | 默认值 | 约束与行为 |
|---|---|---|
| `page` | `1` | 范围 `1–1000000`；超出末页的有效页码自动回退，空列表返回第 1 页 |
| `page_size` | `20` | 范围 `1–100` |
| `q` | 空 | 去除首尾空白后最多 200 字符；对名称/邮箱/ID 执行大小写不敏感字面子串匹配 |
| `status` | `all` | 可选 `all`、`active`、`disabled`（表示账号/客户端启停状态，非在线状态） |

列表响应格式（所有 DTO 字段使用 `snake_case`，客户端的 `scopes`、`redirect_uris`、`grant_types` 空集合固定返回 `[]`）：

```json
{
  "code": 0,
  "data": {
    "items": [],
    "total": 0,
    "page": 1,
    "page_size": 20
  }
}
```

常见错误状态码：

| HTTP 状态码 | 含义 |
|---|---|
| `400` | 请求参数或字段校验失败 |
| `401` | 未认证、Token 无效/过期/已撤销，或写操作超出近期认证窗口 |
| `403` | 非管理员、缺少所需管理 Scope 或无权限操作目标资源 |
| `404` | 目标记录不存在 |
| `409` | 唯一约束冲突，或尝试删除/停用最后一名可用管理员 |

> 内部数据库错误不会向调用方暴露 SQL 细节。

### 资源操作细则

#### 用户操作

- **编辑用户**（`PATCH /api/admin/users/:id`）：支持修改 `email`、`display_name`、`is_disabled`。修改邮箱会同步已有 EmailPassword 登录标识。
- **失效范围**：修改邮箱、启停状态或重置密码会递增用户安全版本，使旧授权码、Token 和 SSO 立即失效；仅修改 `display_name` 不会触发下线。
- **重置密码**（`POST /api/admin/users/:id/password`）：请求体为 `{"password":"新的密码"}`（至少 12 字符、最多 1024 字节），仅支持已有 EmailPassword 登录方式的账号。

#### 客户端操作

- **编辑配置**（`PUT /api/admin/clients/:id`）：更新名称、回调 URL、Scope、`grant_types` 和 Token 类型，请求体必须携带原 `is_public`（public/confidential 类型创建后不可变）。`PUT` 不修改启停状态，传入非空 `secret` 会被拒绝。
- **启停控制**（`PATCH /api/admin/clients/:id/state`）：请求体为 `{"is_disabled":true}`。
- **重置 Secret**（`POST /api/admin/clients/:id/secret`）：仅支持机密客户端，仅在创建或重置响应中单次返回 `{"id":3,"secret":"..."}`，列表接口不返回 secret。
- **失效范围**：保存客户端配置、变更启停状态或重置 secret 会使该客户端所有旧授权失效（含 `client_credentials` Token）；重新启用不会恢复旧授权，也不会结束用户在其他客户端的全局 SSO。

#### 保护机制

- **内置管理客户端**：`internal_key` 由服务端维护，管理 API 不允许设置或修改；内置客户端禁止编辑、启停、重置 secret 或删除。
- **最后一名管理员**：删除或停用最后一名可用管理员受数据库事务锁保护，已停用的管理员不计入可用人数。

## 令牌与权限

### Scope 与有效期

| Scope | 用途 |
|---|---|
| `profile` | 访问 `/userinfo`（当前返回 `sub`） |
| `avatar` | 已预留定义，UserInfo 尚不返回头像 |
| `manage:system` | 管理用户、管理员与会话 |
| `manage:clients` | 管理 OAuth2 客户端 |

- 授权码模式 Access Token 默认有效期 **2 小时**，Refresh Token 默认有效期 **3 天**。
- 刷新令牌不得扩大原授权 Scope。

### 管理权限校验

- 申请或续签管理 Scope 时，除校验客户端白名单外，还要求同时满足**内置管理客户端**和**有效管理员**条件。
- 授权码签发、兑换及刷新阶段均执行校验；刷新请求省略 `scope` 参数时同样检查继承权限。
- 管理 API 每次请求都会实时复核管理员资格与撤销状态。
- 移除管理员资格会立即阻断管理 API 请求及管理权限续签，但不会自动终止普通业务授权与 SSO；如需全局下线，请调用用户会话撤销接口。

### 撤销与外部资源服务边界

- 撤销状态与安全版本检查在服务端 Token 加载链路执行。
- 外部资源服务若仅做本地 JWT 离线验签，不会自动感知服务端撤销。
- 当前 JWT `aud` 为客户端 ID，`/introspect` 仅限机密客户端查询自身 Token，尚无面向通用第三方资源服务的独立授权模型。
