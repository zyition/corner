# DEPLOY.md

部署 corner 到一台已有 nginx 网关的机器（域名 + TLS 都在网关上）。

前置条件：

- 机器上有 Docker + docker compose plugin。
- 域名的 A/AAAA 记录指向这台机器，nginx 已经配好 server 块和证书。
- 机器规格参考：1 vCPU / 1 GB RAM 就够。

## 1. 拉代码并配置

```bash
git clone https://github.com/zyition/corner.git && cd corner
cp .env.example .env
```

编辑 `.env`，三个必填：

| 变量 | 要求 |
|---|---|
| `HASHIDS_SALT` | ≥ 8 字符的随机串，**一旦上线不能再改**（改了所有 `/p/{hashid}` 链接失效）。生成：`openssl rand -hex 24` |
| `ADMIN_TOKEN` | 长随机串（管理接口的口令）。留空则管理接口整体 404 |
| `BASE_URL` | 对外域名，含 scheme、不带末尾斜杠，如 `https://corner.example.com` |

可选：`DISPLAY_TZ`（默认 Asia/Shanghai，决定“今天/昨天”的口径）、`LOG_LEVEL`。

## 2. 启动

```bash
docker compose pull
docker compose up -d
curl -fsS http://127.0.0.1:8080/healthz      # → ok
```

镜像从 GHCR 拉取：`ghcr.io/zyition/corner:latest`，由 CI 在每次 push 到 main 时
自动构建推送（见 `.github/workflows/docker.yml`）。

**首次发布后记得把镜像设为 public**：GitHub 仓库页 → Packages → `corner` →
Package settings → 底部 Danger Zone → Change visibility → Public。新推送的
package 默认 private，private 时 VPS 上要先 `docker login ghcr.io` 才能 pull；
设为 public 后免 login 直接拉。同时打上 v* tag 的版本号镜像
（如 `ghcr.io/zyition/corner:v1.0.0`）也在同一个 package 里。

compose 已把端口绑定在 `127.0.0.1:8080`（只监回环，不暴露公网）。要换宿主机端口或调
整资源限制，不用改本文件：所有部署变量都有 `${VAR:-default}` 默认值，在 `.env` 里
覆写即可，详见下面的「换端口/改资源限制」。

本地构建仍可用作备选：在仓库目录 `docker build -t ghcr.io/zyition/corner:latest .`
后 `docker compose up -d`（compose 里的 `image` 名字即被本地镜像满足；细节见
compose 文件顶部的注释）。

## 3. nginx 上游

一个最小可用的 location 块（放进已有的 server 块）：

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_http_version 1.1;
}
```

说明：

- 服务**不读**任何 `X-Forwarded-*` / `X-Real-IP`，加这些头只是为了网关自己的访问日志
  能记到真实地址；不加也不影响功能。
- 不要给上游配 `proxy_cache`：应用已带 `Cache-Control` / `ETag`，再加一层是重复劳动。
  HTML 路由是 `no-cache`（浏览器每次使用前都会带 `If-None-Match` 来 revalidate，
  没变就 304），静态资源带 content-hash 版本串、`immutable` 一年——部署新版本后
  HTML 里的 `?v=` 引用立即指向新资源，网关和浏览器都不需要任何刷新配置。
- TLS、HTTP→HTTPS 跳转、HSTS 都在网关已有的 server 块里，与应用无关。

## 4. 健康检查

```bash
curl -fsS http://127.0.0.1:8080/healthz     # 200 ok
```

失败时返回 503（数据库打不开）。`docker compose ps` 看 container 状态，日志用
`docker compose logs -f corner`（JSON 行）。

容器**没有** HEALTHCHECK 指令：运行镜像是 distroless，没有 shell。要接入外部监控就
用上面的 curl；网关侧也可以对上游做被动健康检查。

## 5. 数据与备份

数据在命名卷 `corner-data`，挂载到容器 `/data`，里面是：

```
corner.db  corner.db-wal  corner.db-shm
```

备份（WAL 模式下**不要**直接 cp 主文件，可能拿到不一致的快照）：

```bash
# 方式 A：停服后冷备（最简单，几秒钟不可用）
docker compose stop corner
docker run --rm -v corner_corner-data:/data -v "$PWD:/backup" alpine \
  cp /data/corner.db /backup/corner-$(date +%F).db
docker compose start corner

# 方式 B：不停服，用 sqlite3 在另一个容器里做在线快照
docker run --rm -v corner_corner-data:/data -v "$PWD:/backup" \
  keinos/sqlite3:latest sqlite3 /data/corner.db ".backup /backup/corner-$(date +%F).db"
```

恢复：停服 → 把 `.db` 文件放回卷里（删掉旧的 `-wal`/`-shm`）→ 起服。

## 6. 升级

```bash
git pull
docker compose pull && docker compose up -d
```

`pull` 拉到 CI 刚推的最新镜像，`up -d` 用新镜像滚动替换容器。数据库 schema 迁移在
启动时自动执行（版本化、幂等，记录在 `schema_migrations` 表），无需手工步骤。

回滚：把 `docker-compose.yml` 里 `image` 的 tag 换成上一个已知好的版本
（`sha-<短hash>` 或 `v<版本号>`），再 `docker compose up -d`
（迁移只向前，不回退）。

## 7. 换端口/改资源限制

`docker-compose.yml` 里所有环境相关参数都走 `${VAR:-default}` 语法，默认值写在
compose 文件里，不设就生效：

| 变量 | 默认 | 作用 |
|---|---|---|
| `HOST_BIND` | `127.0.0.1` | 宿主机绑定地址，保持回环（网关同机反代） |
| `HOST_PORT` | `8080` | 宿主机端口 |
| `CONTAINER_PORT` | `8080` | 容器内端口（`ADDR` 由它拼出） |
| `MEM_LIMIT` | `256m` | 容器内存硬顶（`mem_limit` / `memswap_limit` 同值） |
| `GO_MEMLIMIT` | `192MiB` | Go 堆软限制（`GOMEMLIMIT`），须明显小于 `MEM_LIMIT` |

例：宿主机 8080 被占，换到 9090 —— 在 `.env` 里加一行：

```bash
HOST_PORT=9090
```

然后 `docker compose up -d` 重新创建容器即生效（compose 在创建容器时读 `.env`）。
nginx 网关的 `proxy_pass` 若也指向 8080，记得同步改成 `http://127.0.0.1:9090;`。

同样的方式可改 `HOST_BIND`（保持回环或网关可达的内网地址，**不要设 0.0.0.0**——
应用没有公开读的鉴权）、`CONTAINER_PORT`、`MEM_LIMIT` 和 `GO_MEMLIMIT`。收紧内存
时先降 `GO_MEMLIMIT` 再降 `MEM_LIMIT`，两者保持 ~64 MiB 余量。

## 8. 常见问题

**`database is locked`（日志里偶发）**
SQLite 单写者。应用已经开了 WAL + `busy_timeout(5000)` + 写事务重试，正常流量不会
遇到；如果高频出现，通常是数据目录被多个进程同时打开（例如宿主机 sqlite3 长事务没
结束），或者卷被两个容器共享。确认只有一个 corner 容器在跑。

**端口冲突 `bind: address already in use`**
8080 被占了。在 `.env` 里设 `HOST_PORT=9090` 后 `docker compose up -d`
（见「换端口/改资源限制」），或找到占用者：`ss -ltnp | grep 8080`。

**改了 `HASHIDS_SALT`，旧链接全 404**
这是设计行为：短 id 是用 salt 从内部 id 派生的，salt 一变所有已分享的链接都失效。
salt 必须**上线前定好、之后不动**。真要换，接受全部旧链接作废，并且用户浏览器里
`localStorage['corner.mine']` 记录的“我写的”也会失效（删不了旧帖）。

**`.env` 改了没生效**
compose 只在创建容器时读 `.env`，`docker compose up -d` 重新创建即可
（`docker compose up -d --force-recreate`）。

**想看某个帖子的原文**
管理接口：`curl -H "X-Admin-Token: $ADMIN_TOKEN" https://<域名>/api/admin/posts?q=关键词`。
管理接口没有对外页面，只能这么调。
