# 测试指南

## 测试矩阵

| 类别 | 命令 | 外部依赖 | 说明 |
|---|---|---|---|
| 离线单元与构建检查 | `go test -race -count=1 ./...` 等 | 无 | Go 单元测试、vet、构建与前端 lint/build |
| 隔离安全回归 | `python3 test/securityaudit/run.py` | 无 | 通过临时 Go overlay 运行普通测试 + 53 项安全探针 |
| 实时服务集成测试 | `go test -tags integration -race -count=1 -v ./internal/http -run TestLive` | PostgreSQL + Redis | 使用临时数据库与随机前缀 Redis 键，测试后自动清理 |
| 浏览器端到端回归 | 同上（额外设置 `AUTH_TEST_BROWSER_PYTHON`） | PostgreSQL + Redis + Playwright/Chromium | 真实页面登录、PKCE、管理表单与响应式交互 |

## 1. 离线检查与安全回归

在项目根目录执行（依赖需提前下载）：

```bash
go test -race -count=1 ./...
go vet ./...
go build ./...
python3 test/securityaudit/run.py
pnpm --dir auth-server-webui lint
pnpm --dir auth-server-webui build
go build -tags embedspa -o /tmp/auth-server-embed-check .
```

- 安全回归脚本使用临时 Go overlay 将 `.go.fixture` 注入实际生产包，不改写源码、不读取真实配置、不访问外部服务，详见 [隔离安全回归说明](securityaudit/README.md)。

## 2. PostgreSQL 与 Redis 实时集成测试

实时测试位于 [integration_test.go](../internal/http/integration_test.go)，通过 `integration` build tag 显式启用。不读取项目的 `config.yaml` / `.env`，全部连接参数由环境变量传入：

| 环境变量 | 必需 | 说明 |
|---|---|---|
| `AUTH_TEST_POSTGRES` | 是 | 允许 `CREATE DATABASE` 的测试 PostgreSQL DSN |
| `AUTH_TEST_REDIS` | 是 | 可访问的测试 Redis 地址（`HOST:PORT`） |
| `AUTH_TEST_BROWSER_PYTHON` | 否 | 安装了 Playwright 的 Python 解释器路径；未设置时仅跳过浏览器子测试 |
| `AUTH_TEST_CHROMIUM` | 否 | 指定已安装的 Chromium 路径；未设置时优先使用系统 Chromium，否则回退至 Playwright 内置版本 |

运行后端实时集成测试：

```bash
export AUTH_TEST_POSTGRES='postgres://USER:PASSWORD@HOST:5432/postgres?sslmode=disable'
export AUTH_TEST_REDIS='HOST:6379'
go test -tags integration -race -count=1 -v ./internal/http -run TestLive
```

### 数据隔离与清理

- 每次运行创建随机命名的独立 PostgreSQL 数据库，并为 Redis 键附加同前缀（通过命令 hook 实现，命令、事务与 Lua 均在真实 Redis 上执行）。
- 测试结束（含失败场景）自动删除临时数据库与同前缀 Redis 键，**不执行 `FLUSHDB`**，不影响已有库。
- 若进程被强制终止，可能遗留以 `auth_regression_` 开头的测试数据，请确认所属运行后手动清理。

## 3. 浏览器回归测试

浏览器回归依赖先构建好的前端产物（`pnpm --dir auth-server-webui build`）以及 Python Playwright + Chromium：

```bash
python3 -m venv /tmp/auth-server-browser-env
/tmp/auth-server-browser-env/bin/pip install -r test/browser/requirements.txt
/tmp/auth-server-browser-env/bin/python -m playwright install chromium
export AUTH_TEST_BROWSER_PYTHON=/tmp/auth-server-browser-env/bin/python
# 可选：指定本机 Chromium
# export AUTH_TEST_CHROMIUM=/usr/bin/chromium
go test -tags integration -race -count=1 -v ./internal/http -run TestLive
```

测试会启动临时本地 HTTP 服务，加载真实生产路由、模板和前端产物，并执行 [regression.py](browser/regression.py)（内部自动调用 [management.py](browser/management.py)）。

### 覆盖范围

- **后端实时能力**：PostgreSQL 数组/约束与空值处理（含 SQL `NULL` scopes 与空数组输出 `[]`）、管理权限、刷新轮换与重放、并发刷新、真实 Redis Lua/TTL、用户级撤销与退出、最后管理员并发事务锁。
- **内置客户端与管理策略**：`TestLiveInternalClientRegistrationAndScopePolicy` 验证按 `internal_key` 幂等注册、不覆盖普通客户端、重复启动保持安全版本，以及移除管理员资格后拒绝签发/兑换/刷新管理权限。
- **P3 管理操作**：用户资料/启停/密码重置、客户端配置/启停/secret 重置与关联授权失效、管理客户端与最后可用管理员保护、分页查询及 SQL 错误脱敏。
- **浏览器交互**：PKCE 登录、401 自动刷新重试、退出失败恢复、取消授权、列表分页与状态筛选、表单与确认弹窗、403/404、深链刷新、窄屏/键盘交互及旧版 `null` 集合字段兼容。

### 注意事项与 CI

- **验证边界**：Turnstile widget/Siteverify 使用测试替身，Telegram 与外部字体请求被阻断；不覆盖真实第三方验证、HTTPS 反代或 Redis Cluster。
- **切勿将跳过视作通过**：未设置 `AUTH_TEST_POSTGRES`/`AUTH_TEST_REDIS` 时会跳过实时测试，未设置 `AUTH_TEST_BROWSER_PYTHON` 时会跳过浏览器子测试。
- **CI 执行**：[security.yml](../.github/workflows/security.yml) 的 `integration` job 使用独立 PostgreSQL/Redis 服务容器并安装浏览器运行完整回归，不连接开发者本地测试环境。
- **历史报告**：P3 与重构回归快照见 [P3 报告](phase3-report-2026-10-30.md) 和 [简化整理报告](regression-report-2026-10-30.md)。
