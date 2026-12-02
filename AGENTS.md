# AGENTS.md

给在这个仓库里工作的编码 agent（和人）看的上手文档。

## 这是什么

**corner** — 一个匿名留言墙。访客写一句话（≤200 字符），别人可以点赞；只有写它的
浏览器（凭本地生成的 `did`）能删掉它。单进程 Go 二进制 + 一个 SQLite 文件，服务端
渲染，无前端框架。

## 技术栈与理由

| 选择 | 理由 |
|---|---|
| Go 标准库 `net/http` | 路由用 Go 1.22+ 的方法+通配符模式（`GET /p/{hashid}`），不需要 chi/gorilla |
| `html/template` 服务端渲染 | 首屏 SSR、无 JS 框架；客户端只有 ~300 行 vanilla JS 做增强 |
| `modernc.org/sqlite` | 纯 Go、无 cgo → `CGO_ENABLED=0` 出静态二进制，distroless 可跑 |
| `speps/go-hashids/v2` | 把自增 id 映射成 6 位公开短 id（salt 来自 env） |

依赖**只有**上面两个第三方包。不要加更多。

## 本地跑

```bash
# Go 版本由 mise 管理（见 mise.toml，1.27.x）
mise install

# 环境变量：本机开发值都在 .env.example 里
cp .env.example .env
set -a; . ./.env; set +a

go build ./...          # 编译
go run ./cmd/corner     # 起服务，默认 127.0.0.1:8080
```

服务会在 `DB_PATH`（默认 `./data/corner.db`）自动建库并灌 26 条种子数据。
`DEV=1` 时允许缺 `BASE_URL` / `HASHIDS_SALT`（用开发默认值）。

## 测试

```bash
go test ./...            # 全部
go test -count=1 ./...   # 强制不走缓存（验收时用这个）
go test ./internal/web/ -run TestHomeRendersTwelveCards -v   # 单个
```

测试不打网络、不依赖外部服务；store 测试用 `t.TempDir()` 里的临时 SQLite 文件。
web 层测试用 fake store + 注入的时钟（`Deps.Now`），可以停在同一个 6 小时 bucket 里。

## 目录结构

```
cmd/corner/            main.go：装配 config → store → ids → web，优雅停机
internal/
  config/              读环境变量，一次性校验；缺 BASE_URL/HASHIDS_SALT 直接启动失败
  store/               唯一碰 SQL 的包。open/migrate/查询/写入/统计；嵌入迁移 SQL
  web/                 HTTP 层：路由、中间件、handler、模板渲染、JSON API、admin
  render/              嵌入的模板 / 静态资源 / 内联脚本；CSP hash 与资产版本号
  feed/                首页六小时轮换（Mix64 + bucket）与便笺的五维展示类
  ids/                 hashids 编解码（内部 id ↔ 公开短 id）
  text/                正文清洗、脏词过滤、相对时间标签、did 校验
  abuse/               跨站写保护（Sec-Fetch-Site / Origin），无 IP 参与
```

依赖方向：`web → {store, render, feed, ids, text, abuse} → 标准库`。`store` 不认识
HTTP，`web` 不写 SQL。

## 改代码前必读

1. **`SPEC.md`** — 产品契约：数据模型、隐私红线、行为定义。
2. **`DESIGN.md`** — 工程设计：分层、缓存、限流（没有）、部署约束。
3. 改 UI 还要读 **`DESIGN-UI-V2.md`** — 便笺墙的完整视觉/交互规范（8px 网格、五维
   类名、动效预算）。

## 红线（这些不是“建议”，是设计决定）

- **不引外链**：字体、图标、图片、脚本一律内联或同源。没有 CDN。
- **不加前端框架**：没有 React/Vue/Alpine/htmx，`app.js` 是 vanilla。
- **不做 rate limiting**：进程不读客户端地址（`RemoteAddr`/`X-Real-IP`/
  `X-Forwarded-For` 都不碰），没有任何 per-IP 状态。
- **不存 IP**：日志里也不打。
- **搜索用 `LIKE` + `ESCAPE '\'`**，不上 FTS5。
- **首屏必须 SSR**：无 JS 时页面要能读（只是写不了）。
- **CSP 不放宽**：`style-src 'self'`，所有尺寸/颜色/倾斜都是离散类名，无 inline style。
- **隐私**：不存 IP/UA/referrer；唯一时间戳是 `created_at`；时间显示只到“今天/昨天/
  N 天前”。
- **样式表 8px 纪律**：除 1px 边线、2px 便笺圆角、4px 控件圆角/图标外，不允许非 8
  倍数的 px。

## 提交规范

Conventional Commits：`feat:` / `fix:` / `docs:` / `chore:` / `refactor:` /
`test:`。主题行用中文或英文都行，但要在正文里说清“为什么”（尤其偏离 DESIGN.md 时）。
每完成一个可运行/可验证的单元就提交。

## 部署

见 **`DEPLOY.md`**：Docker 多阶段构建（distroless 静态），docker compose 单服务，
绑定 `127.0.0.1:8080`，由外部 nginx 网关反代并终结 TLS。
