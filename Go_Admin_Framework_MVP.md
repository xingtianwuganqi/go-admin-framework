# Go Admin Framework — MVP 开源项目设计文档

> 版本：v0.1 设计基线 | 日期：2026-12-04 | 状态：待实现  
> 受众：独立开发者、Go 后端工程师、Codex 等编码 Agent  
> 项目暂名：Go Admin Framework；正式仓库名、module path 待确定（避免与已有 GoAdmin 重名）  
> 目标许可：MIT；第三方依赖独立遵守原许可证。本文接口为拟定契约，不是已发布 API。

## 1. 背景、目标和产品定位

已有 Clausentry、HotPersona 等 Go API 服务需要查看用户、交易、订阅、AI 用量、任务状态及执行受控运维动作。避免每个项目重新维护 React/Vue 后台、独立 API 和部署服务。

**定位：一个嵌入现有 Go 应用的服务端渲染 Admin SDK，而非独立后台应用、低代码平台或数据库管理器。**

- Go Native / Embedded：应用通过 go get 引入，注册资源后挂载至 /admin；与宿主共用 HTTP server、数据库连接池及业务服务。
- Server-rendered：templ 负责类型安全组件，HTMX 负责 HTML 局部刷新，Tailwind CSS 负责视觉设计。
- Secure by default：显式注册、字段白名单、操作默认禁止、认证及授权必需；不自动扫描全库。
- Single binary：构建产物包含生成的 Go 模板、CSS、JS 与图标；消费者无需 Node、templ CLI 或外部 CDN。
- Extensible：核心依赖 net/http 及明确接口，不依赖 Gin/GORM；首期只提供两者适配器。
- AI-friendly：稳定接口、有限抽象、确定性测试、阶段验收与示例，而非隐式反射魔法。

### 1.1 MVP 功能边界

| 优先级 | 内容 | 交付条件 |
|---|---|---|
| P0 | 初始化、资源注册、路由、嵌入资源、布局 | Gin 与标准 HTTP 示例均运行 |
| P0 | 登录/退出、Session、权限、CSRF、审计 | 未认证和未授权访问均失败 |
| P0 | 列表、详情、分页、排序、搜索、过滤 | GORM SQLite 测试及 MySQL 验证 |
| P0 | 创建、编辑、删除（显式启用）、校验 | 仅允许指定字段、硬删除默认禁止 |
| P0 | 自定义行操作、只读 Dashboard | 调用宿主 Service；操作审计 |
| P0 | Clausentry 只读视图与模拟安全操作 | 不改动宿主账本、支付、隐私边界 |
| P1 | 更丰富字段、批量操作、CSV、图表、完整 RBAC UI | 后续版本 |
| P2 | PostgreSQL 专项验证、其他 web/ORM adapter、OIDC、插件市场 | 按真实需求推进 |

非目标：自动生成公共 REST API、通用数据库浏览/SQL 控制台、远程代码执行、前端 SPA、动态插件加载、流程引擎、文件上传、富文本编辑器、批量财务操作、多租户隔离平台、AI 助手、指标采集系统。MVP 可以部署内网，不能把内网当成认证替代品。

### 1.2 成功标准

1. 新项目使用一个示例及不超过约 50 行集成代码（不含业务 model、auth、数据库初始化）即可展示一个只读资源。
2. 新资源无需手写页面或 REST API；业务编辑通过显式配置开放。
3. 生产启动无前端构建和公网静态资源依赖；卸载 admin 不影响业务路由。
4. 第一方 demo、MySQL 集成、权限/CSRF/注入/敏感字段测试全部通过；失败不发布。

## 2. 竞品分析与机会

调研日期 2026-12-04，以官方仓库及文档公开能力为基准，不以 Star 数、推测维护状态作为选型依据。

| 项目 | 核心模式 | 借鉴之处 | 本项目区别 |
|---|---|---|---|
| [GoAdmin (GoAdminGroup)](https://github.com/GoAdminGroup/go-admin) | Go 管理面板工具包，多 web 框架、主题及AdminLTE 默认主题、RBAC | 资源配置、快速嵌入、扩展点 | 以 templ/HTMX/Tailwind 和 host-owned service 为核心，默认更窄的 CRUD 范围 |
| [QOR Admin](https://github.com/qor/admin) | 面向 Go 数据模型的后台管理组件 | Model/resource 描述、自定义字段 | 明确白名单、以 Provider 隔离 ORM；不追求整个 QOR 生态 |
| [QOR5 Admin](https://github.com/qor5/admin) | Go 管理控制台生态，相关组件使用 htmlgo、Vue/Vuetify | 资源及交互扩展 | 不使用 Vue 运行时，以标准 HTTP HTML 表单和 HTMX 渐进增强 |
| [go-admin-team/go-admin](https://github.com/go-admin-team/go-admin) | Gin + Vue 后台应用起步套件，含用户角色等管理功能 | 开箱可用的后台体验 | 不要求宿主采用指定工程结构或独立前端 |
| [Django Admin](https://docs.djangoproject.com/en/stable/ref/contrib/admin/) | 模型注册与服务器渲染的内部管理工具（跨语言参考） | ModelAdmin、字段配置、权限、列表过滤 | 保持 Go 类型体系、无 Python/Django 运行时 |

结论：市场并非空白，不以“第一个 Go Admin”宣传。真正差异为 **轻量嵌入 + 安全的资源白名单 + Go HTML 组件 + 业务操作接口**。首个真实 adopter 是 Clausentry，而非直接追求大型企业功能。MIT 许可与项目名在发布前核对仓库、商标、依赖许可；不要复制竞品实现或 UI 资产。

## 3. 技术栈与架构决策

| 层 | 方案 |
|---|---|
| Go | 建议最低 Go 1.24，实施时以依赖兼容矩阵固定版本；CI 另测仍受支持的稳定版本 |
| Core | 标准库 net/http、context、io/fs、sync、crypto/rand、log/slog |
| Router adapter | Gin；标准 HTTP Handler 为主体 |
| Data adapter | GORM v2；SQLite demo、MySQL 8 实测 |
| UI | templ 生成代码；HTMX 2.x 本地固定版本；Tailwind CSS 4.x CLI 预编译 |
| Auth | 宿主注入 Authenticator；服务端 session + Cookie；单实例内存 store 示例 |
| Testing | testing、httptest、race、fuzz；SQLite/MySQL 集成；Playwright 浏览器 smoke（仅开发依赖） |

版本号为选型基线，不表示已安装或最新版本；Phase 0 校验且锁定。运行时不下载资产；依赖更新由 CI PR 显式审核。

```mermaid
flowchart TD
    B[Browser] --> H[Host HTTP server]
    H --> API[Business API]
    H --> A[Admin HTTP Handler]
    A --> M[Auth Policy CSRF]
    M --> R[Resource Registry]
    R --> C[CRUD Coordinator]
    C --> P[Data Provider]
    P --> G[GORM Adapter]
    G --> DB[(Host database)]
    C --> S[Host business services]
    C --> U[templ HTML]
    M --> L[Audit Sink]
    C --> L
```

### 3.1 核心约束

- Registry 持有编译好的资源描述，不持有 request state。启动注册、构建 Handler 时冻结，之后只读并发安全。
- HTTP 层解析协议、调用协调器、渲染 ViewModel；协调器统一授权、验证、错误映射、审计；Provider 仅执行已规范化的数据访问。
- 不在 templ 内访问数据库；没有 ORM 查询混入 UI；核心无 Gin/GORM import。
- 宿主拥有 DB、HTTP server、Logger、服务生命周期；Admin 不调用 ListenAndServe、不关闭 DB、不执行 AutoMigrate、不修改宿主全局中间件。
- 业务服务决定事务、锁顺序与幂等；Admin 不把任意业务写入包在通用长事务中。
- 单一 Admin 实例可挂载于一个前缀；多实例需独立 Cookie 名、Session namespace、Registry。

## 4. 公共 SDK API（拟定）

代码示例省略 import/部分具体实现；Codex 必须使真实示例可编译。核心根包名 admin；子包 adapters/ginadapter、providers/gormprovider。公共接口不得暴露内部类型。

```go
type Config struct {
    Title, BasePath string // /admin，绝对路径且无尾斜线
    PublicOrigin string   // 生产固定 https://example.com
    CookieName string
    SecureCookie bool
    SessionIdle, SessionAbsolute time.Duration
    DefaultPageSize, MaxPageSize int
    QueryTimeout time.Duration
    Development bool // 仅允许显式 localhost HTTP
}

type Dependencies struct {
    Authenticator Authenticator
    Sessions SessionStore
    Authorizer Authorizer
    Audit AuditSink
    Logger *slog.Logger
}

func New(cfg Config, deps Dependencies) (*Admin, error)
func (a *Admin) Register(r Resource) error
func (a *Admin) RegisterDashboard(d Dashboard) error
func (a *Admin) Handler() (http.Handler, error)
```

New 校验配置，缺认证/授权/审计依赖报错；禁止默认管理员和静默关闭保护。Handler 返回完整前缀可访问的 Handler，调用时冻结；重复调用返回同一已构建 handler。注册重复、无效路径、保留 slug、字段不支持等返回具体错误；不得 panic。宿主应在启动时处理错误并终止，不带错误配置运行。

```go
// ginadapter.Mount 的拟定契约：
func Mount(r *gin.Engine, a *admin.Admin) error
```

适配器挂载 GET /admin（重定向 /admin/）以及 /admin/*path 的 GET 与 POST，使用 gin.WrapH 或等价桥接；现有 Gin middleware 继续生效，完整 Request.URL.Path 交由核心路由，不重复 StripPrefix。未实现的方法返回 405；路径冲突启动失败（Gin 可能 panic，适配器应明确检测或转换为错误）；不注册全站 NoRoute。

## 5. Resource Registry

### 5.1 类型定义

```go
type Operation string
const (
    OpList Operation = "list"
    OpRead Operation = "read"
    OpCreate Operation = "create"
    OpUpdate Operation = "update"
    OpDelete Operation = "delete"
    OpAction Operation = "action"
)

type FieldKind string // string, text, int, decimal, bool, enum, datetime, uuid
type Field struct {
    Name, Label string // Name 为稳定逻辑名，不等同于 DB SQL
    Kind FieldKind
    List, Detail, Create, Update bool
    Searchable, Sortable, Filterable bool
    Required, Nullable bool
    MaxLength int
    Options []Option
}
type Option struct { Value, Label string }
type Resource struct {
    Name, Label, Group string
    Fields []Field
    Operations []Operation
    Provider DataProvider
    Actions []Action
    DefaultSort Sort
}
type Sort struct { Field string; Desc bool }
```

- Name 使用小写 kebab-case，长度 1–64；字段逻辑名 ASCII snake_case，禁止保留名（id、_csrf、_version、_intent 除约定用途）。ID 作为独立 Record.ID，默认详情与列表可见，不能编辑。
- 字段可见性、可编辑性、查询能力均独立且默认 false；Searchable/Sortable/Filterable 只能用于 List=true 的字段，防止泄露隐藏属性；显式声明允许字段，不接受模型所有字段自动曝光。
- Resource 默认无操作；至少 List 或 Read；Update/Delete/action 要求 Read。只有明确启用且 Provider 支持才注册对应行为。
- Fields/Actions/Operations 注册时深拷贝；校验名称唯一、合法默认排序、枚举值唯一、必填与 nullable 不冲突、字段类型与 Provider mapping 一致。无效配置 fail fast。
- Registry 内部接口：Register、Lookup、List、Freeze；List 按 Group、Label、Name 稳定排序，返回副本；不允许暴露原始 map。
- 权限过滤菜单及按钮仅为 UX；实际访问始终服务端校验。

### 5.2 Data Provider contract

```go
type Record struct {
    ID string
    Values map[string]any // 仅声明且该视图允许的字段
    Version string       // 可选不透明乐观并发 token
}
type ListQuery struct {
    Page, PageSize int
    SelectFields, SearchFields []string // 仅 core 根据 Registry 生成
    Search string
    Sort Sort
    Filters []Filter
}
type Filter struct {
    Field, Operator string
    Value any  // 已按字段类型校验
}
type ListResult struct {
    Rows []Record
    Total int64
}
type Mutation struct {
    Values map[string]any // 已通过字段白名单与解析
    ReturnFields []string // core 指定的返回投影
    Version string
}
type DataProvider interface {
    Capabilities() []Operation
    List(ctx context.Context, q ListQuery) (ListResult, error)
    Get(ctx context.Context, id string, selectFields []string) (Record, error)
    Create(ctx context.Context, m Mutation) (Record, error)
    Update(ctx context.Context, id string, m Mutation) (Record, error)
    Delete(ctx context.Context, id, version string) error
}
```

ListQuery.SelectFields/SearchFields、Get 的 selectFields、Mutation.ReturnFields 都由 core 从 Registry 生成，而非 HTTP 请求直接绑定；更新表单读取 Detail 与 Update 字段但不得把不可见秘密回填（MVP 要求 Update 字段同时 Detail=true）。Provider 实例绑定单个资源；不允许客户端指定表名、列名、JOIN 或原生 SQL。核心调用前验证 Resource、操作、字段、过滤器、分页；Provider 仍验证 mapping，并对返回数据投影至实际视图，防止自定义 Provider 把秘密字段意外带入响应。逻辑 ID 转换由 Provider 完成，ID 长度 128 bytes 以内；支持 integer/UUID 主键，复合主键延期。

错误协议：ErrNotFound、ErrForbidden、ErrConflict、ErrUnsupported、ErrUnavailable、ErrValidation（字段错误 map）；其余统一内部错误。context.Canceled/DeadlineExceeded 保留语义；禁止直接显示数据库错误。Provider 必须并发安全、尊重 context、不得修改共享 query 或 record map。

### 5.3 GORM Provider

```go
// schema mapping 由可信 Go 代码指定，Model 为 struct 指针
type Mapping struct {
    Model any
    PrimaryKey string // struct field name
    Fields map[string]string // logical field -> struct field name
    VersionField string // 可选整数版本列
    WritableOperations []admin.Operation
    AllowSoftDelete bool
}
func New(db *gorm.DB, mapping Mapping) (*Provider, error)
```

实现细节：

- 启动使用 GORM schema metadata 解析 struct 字段和 DB names，拒绝未知、重复、关联、嵌套、复杂类型及非法标识符。固定 Model，不读取请求中的表名。
- 每次从独立 db.WithContext(ctx).Model(...) 开始；List 与 Count 共用同一过滤条件，通过新的 query 构建，避免 statement 污染。
- Select 明确列；主键与 version 列仅用于内部逻辑；Record 返回逻辑字段，最后由核心按 List/Detail 投影。禁止 SELECT *、自动 Preload。
- 搜索仅在 Searchable 字段按 OR 执行；其他过滤按 AND；MVP 支持 eq、bool/enum eq、int/datetime gte/lte。字符串 contains 使用固定 LIKE 语法、显式 escape 字符与转义 %/_，不同数据库通过测试确认语义。
- SQL 值全部占位符绑定；Order 使用可信 schema column 和 clause.OrderByColumn，绝不拼接用户字符串。默认排序追加主键稳定 tie-breaker。
- 分页默认 20、上限 100，page 最大 10000；超范围 400；分页计算校验溢出。空页显示空状态，不偷偷修改 URL；Count 与 List 不是一致性快照，允许并发变化。
- Capabilities 根据 mapping 及 schema 确定；Read/List 默认支持，写能力须由可信配置显式开启（Mapping 增加 WritableOperations []admin.Operation）；Resource 注册时取交集，任何请求能力不一致报错。
- Create/Update 使用已知字段 map 或可信类型构造，保留 false、0、空字符串语义；禁止 Save 整个 model、Update 未白名单字段、忽略未知字段。唯一约束冲突映射 409。
- 修改与删除必须带主键；启用并发控制时 WHERE id AND version，更新 version+1；没有版本列的可写资源须显式接受 last-write-wins 并在 README 标注；财务和关键状态禁止使用该通用模式。
- Delete 默认不提供；仅当宿主明确启用且 model 支持预期软删除语义时开放；禁止 Unscoped、全表删除、级联删除配置；硬删除不属于 MVP。
- 数据库账号最小权限；通用 Provider 不负责用户级/租户级隔离。需行级授权的资源 MVP 必须自定义 scoped Provider 与策略（见 8），不可仅靠页面过滤。

## 6. CRUD、HTTP、交互契约

| Method | 路径（相对 BasePath） | 权限 |
|---|---|---|
| GET | / | Dashboard（认证后） |
| GET / POST | /login | 公开；POST 校验登录 CSRF |
| POST | /logout | 已认证 + CSRF |
| GET | /assets/* | 仅嵌入的公开静态资源 |
| GET | /r/{resource} | list |
| GET | /r/{resource}/new | create |
| POST | /r/{resource} | create |
| GET | /r/{resource}/records/{id} | read |
| GET | /r/{resource}/records/{id}/edit | update + read |
| POST | /r/{resource}/records/{id} | update |
| POST | /r/{resource}/records/{id}/delete | delete + read |
| GET | /r/{resource}/records/{id}/actions/{action} | action + read（确认表单、生成 intent） |
| POST | /r/{resource}/records/{id}/actions/{action} | action + read |

不使用 GET 变更状态；明确使用 POST（普通表单兼容 HTMX，不需要 method override）。未知资源 404；注册但禁止操作 403；不存在记录 404；非法参数 400；字段验证 422；并发冲突 409；CSRF 403；服务异常 500/503，超时 504。错误页面显示安全错误信息与 Request ID，不显示堆栈。

### 6.1 查询与表单协议

- GET query: page、size、q（最多 128 字符）、sort（逻辑字段）、dir=asc/desc、f.<field>.<op>；拒绝不支持字段、重复标量参数、非法 operator。切换筛选回 page=1，分页保留其他参数。
- POST Content-Type application/x-www-form-urlencoded；body 默认 64 KiB，通过 MaxBytesReader 限制并映射 413；仅允许业务白名单以及 _csrf、_version、_intent（自定义 action 的幂等 token）；拒绝重复字段、不可编辑字段、未知字段。
- 空值语义：缺失表示未提交；空字符串与 NULL 分离；nullable 使用明确的空值控件；checkbox 选项显式提交 true/false，不依赖未提交推断。
- 校验顺序：解析 → 字段白名单 → 类型转换 → 长度/枚举/范围 → required → resource/provider 业务验证；原则上 required 仅对 create 必填及已提交的 update 字段生效，不自动填零。
- datetime 使用明确时区的 RFC3339 规范值，UI 显示用户选择时区（MVP 默认 UTC）；decimal 用受限十进制字符串或定点 decimal 类型，避免 float；UUID 格式校验；不做隐式 string 到任意类型反射赋值。
- GET 请求可用 HTMX 局部替换 #admin-content；普通请求返回全页；响应 Vary: HX-Request。敏感页面 Cache-Control: no-store 且禁用 HTMX 历史快照。
- POST 成功普通请求 303 到 canonical detail/list；HTMX 返回 200 + HX-Redirect 到同前缀安全 URL，禁止开放重定向。422/409 返回表单 fragment，使用本地小型 JS 监听 htmx:beforeSwap，仅对预定错误状态允许 swap；其他失败显示统一通知。
- 登录过期：普通 GET 303 login；HTMX 401 + HX-Redirect；表单操作失效不得重放。用户重新登录后自行确认操作。不得在登录 URL 携带敏感参数。

### 6.2 自定义业务操作

```go
type Action struct {
    Name, Label string
    ConfirmMessage string
    Fields []Field // 使用 Create 标识该 action 的输入字段
    Handler ActionHandler
}
type ActionInput struct {
    Actor Principal
    RecordID string
    Values map[string]any
    IdempotencyKey string
}
type ActionHandler func(context.Context, ActionInput) (ActionResult, error)
type ActionResult struct { Message string }
```

Action 必须注册 handler、独立权限键、确认界面，危险操作要求非空理由。记录存在及授权检查后调用宿主 service；服务必须重新确认业务对象和状态（防 TOCTOU）。幂等 token 由服务端生成、与 actor/resource/record/action 绑定且过期；重复提交同 token 不应重复执行，关键操作由宿主 DB 唯一约束保护。禁止执行 shell、任意 SQL、无限制 HTTP endpoint；MVP 不支持批量和异步操作。

## 7. UI 设计与组件体系

视觉原则：独立原创后台 UI，信息密度适中，桌面侧边栏 + 顶栏 + 内容区，移动端抽屉导航；默认浅色，可通过 CSS 变量预留暗色扩展。使用系统字体、统一间距/颜色/状态样式。无需 SPA 路由或全局前端 store。

| 组件 | 职责 |
|---|---|
| Shell/Layout | HTML document、Meta、资产、Sidebar、Topbar、Main |
| Navigation | 分组菜单、active 状态、用户信息、退出按钮 |
| Breadcrumb/PageHeader | 层级、标题、允许的页面操作 |
| DataTable | 表头排序、列渲染、空态、行链接、可用 action |
| QueryToolbar | search、filters、清除、加载提示 |
| Pagination | 页码、上一/下一页、总计、保留查询 |
| DetailPanel | 字段 label/value、空值、日期格式 |
| Form/Field | text、textarea、number、decimal、select、bool、datetime、UUID |
| Dialog/ActionForm | 确认、理由、错误、提交防重复 |
| Alert/Flash | 成功、失败、字段级错误、安全 Request ID |
| Dashboard/Card | 宿主提供的只读统计、快捷资源项 |
| Login/ErrorPage | 登录表单、401/403/404/500 等 |

组件只接受已投影 ViewModel 和可信 URL，使用 templ 自动输出转义，不使用 templ.Raw 渲染用户输入。列表不直接渲染任意 HTML、链接需校验协议/路径。状态 badge 通过枚举映射固定类名，不拼接数据库值形成 CSS class。

Accessibility：每个控件有 label、错误与 aria-describedby 关联；键盘可访问，focus visible；弹窗 focus trap 与 Esc；HTMX swap 后将焦点移到错误/标题；aria-live 通知；颜色不能是唯一状态提示；表格允许局部横向滚动。

Dashboard contract：
```go
type Dashboard struct {
    Cards func(ctx context.Context, actor Principal) ([]StatCard, error)
}
type StatCard struct { Label, Value, Description string }
```
Dashboard 聚合由宿主提供，遵守权限、timeout 和脱敏；默认只展示有权访问的资源，不自动扫表计数；统计失败局部显示不可用。

### 7.1 资产与构建

- ui/assets/src/app.css：Tailwind 入口；@source 明确扫描 .templ 和 Go 静态类名；不依赖运行时动态 class。
- ui/assets/dist/app.css、htmx.min.js、admin.js、icons/：固定构建产物，由 Go embed.FS 打包；只允许 GET 白名单文件，正确 MIME、nosniff；不提供目录浏览。
- 版本化资产 URL（内容 hash 或 release hash），长缓存；动态页面不缓存。
- 提交 *_templ.go、编译 CSS、固定 JS、第三方许可证，保证 go get 后直接 go build。
- Makefile: generate、assets、fmt、test、race、lint、demo、verify-generated；CI 重建产物后 git diff --exit-code，生成器和依赖精确锁定。
- 建议 htmx 配置 allowEval=false、allowScriptTags=false、historyCacheSize=0、selfRequestsOnly=true；无 inline JS、无 CDN、无不可信 hx-*；确认版本实际支持并通过 CSP 浏览器测试。

## 8. 认证、授权与安全模型

参考 [OWASP Session Management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)、[CSRF Prevention](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)、[GORM Security](https://gorm.io/docs/security.html)。MVP 必须实现并验证以下安全约束，不能只在 README 声明。

### 8.1 身份和 Session

```go
type Principal struct {
    ID, DisplayName string
    Roles []string
}
type Authenticator interface {
    Authenticate(ctx context.Context, username, password string) (Principal, error)
    Resolve(ctx context.Context, id string) (Principal, error)
}
type Session struct {
    UserID string
    CSRFToken string
    CreatedAt, LastSeenAt, ExpiresAt time.Time
}
type SessionStore interface {
    Create(ctx context.Context, tokenHash string, s Session) error
    Get(ctx context.Context, tokenHash string) (Session, error)
    Touch(ctx context.Context, tokenHash string, now time.Time) error
    Delete(ctx context.Context, tokenHash string) error
}
```

- 管理员身份独立于 App 用户，不默认信任 JWT 或 Apple 登录用户。Authenticator 由宿主实现；demo 使用环境注入账号及 bcrypt/Argon2id 预计算密码哈希，不内置默认明文密码。失败文案一致，密码不得记录。
- 32 字节 crypto/rand opaque session token，base64url 传输，store 仅保存 SHA-256 token hash；Session 登录时重新生成，旧 session 删除，退出撤销。
- Cookie 默认 Secure、HttpOnly、SameSite=Lax、Path=/admin、无 Domain；使用唯一 CookieName；生产 PublicOrigin 必须 HTTPS；仅显式开发模式允许 loopback HTTP。
- 默认 idle=30m、absolute=8h，可配置，绝对截止不可延长；每请求 Resolve 当前用户角色，禁用账号/角色变更立即生效。Touch 原子且不能复活已撤销 session；store 失败拒绝访问。
- MemoryStore 仅验证 demo / 单实例内部使用，有并发锁、过期清理、容量上限、依赖时钟可测；不适用于多副本。生产宿主提供持久化/共享 SessionStore adapter，Redis adapter 可后续官方实现。
- 登录防暴力破解：按账户标识+可信 IP 的组合和全局窗口限流，建议 5 次/分钟/组合、20 次/分钟/IP，阈值可配；内存有界 TTL，单实例限制明确。代理 IP 仅从宿主显式信任代理取得，否则 RemoteAddr；不得直接信任 X-Forwarded-For。
- 登录页面使用短期预认证 CSRF token（服务器保存或签名绑定 cookie），成功后轮换；退出 POST + CSRF。

### 8.2 Authorizer

```go
type AccessRequest struct {
    Resource string
    Operation Operation
    Action string
    RecordID string // list/create 时为空
}
type Authorizer interface {
    Allowed(ctx context.Context, actor Principal, req AccessRequest) (bool, error)
}
```

MVP 提供静态 role → permission 显式映射（非完整 RBAC 管理 UI）。权限示例 users:list、users:read、users:update、wallets:action:grant-credits。默认 deny；未知角色/权限 deny；不设自动 superadmin bypass。检查顺序：会话 → 资源与 operation → CSRF（变更）→ 授权 → 数据读取/变更 → 审计。对 ID 路由在加载 record 前授权，避免可枚举泄漏；自定义 provider 若需行级隔离必须在查询时强制 scope，列表和 count 同步约束。通用 GORM Provider MVP 仅面向可信后台全局数据权限；多租户需求未支持，不能承诺隔离。

### 8.3 威胁与控制矩阵

| 威胁 | 必须实现的控制 | 验收 |
|---|---|---|
| 未授权/IDOR | 每条路由及 action 服务端检查；默认禁止；ID scope | 直接请求隐藏按钮对应路由仍 403 |
| CSRF | session token 常量时间比较，隐藏字段或 X-CSRF-Token，Origin 严格等于 PublicOrigin；Origin 缺失时验证 Referer，均缺失拒绝；login 同样保护 | 跨站、缺失、错误 token 全失败 |
| SQL injection | 参数绑定、标识符白名单、构造 order/filter | payload 作为值，无越权或 SQL 报错泄露 |
| Mass assignment | 允许字段显式解析；拒绝未知、重复 | password_hash、balance 不能注入 |
| XSS | templ 转义、URL 安全、无用户 HTML/脚本；CSP | stored XSS 渲染为文本 |
| Session fixation | 登录轮换、登出撤销、绝对/空闲过期 | 旧 cookie 无法访问 |
| 敏感数据 | 禁止秘密字段/请求体/响应体进 UI、日志、HTML、filter、audit | 响应全文与日志扫描无秘密 |
| 点击劫持 | CSP frame-ancestors 'none'、X-Frame-Options DENY | header 测试 |
| 缓存泄漏 | no-store、hx-history=false、禁用历史缓存 | 浏览器后退不恢复敏感 snapshot |
| DoS | 请求/表单/分页/查询时间限制、登录限流、上下文取消 | 大 payload 413、超时受控 |
| 路径穿越/开放重定向 | 资源 ID 解析、URL encode、安全前缀重定向、asset allowlist | ..、编码斜杠、外部 next 拒绝 |
| 并发/重放 | version 条件更新、action 幂等、禁用双击非安全保证 | 并发一次成功、冲突 409 |
| 审计篡改 | 独立 sink、最小权限、禁止 Admin CRUD 审计表 | 未授权不能删改日志 |

建议 CSP: default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'。兼容性通过真实浏览器验证，禁止为方便直接放开 unsafe-inline/unsafe-eval；宿主 HTTPS 层配置 HSTS。Admin headers 不覆盖宿主业务全局设置。默认禁止跨域 CORS。

### 8.4 审计 contract

```go
type AuditEvent struct {
    Time time.Time
    RequestID, ActorID, Resource, RecordID string
    Operation Operation
    Action, Outcome, ErrorCode string
    Reason string // 仅经安全规则处理后的受控理由
    ChangedFields []string // 不含值
}
type AuditSink interface {
    Append(ctx context.Context, event AuditEvent) error
}
```

记录登录成功/失败（账号标识可哈希）、退出、拒绝、变更意图及结果；默认不记录原始字段值、token、密码、AI payload。Request ID 由可信中间件生成或严格校验。写操作先持久记录 intent，失败则 fail closed 不执行。变更提交后追加 outcome；若失败返回“操作可能已完成，请核对”并告警，不自动重试 mutation。通用 sink 与 provider 不保证原子提交；关键业务必须在宿主同一事务内持久化业务审计/账本事件并提供幂等查证；不要宣称通用审计 exactly-once。内存 sink 用于测试，stdout JSON sink 用于 demo；生产建议持久 append-only sink，日志访问与保留由宿主管理。

## 9. 目录结构

```text
go-admin-framework/
  admin.go                 # New/Register/Handler
  config.go
  resource.go              # public contracts
  provider.go
  auth.go
  action.go
  audit.go
  dashboard.go
  errors.go
  internal/
    registry/               # frozen descriptors
    web/                    # net/http routes & middleware
    crud/                   # orchestration
    validate/               # typed query/form parsing
    viewmodel/              # safe projections
    security/               # csrf/session/rate limit
  adapters/ginadapter/
    mount.go
    mount_test.go
  providers/gormprovider/
    mapping.go
    query.go
    mutation.go
    provider_test.go
  authn/                    # reusable example auth helpers
  session/memory/
  policy/static/
  audit/slog/
  ui/
    layout/
    components/
    pages/
    assets/
      assets.go
      src/app.css
      dist/app.css
      dist/htmx.min.js
      dist/admin.js
  examples/
    nethttp/
    gin-gorm/
    clausentry-mock/
  tests/
    integration/
    e2e/
  docs/
    quickstart.md
    resource.md
    custom-provider.md
    security.md
    integration-clausentry.md
  .github/workflows/ci.yml
  go.mod
  go.sum
  package.json
  package-lock.json
  Makefile
  README.md
  LICENSE
  NOTICE
  SECURITY.md
  CONTRIBUTING.md
  CHANGELOG.md
```

单一 Go module 起步；若 root import 出现第三方依赖图问题再拆子 module，MVP 不引入 workspace 管理复杂度。internal 与 root 禁止循环依赖；若内部模块需共享契约，将类型放入公开 core 子包并由根包 alias，避免双份定义。Gin/GORM adapters 依赖 core，不反向依赖。

## 10. 通用集成示例（拟定代码）

```go
// existing db and gin engine supplied by host
a, err := admin.New(admin.Config{
    Title: "My Admin", BasePath: "/admin",
    PublicOrigin: "https://api.example.com",
    SecureCookie: true,
}, admin.Dependencies{
    Authenticator: hostAdminAuth,
    Sessions: sessionStore,
    Authorizer: policy,
    Audit: auditSink,
    Logger: logger,
})
if err != nil { return err }

p, err := gormprovider.New(db, gormprovider.Mapping{
    Model: &User{}, PrimaryKey: "ID",
    Fields: map[string]string{
        "email": "Email", "status": "Status", "created_at": "CreatedAt",
    },
})
if err != nil { return err }

err = a.Register(admin.Resource{
    Name: "users", Label: "Users", Group: "Accounts",
    Provider: p,
    Operations: []admin.Operation{admin.OpList, admin.OpRead},
    Fields: []admin.Field{
        {Name: "email", Label: "Email", Kind: "string",
            List: true, Detail: true, Searchable: true},
        {Name: "status", Label: "Status", Kind: "enum",
            List: true, Detail: true, Filterable: true,
            Options: []admin.Option{{Value:"active", Label:"Active"},{Value:"disabled",Label:"Disabled"}}},
        {Name: "created_at", Label: "Created", Kind: "datetime",
            List: true, Detail: true, Sortable: true},
    },
    DefaultSort: admin.Sort{Field: "created_at", Desc: true},
})
if err != nil { return err }
return ginadapter.Mount(router, a)
```

标准 HTTP 用 a.Handler() 后挂载完整路径 /admin 和 /admin/；无需 Gin、GORM（使用自定义 DataProvider）。两个示例应无外部账户即可本地运行，必须由 README 告知如何初始化 demo 管理员 hash，禁止公开默认登录。

## 11. Clausentry 集成（首个真实使用场景）

依据用户现有 Clausentry_Backend_MVP.md v2.0：Thin Gateway, Fat Client；App 客户端执行 Agent loop，服务端仅负责账户、Apple 支付、credits 账本、模型代理、usage、对账与风控。该设计原本排除网页后台，故本项目作为后续可选集成，不修改原 MVP 的完成标准。

### 11.1 资源权限矩阵

| Resource | 来源表 | 显示白名单（示例） | 通用 CRUD |
|---|---|---|---|
| Users | users | public_id/status/created_at | List/Read |
| Subscriptions | subscriptions | user_id/product_id/environment/status/expires_at/auto_renew | List/Read |
| IAP Transactions | iap_transactions | user_id/environment/transaction_id/state/purchased_at/expires_at | List/Read |
| IAP Notifications | iap_notifications | type/subtype/status/attempts/next_retry_at | List/Read |
| Wallets | wallets | user_id/available/frozen/version/blocked | List/Read |
| Credit Grants | credit_grants | source_type,total,available,frozen,consumed,expired,revoked,expires_at,status | List/Read |
| Credit Ledger | credit_ledger | wallet_id/event_type/delta_*（逐字段注册）/created_at | List/Read |
| AI Requests | ai_requests | request_id,user_id,model_id,status,usage_status,token counters（逐字段注册）,cost_micros,charged_credits,duration_ms,error_code,created_at | List/Read |
| AI Models | ai_models | public_model_id,provider_id,enabled | List/Read |
| Reconciliation Cases | reconciliation_cases | request_id,reason_code,state,attempts,next_retry_at,resolution_code | List/Read |

禁止展示：user_sessions.refresh_hash、Apple token/签名原文、config_ref 指向秘密内容、上游 API key、任何合同文本、prompt、AI response、工具参数、用户文档及会话记录。用户数据仅必要元数据；不为 Admin 增加 AI 内容持久化，不读取客户端 BYOK key。

### 11.2 权限与自定义服务操作

角色 support-viewer（限定用户/订阅/请求元数据）、billing-viewer（支付/账本只读）、ops-operator（对账重试）、billing-operator（受控额度赠送）；通过静态策略明确授予。角色是宿主独立管理身份，不是 App 用户权限。

| Action | 目标 | 必须遵循的业务限制 |
|---|---|---|
| grant-credits | Wallet | 数量正整数且限额、理由、幂等键；调用 wallet service，在事务中写 grant/ledger；锁顺序依宿主规则 |
| block-wallet | Wallet | 确认原因、调用风控 service，不直接更新 blocked |
| retry-reconciliation | Case | 仅合法状态可重试，调用已有对账调度逻辑，不盲目再次请求 AI 或支付 |
| recheck-subscription | Subscription | 重新查询获准 Apple 服务、环境校验；不得手工伪造有效权益 |

首期只实现 mock grant 和 retry action，真实动作在宿主已有等价 Service 并审计测试后启用。若不存在就保持只读，不补写财务模型，不直接操作生产数据库。以下为示意，不假定 Clausentry 已有此方法签名：

```go
type GrantService interface {
    GrantAdminCredits(ctx context.Context, cmd GrantCommand) error
}
type GrantCommand struct {
    WalletID, ActorID, Reason, IdempotencyKey string
    Credits int64
}
// handler closure invokes host service
func grantAction(s GrantService) admin.ActionHandler {
    return func(ctx context.Context, in admin.ActionInput) (admin.ActionResult, error) {
        n, ok := in.Values["credits"].(int64)
        reason, reasonOK := in.Values["reason"].(string)
        if !ok || n <= 0 || !reasonOK || strings.TrimSpace(reason) == "" {
            return admin.ActionResult{}, admin.ErrValidation
        }
        err := s.GrantAdminCredits(ctx, GrantCommand{
            WalletID: in.RecordID, ActorID: in.Actor.ID,
            Reason: reason, IdempotencyKey: in.IdempotencyKey, Credits: n,
        })
        return admin.ActionResult{Message: "Grant recorded"}, err
    }
}
```

注意：实际服务还必须校验业务上限、钱包状态、actor 权限及 idempotency payload scope。任何失败不能报告成功；重复幂等键与不同输入应冲突。

### 11.3 Dashboard 与部署

只读统计可由宿主聚合服务提供：注册用户数、有效订阅数、24h AI 请求数、失败率、按模型 usage、待对账数量；金额显示货币/单位，额度与真实货币分开，环境分开，日期统一 UTC。没有数据时显示 unavailable 而非猜测 0。避免对大表每次实时全量 count，使用已有索引、缓存或宿主聚合。

在 clausentry-server/internal/adminpanel/ 放注册与 adapter 代码，cmd/server/main.go 根据 ADMIN_ENABLED 接入；默认 false。dev/prod 独立 Cookie、会话、DB、配置。生产 Nginx 反代 /admin/ 至同一 Go 服务，建议附加 VPN/访问限制及 TLS；保留 /health、/v1 路由与原 API JSON 格式。禁止把数据库账号或管理员凭证提交 Git。实际集成先在隔离 dev DB 和合成数据验证，生产开启须人工审批。

## 12. 测试方案与 CI

| 范围 | 关键用例 |
|---|---|
| Core unit | Config 默认值/校验、Registry freeze/重复/深复制/并发、权限矩阵、错误映射 |
| Query/form unit + fuzz | 负数/溢出/重复键/未知字段/编码边界/空值/decimal/UUID/时间/枚举/注入 |
| Security unit | login CSRF、权限拒绝、Session rotate/expire/revoke、cookie flags、rate limiter TTL/容量 |
| Provider integration | SQLite 临时数据库、MySQL 8 容器；ID、排序 tie-breaker、搜索 escape、筛选+count、零值、唯一冲突、soft delete、版本并发 |
| HTTP integration | httptest 端到端登录、query、只读/可写、422、409、303、HTMX fragment、404/405、ASSET MIME、CSP |
| Gin integration | mount prefix、宿主 middleware、host /health /v1 路由不受影响、重复/冲突挂载 |
| Browser e2e | 登录/退出、键盘导航、筛选分页、普通表单无 JS、HTMX 局部刷新、校验错误、session expiry、CSP 无错误 |
| Clausentry mock | 禁止敏感字段、禁止财务 CRUD、授权 grant/retry、幂等重复、账本不变量 fixture |
| Reliability | race、并发查询、ctx cancel、超时、store/sink 失败、audit intent fail closed、outcome failure |
| Supply chain | go vet、govulncheck、依赖与许可证检查、资产生成可重现 |

测试数据全部合成；SQLite 不替代 MySQL 并发/SQL 语义验证。MySQL 测试使用 CI 独立数据库，每次清理测试 fixture，不连接生产。覆盖率建议核心语义包 ≥80%（质量目标非唯一门槛）；安全关键分支必须有断言。Fuzz CI smoke 5–10s，较长本地或 nightly。

基础性能验收（目标，不是实测结果）：10 万行合成表、有适用索引，分页 20 条，记录 p50/p95、SQL 次数和资源占用；本地固定硬件、并发 10、预热、记录数据与环境；目标 p95 < 500ms，默认一次 count+一次 list，无 N+1。若未达标先分析执行计划和查询边界，不引入缓存掩盖错误。

CI 建议：
```bash
go fmt ./...
go vet ./...
go test ./...
go test -race ./...
go build ./examples/...
make verify-generated
make test-mysql
make test-e2e
govulncheck ./...
```
go fmt 在 CI 应以 git diff 检查未格式化文件；依赖版本必须在 go.mod/go.sum、package-lock 与工具锁中固定。release 前 clean clone 且不安装 Node/templ CLI 验证消费者 go build。

## 13. 分阶段 Codex 开发计划

每阶段独立 PR/commit，必须先列出修改文件、测试和风险，完成后提供可执行命令及真实结果；严禁声称未运行的测试通过。计划 7–10 个开发日为粗略目标，安全与真实宿主集成可能延长，不能为赶时间跳过测试。

| 阶段 | 任务 | 可观察验收 / 阻塞条件 |
|---|---|---|
| P0 基线 | 初始化 repo、选名、锁版本、许可证、README、Makefile、CI；验证 templ/HTMX/Tailwind 构建链 | clean clone 可重建并 go build；记录版本矩阵，竞品名称不冲突 |
| P1 Core & Mount | Config、公共 contracts、Registry freeze、net/http routing、Gin adapter、asset embed、layout | demo /admin/ 可打开（只用安全的测试认证）；路由冲突、其他业务路由测试通过 |
| P2 Security | Authenticator、MemoryStore、static policy、CSRF、rate limiting、audit、headers | 无默认密码；未登录/未授权/CSRF/过期/审计前置失败全部拒绝 |
| P3 Read Engine | typed fields、GORM mapping、List/Get、search/filter/sort/page、table/detail | SQLite+MySQL；query 白名单、投影、注入/隐藏字段测试；普通 HTTP 与 HTMX 均可用 |
| P4 Mutations | typed form、create/update/soft delete、validation、version、error/PRG、audit | 0/false/null、422、409、禁止硬删、重复提交与拒绝操作测试 |
| P5 Actions & UI | action form/confirm、idempotency contract、dashboard、responsive/a11y、browser e2e | action 单独授权、服务调用、重复 token 测试；CSP/无 JS smoke |
| P6 Clausentry | mock resources、只读 views、模拟业务 action、集成说明 | mock 禁用敏感字段；不得直改财务表；模拟账本不变量成立；真实项目仅 dev 验证 |
| P7 Release | 文档、截图、示例、依赖许可证、security review、release notes | 所有 P0 gate 通过；无高危未处理问题；人工选择发布 tag v0.1.0 |

### 13.1 分阶段任务清单

- [ ] P0-01 确定 module path 与 MIT 文件；创建依赖锁及 CI。
- [ ] P0-02 最小 templ 页面、HTMX 本地脚本、Tailwind build 与 go:embed 验证。
- [ ] P1-01 Core API + registry 单测；P1-02 两个 HTTP adapter + path tests。
- [ ] P1-03 layout、asset handler、404/405；不暴露未经 P2 保护的业务 endpoint。
- [ ] P2-01 认证、SessionStore、Cookie；P2-02 CSRF/login rate limit。
- [ ] P2-03 Authorizer、审计和安全 header；P2-04 fail-closed tests。
- [ ] P3-01 parser 与 ViewModel；P3-02 GORM mapping/query；P3-03 列表/详情 HTML；P3-04 MySQL+注入回归。
- [ ] P4-01 form parser；P4-02 provider write；P4-03 版本冲突/软删除；P4-04 PRG/error/audit。
- [ ] P5-01 action contract、幂等示例；P5-02 Dashboard；P5-03 UI/a11y/E2E。
- [ ] P6-01 Clausentry fixture/注册；P6-02 mock billing/ops flow；P6-03 dev 集成文档。
- [ ] P7-01 CI 全绿、依赖审查；P7-02 英文 README + 中文快速入门；P7-03 安全审查和 release checklist。

### 13.2 Definition of Done

每一任务必须包含实现、单测或集成测试、文档更新（如变更公共契约）、gofmt/templ fmt、无 TODO 占位主流程、无编译错误。不得借阶段任务重写无关模块。Public API 不兼容调整需同步本文与所有示例；安全模型削弱必须人工 review；未获批准不得推送、创建公开 release 或连接生产。

## 14. 开源发布与后续演进

README 英文优先，中文 README.zh-CN.md；包含 30 秒定位、截图、架构、quickstart、resource example、security caveats、版本/数据库支持矩阵、许可证、贡献入口。SECURITY.md 提供私下漏洞报告流程（真实联系渠道由维护者填写），不要公开披露未修复漏洞细节。GitHub issue 模板区分 bug、feature、security。不承诺未实现的 adapter 或认证。

v0.2 候选：共享 SessionStore、持久审计 adapter、可配置主题、关系字段；v0.3 候选：PostgreSQL、更多 router adapter、明确 row-level scope API；后续视真实用户需求考虑导出、RBAC UI、批量 action。优先让 Clausentry 与第二个 Go 项目可用，再抽象公共扩展点。

## 15. Codex 实现指令（复制到仓库首个任务）

> 以本文件作为 v0.1 设计规格，先检查仓库现状，建立阶段任务清单。仅执行当前指定阶段，不提前实现后续功能。先说明依赖、目录与接口设计，再编码；用可复现命令执行测试，遇到失败先定位并修复。保持 Core 不依赖 Gin/GORM；默认所有业务资源和写操作关闭，采用显式字段白名单。不得引入 SPA、复杂插件框架、生产默认密码、数据库自动迁移、任何真实用户秘密或财务直接写入。真实 Clausentry 项目只通过 host Service 集成，当前以合成 fixture 实现。每次完成输出变更文件、已执行测试及结果、失败/未验证项、与规格差异、下一阶段建议。未经明确指令不推送 GitHub 或发布。若发现接口设计矛盾，优先安全、可测试与最小实现，记录 ADR 并同步测试/文档。

## 16. 参考资料与验证说明

以下为设计依据；实际版本、兼容性、API 行为须在 P0 及后续测试中验明，不把规格示例当作现成 API。

- Go embed: https://pkg.go.dev/embed
- Go net/http: https://pkg.go.dev/net/http
- Gin: https://gin-gonic.com/
- GORM: https://gorm.io/docs/
- GORM Security: https://gorm.io/docs/security.html
- templ Components: https://templ.guide/core-concepts/components/
- templ CLI: https://templ.guide/developer-tools/cli/
- HTMX documentation: https://htmx.org/docs/
- Tailwind CLI: https://tailwindcss.com/docs/installation/tailwind-cli
- OWASP CSRF: https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html
- OWASP Session: https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html
- GoAdmin: https://github.com/GoAdminGroup/go-admin
- QOR Admin: https://github.com/qor/admin
- QOR5: https://github.com/qor5/admin
- go-admin-team: https://github.com/go-admin-team/go-admin
- Django Admin: https://docs.djangoproject.com/en/stable/ref/contrib/admin/
- 内部依据：Clausentry_Backend_MVP.md v2.0（2026-12-02），Web Admin 为其原 MVP 非目标；本框架以可选增量集成方式接入。

