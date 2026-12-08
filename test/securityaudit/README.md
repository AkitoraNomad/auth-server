# 隔离安全回归

通过临时 Go overlay 在完全离线环境下向生产包注入安全探针，用于持续验证认证与授权边界。

## 运行方式

先准备与 `go.mod` / `go.sum` 一致的依赖缓存，然后在项目根目录执行：

```bash
go mod download
python3 test/securityaudit/run.py
```

若宿主 Go 缓存目录只读，可显式指定可写缓存路径：

```bash
GOMODCACHE=/path/to/writable/modcache GOCACHE=/path/to/writable/buildcache \
  python3 test/securityaudit/run.py
```

> 脚本强制离线运行，**严格使用项目原样 `go.mod`/`go.sum`（不替换或降级依赖）** 并启用 `-race`。若因缓存缺失或工具链过旧导致失败，不能将此类失败解读为复测通过。

## 工作原理

- 脚本生成临时 Go overlay，将本目录的 `.go.fixture` 挂载至对应生产包并运行全模块测试（含全部常规 Go 单元测试）。
- 不复制、不修改生产源码；配置、数据库与模板由应用显式初始化，夹具无需替换生产初始化代码。
- 夹具通过内存 SQL 驱动与 Redis 命令 hook 隔离外部依赖，不读取真实 `config.yaml` / `.env`，不监听真实端口，也不接触任何外部 PostgreSQL 或 Redis 数据。
- Turnstile 正向登录测试使用内存 HTTP transport，真实校验逻辑仍参与执行。
- `.go.fixture` 仅通过本脚本执行（已纳入 CI），常规 `go test ./...` 不会编译或运行这些探针。

## 覆盖范围

当前包含 **53 项顶层安全探针**（另同时执行项目全部普通单元测试），核心断言涵盖：

- 公共与机密客户端正常登录、授权码兑换、令牌刷新及带 Scope 的 HTTP 刷新重放
- 跨客户端撤销隔离、用户安全版本缺失、撤销与签发并发、事务提交失败回滚
- Session ID 轮换、CSRF/Origin 校验、登录限速、防转发头伪造、Cookie 安全属性与安全响应头
- 管理员并发事务锁、最后管理员保护、15 分钟近期凭据认证窗口
- 管理 Scope 策略断言（授权、兑换、刷新及省略 Scope 时的继承权限检查）
- 普通测试另覆盖内置客户端按 `internal_key` 注册、提交失败不发布 ID、禁止普通客户端设置 key、公开配置端点及 JWT 密钥文件读取优先级

> 任何安全断言都应由修复后代码全部通过，**禁止**放宽断言以接受不安全行为。具体断言以本目录 `.go.fixture` 源码为准。

## 验证边界

隔离测试中的 SQL 与 Redis 均为内存替身，存在以下边界，必须配合真实集成测试互补验证：

- **SQL 驱动**：模拟事务与表锁以验证事务边界、最后管理员保护和 commit 错误传播，不能替代 PostgreSQL 真实锁与约束行为。
- **Redis hook**：实现了测试所需的字符串、集合、过期、`SETNX`、事务管道及 Lua 的语义适配，**并未运行真实 Redis Lua 引擎**。
- **需集成验证项**：真实 Redis TTL / Cluster / 网络故障、PostgreSQL 约束与锁、TLS/反向代理及浏览器行为，请参考 [测试指南](../README.md)。
