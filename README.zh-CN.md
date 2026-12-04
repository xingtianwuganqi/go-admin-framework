# Go Admin Framework

**嵌入现有 Go 应用的服务端渲染管理后台 SDK。** 通过显式注册资源并挂载 `/admin`，复用宿主 HTTP server、数据库连接池与业务服务。运行时不需要 Node、SPA、CDN 或独立后台部署。

[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8)](https://go.dev/) [![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

![后台列表页](docs/screenshots/e2e-list.jpg)

## 定位

已有 API 服务需要查看用户、交易、订阅、AI 用量、任务状态，并执行少量受控运维动作。本项目的差异是：

- **Go Native / Embedded**：`go get` 引入，注册资源，挂载 Handler。
- **默认安全**：字段与操作全部显式开启；认证、授权、审计为必需依赖。
- **服务端渲染**：templ + HTMX + 预编译 Tailwind CSS；禁用 JavaScript 时表单仍可用。
- **单一二进制**：模板、CSS、JS、图标通过 `embed.FS` 打包。
- **业务服务归宿主**：自定义操作调用宿主 Service；Admin 不接管迁移、事务或业务规则。
- **核心无 Gin/GORM 依赖**：核心基于 `net/http` 与 `DataProvider` 契约；首期提供 Gin/GORM 适配器。

**非目标**：通用 REST 生成、SQL 控制台、SPA、文件上传、富文本、动态插件、批量财务操作、多租户隔离平台。内网部署不能替代认证。

## 已完成范围

P1–P5 已实现：核心 API 与路由、认证/会话/CSRF/限流/审计、GORM 只读引擎、创建/编辑/软删除与版本控制、自定义 Action、Dashboard、浏览器 E2E。P6（Clausentry 合成 fixture）与 P7（发布收尾）不在当前仓库内。

## 30 秒启动

要求 Go 1.24+。不需要 Node、templ CLI、数据库服务或外部账号即可构建。

```bash
go build ./...

# 生成 demo 管理员密码哈希；项目没有默认密码
go run ./examples/nethttp -hash 'choose-a-strong-password'

ADMIN_PASSWORD_HASH='$2a$...' go run ./examples/nethttp
# 打开 http://127.0.0.1:8080/admin/
```

Gin + GORM 示例包含可写资源、乐观并发、软删除与宿主 Service Action：

```bash
ADMIN_PASSWORD_HASH='$2a$...' go run ./examples/gin-gorm
# 打开 http://127.0.0.1:8081/admin/
```

## 最小集成

```go
a, err := admin.New(admin.Config{
    Title:        "My Admin",
    BasePath:     "/admin",
    PublicOrigin: "https://api.example.com",
}, admin.Dependencies{
    Authenticator: hostAuth,
    Sessions:      sessionStore,
    Authorizer:    policy,
    Audit:         auditSink,
    Logger:        logger,
})
if err != nil { return err }

p, err := gormprovider.New(db, gormprovider.Mapping{
    Model: &User{}, PrimaryKey: "ID",
    Fields: map[string]string{"email": "Email", "status": "Status", "created_at": "CreatedAt"},
})
if err != nil { return err }

err = a.Register(admin.Resource{
    Name: "users", Label: "Users", Group: "Accounts",
    Provider: p,
    Operations: []admin.Operation{admin.OpList, admin.OpRead},
    Fields: []admin.Field{
        {Name: "email", Label: "Email", Kind: admin.KindString,
            List: true, Detail: true, Searchable: true},
        {Name: "status", Label: "Status", Kind: admin.KindEnum,
            List: true, Detail: true, Filterable: true,
            Options: []admin.Option{{Value: "active", Label: "Active"}, {Value: "disabled", Label: "Disabled"}}},
        {Name: "created_at", Label: "Created", Kind: admin.KindDatetime,
            List: true, Detail: true, Sortable: true},
    },
    DefaultSort: admin.Sort{Field: "created_at", Desc: true},
})
if err != nil { return err }

handler, err := a.Handler() // 首次调用冻结 registry
if err != nil { return err }
mux.Handle("/admin", handler)
mux.Handle("/admin/", handler)
```

Gin：

```go
if err := ginadapter.Mount(router, a); err != nil { return err }
```

Handler 接收包含前缀的完整路径（`/admin/...`），**不要 StripPrefix**。Gin 适配器转发所有方法，由核心返回规范的 `405`，不注册全站 `NoRoute`。

## 安全模型

- 无默认账号/密码；宿实现 `Authenticator`。
- 默认拒绝；内置静态 role→permission 策略，未知角色与权限均拒绝。
- 所有 POST（含登录）校验 CSRF 与 Origin；登录使用签名预认证 token，登录后轮换 Session。
- Session 为 32 字节不透明 token，Store 只保存 SHA-256；30 分钟空闲、8 小时绝对过期，退出撤销。
- 字段白名单；拒绝未知/重复/不可编辑字段与 mass assignment。
- SQL 参数绑定、标识符白名单、LIKE 转义、`clause.OrderByColumn`；无 `SELECT *`、无 Preload。
- templ 自动转义；无 `templ.Raw`。
- 审计 intent 先写后执行，失败 fail-closed；outcome 失败提示“操作可能已完成”，不自动重试。
- CSP 无 `unsafe-inline`/`unsafe-eval`，`frame-ancestors 'none'`，HTML `no-store`，资产长缓存。
- 表单 64 KiB、搜索 128 字符、每页最多 100、查询 10s 超时、内存 Store 有界。

生产前请阅读 [SECURITY.md](SECURITY.md) 与 [docs/security.md](docs/security.md)。

## 数据库与并发

| 数据库 | 状态 |
|---|---|
| SQLite | 单元/集成/CI 已测（纯 Go 驱动） |
| MySQL 8 | 本地 MySQL 8.0.42 与 CI 已测 |
| PostgreSQL | v0.1 不支持，路线图中 |

- 配置 `VersionField` 启用乐观并发；过期编辑返回 409。
- 无版本列时为 last-write-wins，**不得用于财务或关键状态**。
- 删除仅软删除，需要 `AllowSoftDelete` 与 `gorm.DeletedAt`；不暴露硬删除。
- 通用 Provider 面向可信后台的全局数据权限，**不提供租户/行级隔离**；需要时实现 scoped 自定义 Provider。

## 工具链版本

Go 1.24.2、templ v0.3.1001、HTMX 2.0.8、Tailwind CSS 4.3.5（仅构建期）、Gin v1.10.0、GORM v1.25.12、MySQL driver v1.5.7、glebarez/sqlite v1.11.0。

`*_templ.go`、编译后的 `app.css`、HTMX 与 `admin.js` 已提交；消费者只需 `go build`。

## 开发与测试

```bash
make generate   # templ v0.3.1001
make assets     # Node 仅开发期需要
make test
make race
make test-e2e   # 需要 Chrome/Chromium；缺失时自动跳过
make verify

ADMIN_MYSQL_DSN='root@tcp(127.0.0.1:3306)/admin_test?parseTime=true&loc=UTC' make test-mysql
```

CI 会重新生成模板与 CSS，diff 非空即失败。

## 文档

- [快速入门](docs/quickstart.md)
- [资源、字段、查询与操作](docs/resource.md)
- [自定义 DataProvider](docs/custom-provider.md)
- [安全与部署](docs/security.md)
- [测试](docs/testing.md)
- [Clausentry 集成说明](docs/integration-clausentry.md)
- [English README](README.md)

## 许可

MIT。第三方依赖许可见 [NOTICE](NOTICE)。漏洞请按 [SECURITY.md](SECURITY.md) 私下报告。
