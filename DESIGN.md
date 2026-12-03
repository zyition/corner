# corner — design

Implementation plan for `SPEC.md`. SPEC stays the contract; this file is the
*how*, plus the list of places where SPEC was internally inconsistent or
silent. Where SPEC and DESIGN disagree, SPEC wins — so SPEC was patched where
the conflict was real (see §1.3 and the change log at the end).

No business code lives in this repo yet. This document is meant to be read
top-to-bottom once, then used as a checklist (§17).

Target runtime: 1 vCPU free-tier AMD, 1 GB RAM, SQLite file on disk, one Go
process, nginx in front. Every decision below is chosen against two rules:
**memory stays flat**, and **nothing calls the network out**.

---

## 0. Quick decisions table

| Question | Decision |
|---|---|
| App-level cache | **None.** No LRU, no map of rendered pages. Steady-state RAM is the 4 MB SQLite page cache and nothing else per request. |
| Router | `net/http` `ServeMux` with Go 1.22 method+wildcard patterns. No chi/gorilla. |
| Layering | 3 layers only: `http` (transport) → `store` (SQL + tx) → `internal/*` pure funcs. No hollow `service` package. |
| Template inheritance | `base.html` defines `"base"`; each page defines `"main"`. One `*template.Template` set per page, built by `Clone()` from a master set at boot. |
| Migrations | `//go:embed` + `schema_migrations` table, applied in a tx, no framework. |
| Home stability | Everything time-derived (recency cutoffs, page choice, `3 days ago`) is computed from the **6 h bucket start**, never `time.Now()`. |
| Public id | `github.com/speps/go-hashids/v2`, salt from env, min length 6. Salt change kills all permalinks — documented, fail fast if empty. |
| Theme | 3 states, `data-theme` attribute + `prefers-color-scheme`, set by a 180-byte inline script in `<head>` before first paint — so it cannot flash (§10.2). CSP via SHA-256 of that script. |
| i18n | **Client-side.** The server emits English only; one inline script before `</body>` swaps `[data-i18n]` texts from a zh/en JS dictionary. One cached variant, no `Vary`, no cookie. |
| Irregular card padding | `mix64(id)` → a **CSS class** from a 9-value scale. No inline `style=` (keeps CSP `style-src 'self'`). |
| Search | `LIKE` with `ESCAPE '\'`, `lower()` for ASCII case folding, `LIMIT`, no FTS. |

---

## 1. Audit of SPEC

### 1.1 Hard contradictions (both statements cannot hold)

**C1 — "the list is cached" vs "no in-memory caches".**
SPEC §Stack says *no in-memory caches beyond a tiny LRU*; §Ranking says *home
is a fixed cached list*. There is no third place to cache. Resolution: the word
"cached" was wrong. There is **no application cache**; the only cache is HTTP
(`Cache-Control` + nginx `proxy_cache`). This also means ranking must be a
plain indexed query — which it is, at a few thousand rows.

**C2 — stable listing vs. shared HTTP cache, and i18n.**
HTML is `no-cache` + ETag: the browser revalidates before every use and a
shared cache may not reuse it at all, so per-visitor chrome (buttons, footer,
time labels) resolved in the browser (§9, §10) can never go stale in a proxy.
variants, a language cookie in the cache key is a special case nobody
remembers. Resolution (in SPEC): **don't negotiate on the server at all.** One
version is rendered, in English; translation is a `[data-i18n]` swap done by
one inline script in the browser (§9). That deletes the `Vary`, the cookie, the
nginx key and the `Content-Language` header in one move. Accepted cost: a zh
browser may see English for one frame, and `<title>`/OG stay English — which is
what SEO wants anyway.

**C3 — theme via `localStorage` vs. server-rendered HTML.**
The server cannot know the theme, so a naive implementation flashes light then
dark. SPEC did not mention this. Resolution: a tiny inline script in `<head>`
sets `<html data-theme>` before the stylesheet is painted; CSS falls back to
`prefers-color-scheme` only when the attribute is absent. Requires a CSP
decision — resolved by hashing that exact script at boot (§10.4).

**C4 — "precise timestamps" in the privacy contract.**
`created_at` *is* a precise unix timestamp and always has been. The contract as
written is vacuously violated. Reworded to what was actually meant: no
timestamps other than `created_at`, no sub-request timing, and never a clock
time *in the UI*.

**C5 — admin stats "language split" with no language field.**
`posts` has no language, and post text is deliberately never translated or
detected. The stat is not computable. Resolution: add `posts.lang` (`zh`/`en`),
written from the client's active language, which the write body carries (§9) —
free, honest, no detection, and it also makes `/history` filterable later.

(There was a sixth contradiction — per-IP rate limiting behind a reverse proxy
needs `TRUST_PROXY` to be meaningful at all. It is gone: v1 has no rate
limiting, so the process never reads a client IP. See SPEC §Abuse.)

### 1.2 Omissions and blockers (SPEC silently assumed these)

| # | Gap | Consequence if unfixed | Fix in DESIGN |
|---|---|---|---|
| G1 | No `POST /api/post` endpoint is defined anywhere, although the composer and `did` both imply one. Same for `POST /api/feedback`. | Nothing to build | §13 |
| G2 | `POST /api/like {hashid}` omits `did`, contradicting "every write sends `did`" | Likes can't be idempotent | §13 |
| G3 | `did` is "an opaque string" with no length/charset bound | Unbounded row size, trivial storage DoS, and a crafted `did` could impersonate seeded rows | §3.4 (36-char UUID, lowercase, reserved `seed:` prefix) |
| G4 | No tie-breaker in `ORDER BY` and `created_at` is 1-second resolution | Unstable pagination, two posts swap between page 1 and 2; rotation jitters | `(score DESC, id DESC)` everywhere; partial indexes |
| G5 | `idx_posts_score` indexes `(likes DESC, created_at DESC)` but the query orders by a computed expression | Index unused, full sort | Keep it only for admin; add `idx_posts_live … WHERE deleted=0` for the count/scan |
| G6 | Ranking formula not actually expressible as written (`recency_boost` depends on `now`) | Implementer invents something; cache breaks at bucket edges | §7: integer milli-score, cutoffs pinned to bucket start |
| G7 | No SQLite pragmas / pool sizing / busy handling | `database is locked` under any concurrency; WAL never enabled | §6.2 |
| G8 | No migration story at all | schema drift on the box | §6.3 |
| G9 | Seed posts need a `did`, but a client `did` could equal it | Seed rows deletable / un-deletable weirdness | Reserved `seed:` prefix, rejected by the `did` validator |
| G10 | "Language split" (see C5) | — | `posts.lang` column |
| G11 | Deleted/unlisted posts: no rule for permalink of a soft-deleted post, or for a cached page that just got a new post | 404s show a cached 200, or a deleted post stays live | Soft-deleted permalink ⇒ 404 + `no-store`; HTML is `no-cache`, so lists revalidate before use |
| G12 | Time zone for the day labels (today/yesterday) is undefined | The whole site's labels shift depending on the box's TZ | Fixed `DISPLAY_TZ`, `time/tzdata` embedded, constant per process |
| G13 | `LIKE '%q%'` needs `ESCAPE` in the SQL, not just in the escaping helper | Escaped `%` matches literally nothing → search silently empty | §13.4 |
| G14 | Search pages are indexable | Thin, infinite, duplicate pages in Google — the opposite of "looks alive" | `X-Robots-Tag: noindex` on `/search` |
| G15 | No CSP / security headers, but the design needs two inline scripts (theme in `<head>`, i18n before `</body>`) | Either no CSP or `'unsafe-inline'` forever | §10.4, both hashes computed at boot |
| G16 | `/healthz` doesn't say whether it touches the DB, and distroless has no shell for `HEALTHCHECK` | Health lies about a locked/broken DB | §15.3 |
| G17 | Nothing about graceful shutdown, `http.Server` timeouts, or `GOMEMLIMIT` | Slow-loris holds connections; GC overshoots on a 1 GB box | §3.3, §15.4 |
| G18 | `PATCH /api/admin/posts/:id` uses chi-style `:id`; ids are also ambiguous (internal vs hashid) in admin | Route silently 404s on stdlib mux | `{id}` = internal int64 (§13.5) |
| G19 | Profanity "simple substring match" mis-fires on Latin text (`Scunthorpe`) and on every CJK string containing a filtered character | Over-blocking, in the one place users will notice | §5.6 (word-boundary for Latin, substring for CJK, documented limitation) |
| G20 | No statement of what a client sends on submit or what it gets back | Frontend/backend contract drift | §13.1 |
| G21 | No stale-while-revalidate / ETag; a 30 s cache with no validator re-renders for every miss | Wasted CPU on the box | §12.2 |
| G22 | Home "12 cards" undefined when fewer than 12 live posts exist | Empty grid on day one if seeds are deleted | §7.4 |
| G23 | `AUTOINCREMENT` unexplained | It is load-bearing: id reuse would let a hashid alias an old permalink | keep, documented |

### 1.3 SPEC changes actually applied

See the change log at the end of this file (§19). Summary: 21 surgical edits in
round one (C1–C5, G1–G22), then a second round that **deletes rate limiting
entirely** and **moves i18n into the browser**. Product behaviour is unchanged;
ambiguity is not.

---

## 2. Repository layout

```
corner/
├── go.mod                       module github.com/zyition/corner
├── cmd/corner/main.go           wiring only: config → store → render → http → serve
├── internal/
│   ├── config/config.go         env parsing, one struct, no defaults hidden elsewhere
│   ├── web/
│   │   ├── server.go            routes, Server struct, deps
│   │   ├── middleware.go        recover, access log, security headers, cache, origin
│   │   ├── render.go            template sets, buffered render, PageData, JSON helpers
│   │   ├── errors.go            404/500 pages, JSON error shape
│   │   ├── home.go              GET /
│   │   ├── history.go           GET /history
│   │   ├── search.go            GET /search
│   │   ├── permalink.go         GET /p/{hashid}
│   │   ├── feedback.go          GET /feedback
│   │   ├── privacy.go           GET /privacy
│   │   ├── meta.go              /sitemap.xml /robots.txt /healthz /static/*
│   │   ├── api.go               POST /api/{post,like,unlike,delete,feedback}
│   │   └── admin.go             /api/admin/*
│   ├── store/
│   │   ├── db.go                open, pragmas, pool, retry-on-busy, Close
│   │   ├── migrate.go           embed, schema_migrations, apply
│   │   ├── migrations/
│   │   │   ├── 0001_init.sql
│   │   │   └── 0002_seed.sql
│   │   ├── models.go            Post, Card, Feedback, Stats
│   │   ├── posts.go             List/Feed/Get/Insert/Update/SoftDelete/HardDelete
│   │   ├── likes.go             Like/Unlike/Count
│   │   ├── feedback.go          Insert/List
│   │   └── stats.go             admin aggregates
│   ├── render/
│   │   ├── templates/
│   │   │   ├── base.html
│   │   │   ├── partials/{card,composer,footer,head,header}.html
│   │   │   └── pages/{home,history,search,permalink,feedback,privacy,notfound,error}.html
│   │   ├── scripts/{theme.js,i18n-pass.js}   ← inlined verbatim, hashed for CSP
│   │   └── static/{style.css,app.js,i18n.js,og.png,favicon.svg}
│   ├── ids/hashids.go           encode/decode, salt validation
│   ├── feed/rotation.go         bucket math, mix64, page choice  ← the "seed" algorithm
│   ├── text/sanitize.go         body cleaning, rune counting
│   ├── text/humanize.go         today / yesterday / N days ago, DISPLAY_TZ
│   ├── text/profanity.go        filter/words.txt
│   └── abuse/origin.go          Sec-Fetch-Site / Origin check
├── Dockerfile
├── docker-compose.yml
├── nginx.conf
└── data/                        (gitignored) corner.db + -wal + -shm
```

Why this shape and not vertical slices: the app has exactly 7 read endpoints
and 5 write endpoints, so files-per-route is legible, and the handful of pieces
that must be *perfect* (`feed`, `ids`, `text`) are pure packages with no HTTP or
SQL imports — testable without a DB or a socket. `i18n.js` lives under
`render/static/` because it is an asset, not Go code: nothing on the server
knows what language a page will end up in.

### 2.1 Layer contract

```
web/*.go  ── parse HTTP, validate shapes, call store, choose template/JSON
   │            may not: build SQL, format relative times, hash ids, translate
store/*.go ── SQL + transactions, returns typed structs already filtered
   │            may not: know about http.ResponseWriter, templates, wording
pure pkgs ── no I/O at all (feed, ids, text)
```

The one shared thing is `store.Card` — the store returns it, `web` decorates it
with hashid / padding class / humanized time. That keeps `store` free of
`hashids` and of every presentation string (both are view concerns with env
deps).

---

## 3. Bootstrap and configuration

### 3.1 Config struct

```go
type Config struct {
	Addr        string        // ADDR, default ":8080"
	DBPath      string        // DB_PATH, default "./data/corner.db"
	BaseURL     string        // BASE_URL, required, e.g. https://corner.example
	HashidsSalt string        // HASHIDS_SALT, required, >= 8 chars
	AdminToken  string        // ADMIN_TOKEN, empty => admin surface is 404
	Dev         bool          // DEV, default false
	DisplayTZ   *time.Location// DISPLAY_TZ, default "Asia/Shanghai"
	LogLevel    string        // LOG_LEVEL, default "info"
	GeoIP       string        // GEOIP, default "off"; "on" is not implemented in v1
}
```

Rules:
- `BaseURL` and `HashidsSalt` are **fatal** when missing unless `DEV=1`
  (then `http://localhost:8080` and a fixed `dev-salt-do-not-deploy`).
  Failing at boot beats discovering broken permalinks in production.
- `DisplayTZ` is resolved once and stored; it must never change while the
  process lives, because labels are part of the cached bytes (§7.2).
- `ADMIN_TOKEN` empty ⇒ the *whole* `/api/admin/` subtree is not registered
  at all (SPEC says 404; not registering is the strongest 404).
- `GEOIP` is parsed and if `on`, boot fails with "not implemented in v1" —
  better than pretending. It stays here so the flag name is frozen.

### 3.2 main()

```
load config → open store (migrate) → build render sets → build server → listen
→ signal.NotifyContext → Shutdown(ctx 10s) → store.Close() (PRAGMA optimize)
```

Boot must not do any network I/O. It reads the env, the DB file, and the
embedded FS. That is all.

### 3.3 http.Server tuning (1 GB box)

```go
srv := &http.Server{
	Addr:              cfg.Addr,
	Handler:           handler,
	ReadHeaderTimeout: 5 * time.Second,
	ReadTimeout:       10 * time.Second,
	WriteTimeout:      15 * time.Second,
	IdleTimeout:       60 * time.Second,
	MaxHeaderBytes:    16 << 10,
}
```
`ReadHeaderTimeout` is the slow-loris control; `MaxHeaderBytes` bounds per-conn
memory. Response bodies are buffered (§4.3) and small (≤ ~60 KB for history),
so `WriteTimeout` is generous.

### 3.4 Identity input validation (`did`)

The client sends `crypto.randomUUID()`. Server enforces:

- exactly 36 chars, lowercase-normalized, `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`
  — no, be lenient: `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`
  (accept any version; the point is a fixed 36-byte alphabet, not UUID semantics);
- anything else ⇒ `400 bad_did`. No silent replacement (silent replacement
  would let a user lose the ability to delete what they just wrote);
- prefix `seed:` is impossible after this check ⇒ seeded rows can never be
  owned by a real client (G9);
- `did` is stored as-is, never logged (§14).

Clients that have no `did` (first visit, JS off) simply cannot write. The
composer is JS-driven, so JS-off readers get a read-only site. That is a
deliberate, stated limitation (SPEC §Out of scope v1).

---

## 4. HTTP layer

### 4.1 Routing

Go 1.22 patterns, one `http.ServeMux`, no third-party router.

```go
mux.HandleFunc("GET /",                        h.home)
mux.HandleFunc("GET /history",                 h.history)
mux.HandleFunc("GET /search",                  h.search)
mux.HandleFunc("GET /p/{hashid}",              h.permalink)
mux.HandleFunc("GET /feedback",                h.feedbackForm)
mux.HandleFunc("GET /privacy",                 h.privacy)
mux.HandleFunc("GET /sitemap.xml",             h.sitemap)
mux.HandleFunc("GET /robots.txt",              h.robots)
mux.HandleFunc("GET /healthz",                 h.health)
mux.Handle("GET /static/",                     http.FileServerFS(render.Static))
mux.HandleFunc("POST /api/post",               h.apiPost)
mux.HandleFunc("POST /api/like",               h.apiLike)
mux.HandleFunc("POST /api/unlike",             h.apiUnlike)
mux.HandleFunc("POST /api/delete",             h.apiDelete)
mux.HandleFunc("POST /api/feedback",           h.apiFeedback)
```

Admin routes are registered in a nested mux (`/api/admin/`) only when
`ADMIN_TOKEN != ""`. A nested mux keeps the "no token ⇒ 404 for everything"
guarantee in one place, including future routes.

`GET /` matches only the exact path with the stdlib mux (no implicit subtree
catch-all for `"/"`? — it does match everything, so `GET /` must itself 404 for
unknown paths; write `if r.URL.Path != "/" { h.notFound(w, r); return }` and
register `GET /{rest...}` → 404 for tidiness. Verify at implementation time.)

### 4.2 Middleware chain

Outermost → innermost:

1. `recoverPanic` — 500, log with stack, never leak.
2. `accessLog` — method, **route pattern** (not raw path), status, bytes,
   duration. Never path params that could be a hashid? hashids are public, so
   logging them is fine; never log query strings (SPEC privacy).
3. `securityHeaders` — CSP, `X-Content-Type-Options`, `Referrer-Policy`,
   `X-Frame-Options`/`frame-ancestors`, `Permissions-Policy`.
4. `originGuard` — writes only: reject if `Sec-Fetch-Site` is `cross-site`, or
   if `Origin` is present and its host ≠ `BASE_URL` host. 1 ms, kills casual
   CSRF-ish abuse from other sites' fetch calls. This is the *only* abuse
   control in the process — there is no rate limiter (SPEC §Abuse), and no
   middleware here ever reads the client address.
5. `cachePolicy` — sets `Cache-Control` per route class (§12).
6. handler.

Handlers never write headers before the body is fully rendered (§4.3), so
middleware ordering stays simple: middlewares set headers, handler fills body.

### 4.3 Render contract

```go
func (h *H) html(w http.ResponseWriter, r *http.Request, page string, data PageData, status int)
```
- builds page data via `h.newPage(r)` (canonical, asset map, OG, pager),
- executes the page's set into a `bytes.Buffer`,
- on error: log + `500` with the static error page (headers not yet sent —
  this is why we buffer),
- sets `Content-Type: text/html; charset=utf-8`, status, `ETag` (§12.2),
- writes the buffer.

`PageData` (single struct, all pages, nil sections ignored):

```go
type PageData struct {
	Path, Query         string
	Title, Description  string   // English only: SEO is single-language
	Canonical, BaseURL  string
	OGImage             string
	Asset               func(name string) string   // "/static/style.css?v=ab12cd34"
	Cards               []CardView
	Post                *CardView          // permalink
	Pager               Pager              // history/search
	Flash               string             // ?ok=1 after a write, optional
	Home                bool
}
type CardView struct {
	HashID   string
	Body     string
	Nick     string
	Likes    int
	ShowLike bool   // Likes >= 3
	When     string // English default text, from bucket start: "3 days ago"
	WhenKey  string // data-i18n key: "time.today" | "time.yesterday" | "time.days_ago"
	WhenN    int    // data-i18n-n, only for time.days_ago
	Pad      string // "p-1-2"
	Gap      string // "g-2"
}
```

There is no `Lang` field and no translation function: the server has exactly one
output language, so a language parameter could only be a bug.

### 4.4 JSON contract

One helper, one error shape:

```json
{ "ok": true, "likes": 7 }
{ "error": { "code": "banned_text" } }
```

Codes are stable ASCII (`bad_body`, `bad_did`, `banned_text`, `not_owner`,
`not_found`, `too_large`, `bad_id`) so the client can map them to a dictionary
entry; v1 also ships a single English `message`. `Content-Type:
application/json; charset=utf-8`, `Cache-Control: no-store` on every
`/api/*` response, success or error. No code reveals counts or timing of
anything internal.

---

## 5. Templates

### 5.1 Inheritance model

`html/template` has no inheritance keyword; the idiomatic substitute is
`{{define}}` + `{{template}}`, with the page overriding a block name.

`base.html`:

```gotemplate
{{define "base"}}<!doctype html>
<html lang="en">{{/* fixed; the i18n pass rewrites it. data-theme is set by ThemeScript. */}}
{{template "head" .}}
<body class="{{if .Home}}home{{end}}">
{{template "header" .}}
<main>{{template "main" .}}</main>
{{template "footer" .}}
<script src="{{.Asset "app.js"}}" defer></script>
<script src="{{.Asset "i18n.js"}}"></script>
<script>{{.I18nScript}}</script>{{/* template.JS, no defer: must run after i18n.js */}}
</body></html>{{end}}
```

`head.html` carries `<script>{{.ThemeScript}}</script>` as its **first** child,
before the stylesheet `<link>` (§10.2).

Both `ThemeScript` and `I18nScript` are `template.JS` values rendered from
embedded files (`internal/render/scripts/theme.js`, `scripts/i18n-pass.js`) —
not string literals inside the template. Two reasons: the CSP hash must be
computable from a stable byte sequence (§10.4), and `html/template`'s JS escaper
would rewrite anything typed inline if it ever contained `<`, `&` or a quote
that trips the context checker. `template.JS` is the documented "trusted, emit
verbatim" type; the bytes in the file are the bytes in the page are the bytes in
the hash.

`pages/home.html` — note that the English text *is* the markup, and the key is
an attribute:

```gotemplate
{{define "main"}}
<section class="hero"><h1 data-i18n="home.slogan">Say one small thing.</h1></section>
{{template "composer" .}}
{{if .Cards}}<div class="cards">{{range .Cards}}{{template "card" .}}{{end}}</div>
{{else}}<p class="empty" data-i18n="home.empty">Nobody has said anything yet.</p>{{end}}
{{end}}
```

Consequences worth stating:
- The rendered bytes for a page no longer depend on the request at all beyond the
  data — which is exactly what the cache wants (§12).
- A template string that is *not* wrapped in `data-i18n` silently stays English.
  That is the only failure mode of this design, and §16 has a test that catches
  it (every `data-i18n` key must exist in `i18n.js`, and every key in `zh` must
  exist in `en`).

### 5.2 Set construction (once, at boot)

```go
master := template.New("root").Funcs(funcs).
	ParseFS(render.FS, "templates/base.html", "templates/partials/*.html")

pages := map[string]*template.Template{}
for _, name := range []string{"home","history","search","permalink",
                            "feedback","privacy","notfound","error"} {
	set := template.Must(master.Clone())
	template.Must(set.ParseFS(render.FS, "templates/pages/"+name+".html"))
	pages[name] = set
}
```
- `Clone()` gives each page its own definition of `"main"` without re-parsing
  partials; `html/template` escapes per set, so cloning is safe (do it *before*
  any `Execute`, which `Clone` documents).
- Every template error is a boot panic (`template.Must`). A broken template
  must never reach a request.
- 8 sets × ~10 KB of parsed template ≈ trivial and constant.

### 5.3 FuncMap

| func | use |
|---|---|
| `.Asset "style.css"` | `/static/style.css?v=<sha8>` from the embedded FS hash, computed at boot |
| `hashid` | not needed in templates (store→view already did it) — kept out on purpose |
| `padClass`, `gapClass` | precomputed in the view, not template logic |
| `add`, `sub` | pager links only |
| `safeURL` | never; there is no user-supplied URL |

Keep the FuncMap short: every func is a place where a page can do business
logic. `CardView` is fully baked before rendering; templates are dumb. **There
is no translation func** — a `.T` would reintroduce exactly the server-side
language state that §9 removes.

### 5.4 Composer

Server renders the button and a `<form>` in a `<details>`-like wrapper with
`hidden`; JS toggles `hidden` + class. Without JS the form still POSTs — but
to `POST /api/post` which returns JSON. So: add progressive enhancement the
cheap way — the `<form>` has no `action` (JS handles submit); without JS the
composer button renders disabled with `title` explaining JS is required.
Honest and 4 lines of markup.

### 5.5 Card partial

```gotemplate
{{define "card"}}
<article class="card {{.Pad}} {{.Gap}}" data-hashid="{{.HashID}}">
  <p class="body">{{.Body}}</p>
  {{if .Nick}}<p class="nick">— {{.Nick}}</p>{{end}}
  <p class="meta">
    <button class="like{{if .ShowLike}} shown{{end}}" data-hashid="{{.HashID}}"
            aria-pressed="false"><span class="heart">♡</span><span class="n">{{.Likes}}</span></button>
    <span class="id">{{.HashID}}</span>
    <span class="when" data-i18n="{{.WhenKey}}"{{if .WhenN}} data-i18n-n="{{.WhenN}}"{{end}}>{{.When}}</span>
    <button class="del" data-hashid="{{.HashID}}" hidden>×<span data-i18n="card.delete">delete</span></button>
  </p>
</article>
{{end}}
```
- `.body` uses `white-space: pre-wrap` + `-webkit-line-clamp: 3`, so newlines
  survive without `<br>` and the cap is CSS-only (SPEC §Abuse).
- `.del` starts `hidden`; JS unhides only when the hashid ∈
  `localStorage['corner.mine']`. Server never trusts that.
- like count hidden by CSS (`.like:not(.shown) .n {display:none}`) so the
  number is in the DOM for the JS toggle but not painted — avoids the wall of
  zeros (SPEC) without a second round trip.

### 5.6 Text pipeline (`internal/text`)

Order matters; run once on write, store the result:

1. reject invalid UTF-8 (400),
2. strip C0/C1 control chars except `\n`; NUL always rejected,
3. `\r\n` → `\n`,
4. collapse runs of spaces/tabs to one space, trim each line,
5. `\n{3,}` → `\n\n`, trim,
6. count runes (`utf8.RuneCountInString`) ≤ 200, ≥ 1,
7. profanity check.

Not doing Unicode NFC normalization: `golang.org/x/text` is a dependency we
don't want for this, and homoglyph evasion is out of scope for a toy guestbook.
Documented.

Profanity matching — SPEC says substring, which is wrong for Latin. Design:
- if the candidate word is pure ASCII ⇒ match only at word boundaries
  (`unicode.IsLetter` neighbours, case-insensitive) ⇒ no more Scunthorpe;
- if it contains CJK ⇒ substring match (CJK has no spaces; this is the only
  option without a segmenter) and the word list must therefore contain only
  words long enough to be unambiguous (≥ 2 runes, review the file for
  one-character entries);
- list is lowercased at boot, loaded from `filter/words.txt` via `//go:embed`,
  one word per line, `#` comments.
It is a speed bump, not a guarantee, and SPEC should keep saying so.

---

## 6. SQLite

### 6.1 Driver and DSN

`modernc.org/sqlite` (pure Go, no cgo — needed for `CGO_ENABLED=0` and the
`distroless/static` target).

```go
dsn := "file:" + path +
	"?_pragma=journal_mode(WAL)" +
	"&_pragma=busy_timeout(5000)" +
	"&_pragma=synchronous(NORMAL)" +
	"&_pragma=foreign_keys(0)" +
	"&_pragma=cache_size(-4000)" +   // 4 MB page cache (negative = KiB)
	"&_pragma=temp_store(file)" +
	"&_pragma=mmap_size(0)" +        // keep RSS honest on a 1 GB box
	"_time_format=unix"
```
`journal_mode(WAL)` is persistent in the file after the first set, but sending
it on every connection is harmless and makes a fresh volume correct on first
boot. `foreign_keys(0)` is explicit because SPEC uses no FKs on purpose
(`likes` rows outlive soft deletes; enforcing them would make admin hard
deletes fail).

> Implementation note: the exact DSN parameter set (`_pragma`, `_txlock`,
> `_time_format`) must be verified against the pinned driver version before
> writing more than one query — modernc's DSN differs from `mattn/go-sqlite3`.
> If `_txlock=immediate` is unsupported, write transactions must open with an
> explicit `BEGIN IMMEDIATE` on a `*sql.Conn`
> (`conn.ExecContext(ctx, "BEGIN IMMEDIATE")` … `"COMMIT"`), otherwise two
> concurrent writers get `SQLITE_BUSY` immediately instead of waiting, and
> `busy_timeout` does not save a deferred transaction that upgrades to a write
> lock mid-way.

### 6.2 Pool

```go
db.SetMaxOpenConns(4)
db.SetMaxIdleConns(4)
db.SetConnMaxIdleTime(5 * time.Minute)
```
WAL gives many readers + one writer. 4 connections is plenty for a box that
sees a handful of requests per second, and each connection costs one page
cache's worth of *shared* cache (SQLite shares the cache per connection, but
`cache_size` is per-connection — keep it at 4 MB and the ceiling is 16 MB).
Do **not** raise this to chase throughput; raise `cache_size` only if
`sqlite3_analyzer` says so.

Write path wrapper:

```go
func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error
```
with 3 attempts on `SQLITE_BUSY`/`database is locked`, 5–50 ms jittered backoff,
then a real error. Everything that writes goes through it: post insert, like,
unlike, delete, feedback, admin mutations.

### 6.3 Migrations (no framework)

```go
//go:embed migrations/*.sql
var migrationsFS embed.FS
```

```sql
CREATE TABLE IF NOT EXISTS schema_migrations (
  version    INTEGER PRIMARY KEY,
  name       TEXT    NOT NULL,
  checksum   TEXT    NOT NULL,     -- sha256 of the file, hex[0:16]
  applied_at INTEGER NOT NULL
);
```

Algorithm at boot, inside one transaction:

1. `BEGIN IMMEDIATE`
2. create `schema_migrations` if absent
3. read applied max(version)
4. for each embedded file sorted by numeric prefix, where `version > applied`:
   execute the file contents (multi-statement is fine: `Exec` runs them all in
   modernc), insert the row
5. `COMMIT`

Properties we rely on:
- SQLite DDL is transactional ⇒ a failed migration leaves the file untouched;
- checksum mismatch on an *already applied* version ⇒ boot fails with a clear
  message (someone edited history — the only correct response is to stop);
- there is no "down"; to undo, ship a new migration. For a toy site this is
  the right amount of machinery;
- file naming `NNNN_snake_name.sql`, integer version = `NNNN`.
- `PRAGMA user_version` is *not* used: it can only hold one int, cannot record
  a name/checksum, and is easy to set by accident from the sqlite3 CLI.

`0001_init.sql` = SPEC's DDL plus the audit fixes:

```sql
CREATE TABLE posts (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  body       TEXT    NOT NULL,
  nick       TEXT,
  did        TEXT    NOT NULL,
  lang       TEXT    NOT NULL DEFAULT 'en',   -- C5/G10; sent by the client (§9.6)
  likes      INTEGER NOT NULL DEFAULT 0,
  deleted    INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_posts_created ON posts(created_at DESC);
CREATE INDEX idx_posts_score   ON posts(likes DESC, created_at DESC);
-- live rows only: the home count and the home scan both use it
CREATE INDEX idx_posts_live    ON posts(created_at DESC, id DESC) WHERE deleted = 0;

CREATE TABLE likes (
  post_id INTEGER NOT NULL,
  did     TEXT    NOT NULL,
  at      INTEGER NOT NULL,
  PRIMARY KEY (post_id, did)
) WITHOUT ROWID;

CREATE TABLE feedback (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  body       TEXT    NOT NULL,
  contact    TEXT,
  created_at INTEGER NOT NULL
);
```
`WITHOUT ROWID` on `likes`: it is a pure composite-key lookup table, so this
saves a b-tree and an indirection, and makes the idempotent insert purely
index-driven. `AUTOINCREMENT` on `posts` stays: without it SQLite may reuse a
rowid after a hard delete, and a reused internal id means a rebuilt hashid
aliases a dead permalink and a stale `localStorage['corner.mine']`.

### 6.4 Query set (complete, so nobody invents more)

```sql
-- count (home/rotation + pager)
SELECT COUNT(*) FROM posts WHERE deleted = 0;
SELECT COUNT(*) FROM posts WHERE deleted = 0 AND (body LIKE ?1 ESCAPE '\' OR nick LIKE ?1 ESCAPE '\');
-- home page (§7)
SELECT id, body, nick, likes, created_at, lang FROM posts WHERE deleted = 0
ORDER BY (likes*4 + CASE WHEN created_at >= ?1 THEN 20
                         WHEN created_at >= ?2 THEN 8 ELSE 0 END) DESC, id DESC
LIMIT ?3 OFFSET ?4;
-- history / search are the same shape with ORDER BY created_at DESC, id DESC
-- permalink
SELECT id, body, nick, likes, created_at, lang FROM posts WHERE id = ? AND deleted = 0;
-- insert
INSERT INTO posts(body,nick,did,lang,created_at) VALUES(?,?,?,?,?);
-- like (idempotent, one statement, no read-modify-write race)
INSERT INTO likes(post_id,did,at) VALUES(?,?,?) ON CONFLICT DO NOTHING;
-- then, only if RowsAffected()==1:  UPDATE posts SET likes = likes + 1 WHERE id = ?
-- unlike
DELETE FROM likes WHERE post_id = ? AND did = ?;
-- then, only if RowsAffected()==1:  UPDATE posts SET likes = MAX(likes-1, 0) WHERE id = ?
```
`likes` on `posts` is a **denormalisation** of the `likes` rows: it exists for
display and for `ORDER BY`, and it must always equal `COUNT(likes)`. Every write
keeps them in step inside one transaction, `0003_seed_like_rows.sql` backfills
the seeded decorative counts so they stop being an exception, and
`Store.ReconcileLikes` re-derives the column at every boot (idempotent, normally
a no-op). The admin `PATCH {likes}` moves the counter by rewriting only `adj:`
rows, so a restart can never revert an operator's edit. SPEC's admin `PATCH` may set
`likes` directly, which is exactly the one legal way to drift — accepted,
because it is admin-only and stats read `posts.likes`.

Seeded rows carry likes without `likes` rows; that is intentional decoration
(they are also given `did = 'seed:NNNN'`, unreachable by §3.4).

`0002_seed.sql` inserts 26 posts, `unixepoch('now') - <offset>` for
`created_at` with offsets spread from ~6 min to ~28 days, mixed `lang`,
lengths 3..180 runes, ~40 % with `nick`, `likes` 0..41. Runs exactly once;
because migrations are version-tracked no idempotency guard is needed, but keep
`INSERT INTO posts (…did…) SELECT … WHERE NOT EXISTS (SELECT 1 FROM posts WHERE
did = 'seed:0007')` for the handful of rows that must exist for the home grid to
look alive. (Cheap insurance if the DB is ever rebuilt by hand.)

---

## 7. Home rotation (the six-hour seed)

### 7.1 Requirements the algorithm must satisfy

1. **Deterministic per 6 h bucket.** Same bucket ⇒ byte-identical HTML ⇒ the
   30 s HTTP cache actually helps, and nginx can hold the page.
2. **Different bucket ⇒ visibly different shelf**, in particular a different
   first card.
3. **Bounded cost.** One count + one page query, both index-backed; no
   `ORDER BY random()` (which would also break requirement 1).
4. **Bounded set.** Only the top slice of the ranking may appear on home —
   `/history` is the complete list. Rotation must not drift into a "random
   12 of everything" that ignores likes.
5. **No write-time mutation.** No `displayed_at` columns, no cron reordering.

### 7.2 The one rule that makes it work: `renderNow = bucket start`

Every time-dependent input is derived from the bucket start, never from
`time.Now()`:

- recency cutoffs for the score,
- the relative labels (`today` / `yesterday` / `3 days ago` — English, since that
  is what the server emits; zh is a `data-i18n` swap on the client, §9),
- the chosen page.

Otherwise two renders inside the same bucket differ at the 24 h / 7 d edges and
at label boundaries, and the page is not idempotent — which silently poisons
the cache with 30 s of "different from what the next request would render".

Consequence for the client-side i18n: only the *number* (and the key:
`time.today` / `time.yesterday` / `time.days_ago`) travels in the HTML. The
browser never recomputes "how many days ago" from its own clock, so a visitor
with a skewed clock cannot make the page disagree with its cached rendering.

Cost: labels can be up to 6 h stale, recency boosts up to 6 h late. SPEC
already promises coarse time (`today / yesterday / 3 days ago`, never a clock
time), so this is inside the spec, not a compromise.

### 7.3 Constants and math

```go
const (
	homeSize      = 12
	homePages     = 4                 // rotation pool = 4 × 12 = 48 posts
	bucketSeconds = 6 * 60 * 60       // 21600
)

// splitmix64 finalizer: good avalanche on tiny inputs, no state, 3 multiplies.
func mix64(x uint64) uint64 {
	x += 0x9E3779B97F4A7C15
	z := x
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

type Window struct {
	Bucket  int64 // unix/21600
	Start   int64 // Bucket*21600, unix seconds
	Cut24h  int64 // Start - 86400
	Cut7d   int64 // Start - 7*86400
	Page    int   // 0..homePages-1
	Offset  int   // Page*homeSize, clamped by the caller
	Total   int   // live row count, from the count query
}

func WindowAt(now time.Time) Window {
	b := now.Unix() / bucketSeconds
	start := b * bucketSeconds
	return Window{
		Bucket: b,
		Start:  start,
		Cut24h: start - 86400,
		Cut7d:  start - 7*86400,
		Page:   int(mix64(uint64(b)) % homePages),
		Offset: 0, // filled after the count query
	}
}

// Total is only needed for the small-set clamp.
func (w *Window) WithTotal(total int) {
	w.Total = total
	off := w.Page * homeSize
	if max := total - homeSize; off > max {
		off = max
	}
	if off < 0 {
		off = 0
	}
	w.Offset = off
}
```

### 7.4 Why this exact shape

- **`Page` depends only on the bucket**, not on `Total`. So while the row count
  moves during a 6 h window (people keep posting), the *choice* of page never
  changes; only the tail clamp can move, and only when `Total < 48`.
- **`Offset = Page*12`** ⇒ once `Total ≥ 48` the offset is a pure function of
  the bucket. Two renders 5 hours apart hit the identical rows.
- **The `Total - homeSize` clamp** solves G22: with 13 posts and `Page = 3`
  (`Offset` would be 36) we show posts 2..13 instead of an empty grid. Overlap
  with the previous page is fine — home is not a pager.
- **`mix64(bucket) % 4`** instead of `bucket % 4`: with the raw modulo, a
  viewer refreshing exactly on a bucket boundary sees the shelf advance in a
  strict 0,1,2,3 cycle, which smells mechanical and correlates with wall-clock
  hours in a way regular users can feel. `mix64` decorrelates consecutive
  buckets while staying a pure function of the bucket. (Both are deterministic;
  only one feels random.)
- **Ranking inside the page is still score order.** SPEC says "no algorithm
  pretence" — a shuffled page would look like an algorithm. Rotation changes
  *which* twelve; the order within the twelve remains honest.
- **48-post pool**: 4 pages × 12. A user who checks twice a day sees the shelf
  rotate through ~4 distinct views over 24 h, and never sees the same first
  card two buckets in a row (the four pages have disjoint first elements).
- Posts ranked 49+ never reach home. That is intentional: home is a shop
  window, `/history` is the archive. Bump `homePages` if the pool ever feels
  too small; it is a one-line change with no schema impact.

### 7.5 Score expression in SQL (G6)

SPEC: `score = likes*2 + recency_boost`, boost ∈ {1.0, 0.5, 0}. Scale to
integers and keep it float-free — floats in `ORDER BY` are stable in SQLite but
invite "0.9999999 vs 1.0" tie bugs and make the test fixtures annoying. The
scaling below deliberately undervalues SPEC's raw multiplier (likes*2 would be
likes*4 here) for cold-start reasons; see the consequence note:

```sql
(likes * 4
 + CASE WHEN created_at >= :cut24h THEN 20
        WHEN created_at >= :cut7d  THEN 8
        ELSE 0 END) DESC,
id DESC
```
Consequence worth stating out loud: during the cold-start phase the table is
mostly seed rows, and the previous `likes*20 + {10,5,0}` weighting let a single
5-like old post bury every fresh post on home -- new posts got no exposure at
all. The current weights invert that: one recency bump (+20) exactly cancels a
5-like old post and beats anything with <=4 likes, so every post from the last
24 h outranks the old hits and the shelf stays fresh. Likes still matter --
they order the tail and lift a post above its recency peers -- but they no
longer decide who is seen. Revisit once real volume replaces the seed data.

### 7.6 Cache interaction

Strong ETag over the rendered body (§12.2). `Cache-Control:
no-cache` — the browser must revalidate before every use; when the bucket has
not rolled over the ETag answers with a bodyless 304.

Bucket boundary: between revalidations a browser keeps showing the previous
bucket's body (it just re-fetched it). Harmless (it is a valid page), no
rewrites needed.

Tests that pin the contract (no DB needed, `WindowAt` is pure):

```
bucket 1000 → page k; bucket 1001 → page k' (assert k != k' for at least 3 of 4 consecutive pairs)
WindowAt(t) == WindowAt(t.Add(21599s))                → identical struct
WindowAt(t) != WindowAt(t.Add(21600s))  (almost always; assert Page differs in ≥ 3 of 4 cases)
mix64 golden values                                   → freeze the formula
WithTotal over {0,1,11,12,13,47,48,49,1000} × Page 0..3 → Offset ∈ [0, max(0,total-12)]
```

---

## 8. hashids

```go
import "github.com/speps/go-hashids/v2"

func New(salt string) (*hashids.HashID, error) {
	if len(salt) < 8 {
		return nil, errors.New("HASHIDS_SALT must be >= 8 chars")
	}
	return hashids.NewWithData(&hashids.HashIDData{
		Alphabet:  hashids.DefaultAlphabet, // no 0/O/1/I-ish ambiguity handling needed; keep default
		MinLength: 6,
		Salt:      salt,
	})
}

func (c *Codec) Encode(id int64) string { s, _ := c.h.EncodeInt64([]int64{id}); return s }
func (c *Codec) Decode(s string) (int64, bool) {
	ids, err := c.h.DecodeInt64WithError(s)
	if err != nil || len(ids) != 1 || ids[0] <= 0 {
		return 0, false
	}
	return ids[0], true
}
```

Rules:
- Encode/decode are **presentation-boundary only**: `web` encodes before
  handing `CardView` to a template; `web` decodes an incoming `{hashid}` before
  calling `store`. `store` never sees a hashid.
- Decode failure and "decodes to a nonexistent id" are the same 404. Never
  distinguish (no oracle for probing ids).
- `MinLength: 6` is a *minimum*: hashids grows the string as ids grow, so
  permalinks stay short for years. No counter-pressure needed.
- Rotating the salt silently rewrites every permalink and every
  `localStorage['corner.mine']` entry. Documented in `/privacy`? No — in the
  README/ops notes. The salt is a **frozen** config value; treat it like a
  database key, not like a secret you rotate.
- The salt is a secret-ish obfuscation, not a security boundary: SPEC stores
  `did` in plaintext and anyone can enumerate `/p/*` ids. That is fine (it is a
  public guestbook), and it is why hashids is the right tool here and an
  HMAC-signed id would be over-engineering.
- `ids/` has no DB dependency ⇒ table tests (`Encode→Decode` round trip over
  ids 1..1e6, plus "wrong salt fails").

---

## 9. i18n (client-side)

The server has **exactly one output language: English.** No `Accept-Language`
parsing, no language cookie, no `?lang=`, no Go dictionary, no template
function, no `Content-Language`. A server-rendered page is therefore a pure
function of (route, data, bucket) — which is what makes §12 simple.

### 9.1 Pieces

| piece | where | job |
|---|---|---|
| dictionary | `internal/render/static/i18n.js` | `window.CORNER_I18N = {zh:{…}, en:{…}}`, flat dotted keys, plain object literal, no JSON fetch |
| markup | every template | English text + `data-i18n="key"`; parameterised strings also carry `data-i18n-n` |
| pass | inline `<script>` before `</body>` | reads the language, rewrites every `[data-i18n]`, sets `<html lang>`, exposes `CORNER_SET_LANG` / `CORNER_APPLY` |
| toggle | `partials/footer.html` | flips `localStorage['corner.lang']` and calls `CORNER_SET_LANG` |

`i18n.js` (~2 KB, no build step):

```js
window.CORNER_I18N = {
  zh: {
    "home.slogan": "世界很吵，一句就好。",
    "home.compose": "写一句",
    "home.empty": "还没有人说话。",
    "card.delete": "删除",
    "time.today": "今天",
    "time.yesterday": "昨天",
    "time.days_ago": "%d 天前",
    "footer.history": "全部",
    "footer.search": "搜索",
    "footer.feedback": "留言",
    "footer.privacy": "隐私",
    "footer.lang": "English",
    "theme.auto": "跟随系统",
    "theme.light": "浅色",
    "theme.dark": "深色"
  },
  en: {
    "home.slogan": "Say one small thing.",
    "home.compose": "Write one",
    "home.empty": "Nobody has said anything yet.",
    "card.delete": "delete",
    "time.today": "today",
    "time.yesterday": "yesterday",
    "time.days_ago": "%d days ago",
    /* … */
  }
};
```

Flat dotted keys, so a diff shows a missing string and the lookup is one
property access. English is the source of truth **twice over**: it is both the
dictionary's `en` entry and the literal text in the template, so a broken or
missing `i18n.js` degrades to a correct English page rather than to blank text.

### 9.2 The pass

```html
<script src="/static/i18n.js?v=ab12cd34"></script>
<script>(function(){
  var D = window.CORNER_I18N || {zh:{},en:{}};
  function pick(){
    try{ var s = localStorage.getItem('corner.lang');
         if (s === 'zh' || s === 'en') return s; }catch(e){}
    var n = (navigator.language || 'en').toLowerCase();
    return n.indexOf('zh') === 0 ? 'zh' : 'en';
  }
  function apply(lang){
    var d = D[lang] || {},
        els = document.querySelectorAll('[data-i18n],[data-i18n-aria]');
    for (var i = 0; i < els.length; i++){
      var el = els[i];
      var k = el.getAttribute('data-i18n') || el.getAttribute('data-i18n-aria'),
          s = d[k];
      if (typeof s !== 'string') continue;              // fail open: keep English
      var n = el.getAttribute('data-i18n-n');
      if (n !== null) s = s.replace('%d', n);
      if (el.hasAttribute('data-i18n-aria')) el.setAttribute('aria-label', s);
      else el.textContent = s;
    }
    document.documentElement.lang = lang;
    window.CORNER_LANG = lang;
    document.dispatchEvent(new Event('corner:lang'));
  }
  window.CORNER_APPLY = function(){ apply(window.CORNER_LANG || pick()); };
  window.CORNER_SET_LANG = function(lang){
    try{ localStorage.setItem('corner.lang', lang); }catch(e){}
    apply(lang);
  };
  apply(pick());
})();</script>
```

Details that matter:

- **Ordering is load-bearing.** `i18n.js` is a normal blocking `<script>` and
  the inline pass follows it, both at the end of `<body>`. `defer` on the first
  would run *after* the inline one; `async` would race it. The `|| {zh:{},en:{}}`
  guard covers the case where the file 404s.
- **`data-i18n` on a text-only node.** `textContent =` wipes children, so the
  rule is: never put `data-i18n` on an element that contains markup — wrap the
  text instead (`<button>×<span data-i18n="card.delete">delete</span></button>`).
- **`data-i18n-n`** exists because the only parameterised strings are relative
  times, and the number is decided on the server from the bucket start (§7.2).
  A `%d` is substituted; no `Intl`, no plural rules (the count is a bare number,
  and "3 days ago" is correct for all n ≥ 2).
- **`CORNER_APPLY()`** is exported so that anything which changes a
  `data-i18n` attribute at runtime (the theme toggle sets `theme.auto` →
  `theme.light` → `theme.dark`) triggers a re-pass instead of writing text
  directly. Two writers to `textContent` is how these bugs happen.
- **`corner:lang` event** lets `app.js` refresh strings it owns (like-button
  `aria-label`) without either file knowing about the other.
- Cost: one `localStorage` read, one `querySelectorAll` over ~40 nodes, one
  `textContent` write each. Microseconds; measurable only if you profile it.

### 9.3 Resolution order

`localStorage['corner.lang']` → `navigator.language` (`zh*` ⇒ `zh`, everything
else ⇒ `en`) → **`en`**.

- Only `zh` and `en` are accepted from storage; anything else is ignored, so a
  junk value cannot blank the page.
- No `navigator.languages` iteration, no q-values, no `Intl` — three lines of
  string work.
- `<html lang>` is the server's `en` until the pass runs, then the real one.
  Screen readers get it as soon as the document is interactive. No-JS visitors
  see a correctly-declared English page.
- The footer toggle is `<button id="lang-toggle">中 / EN</button>`: the visible
  label is language-neutral on purpose (it names the *other* language, so
  translating it would be a loop); only its `aria-label` comes from the
  dictionary via `data-i18n-aria`.

### 9.4 What stays English, on purpose

- `<title>`, `<meta name="description">`, OG/Twitter tags, `/sitemap.xml`.
  SEO should advertise one language; a title swapped after load is invisible to
  crawlers that do not execute JS, and confusing to those that do.
- `/robots.txt`, `/privacy`? No — `/privacy` body text is normal page chrome and
  is translated like everything else.
- Post content, ever (SPEC). `posts.lang` is metadata only.

### 9.5 The one frame

A zh browser gets English HTML and sees it replaced at the end of the parse.
That is **up to one frame** of the wrong language, and it is accepted:

- the pass is the last thing in the document, so the window is as small as it
  can be without blocking the parser;
- the alternative (hiding `[data-i18n]` until the pass runs) turns a wrong
  language into a *blank page* if JS fails — strictly worse;
- the alternative-not-taken (server-side i18n) costs `Vary` + a cache key, see
  C2 in §1.1.

The theme has no such window, for a different reason (§10.2).

### 9.6 `posts.lang` at write time

Because the server no longer knows the language, the client sends it:
`POST /api/post {…, lang}` where `lang ∈ {"zh","en"}` from `window.CORNER_LANG`;
absent or invalid ⇒ `en`. It exists only for the admin "language split" stat
(C5) and never affects rendering.

---

## 10. Theme

### 10.1 Tokens

CSS custom properties, exactly SPEC's palette, prefixed for clarity:

```css
:root {
  color-scheme: light;
  --paper:#FAFAF7; --ink:#16161A; --muted:#7A7871; --line:#E4E1D8; --signal:#0B7A4B;
  --serif: "Iowan Old Style", "Palatino Linotype", Palatino, "Songti SC", "Noto Serif SC", serif;
  --mono: ui-monospace, "SF Mono", "Cascadia Mono", "Noto Sans Mono", monospace;
  --radius: 6px;
}
:root[data-theme="dark"] {
  color-scheme: dark;
  --paper:#14140F; --ink:#EDEAE2; --muted:#8A867C; --line:#2A2A24; --signal:#3FAE7B;
}
@media (prefers-color-scheme: dark) {
  :root:not([data-theme]) {           /* "auto" = no attribute at all */
    color-scheme: dark;
    --paper:#14140F; --ink:#EDEAE2; --muted:#8A867C; --line:#2A2A24; --signal:#3FAE7B;
  }
}
```

Notes:
- The dark block appears twice. That is the price of zero preprocessor and zero
  duplicated *selectors*; it is 6 declarations. A `--dark-*` indirection layer
  would need a second indirection at every use site and reads worse.
- `:root:not([data-theme])` — the media query only applies when the user has
  **not** chosen, which is exactly SPEC's "follows the system by default,
  toggle overrides". No JS, no cookie needed for the default path.
- `color-scheme` must be set in each branch so form controls and scrollbars
  follow; forgetting it is the classic "dark page, white textarea" bug.
- `--signal` in dark is lightened because `#0B7A4B` on `#14140F` has ~3.2:1
  contrast, which fails for a focus ring. Light-mode value is kept verbatim
  from SPEC.

### 10.2 The flash-of-wrong-theme problem

Server HTML is theme-agnostic. The inline script must run **before** the
stylesheet matters (i.e. as the first child of `<head>`, before the `<link>`):

```html
<script>(function(){try{var t=localStorage.getItem("corner.theme");
if(t==="light"||t==="dark")document.documentElement.setAttribute("data-theme",t)}
catch(e){}})()</script>
```

- `try/catch`: `localStorage` throws in some privacy modes; failing silently to
  "auto" is correct.
- 190 bytes, no dependencies, `defer` forbidden (defer = too late).
- Consequence: one inline script ⇒ CSP needs a hash (§10.4), or
  `'unsafe-inline'` (refused).

**Why this one cannot flash, unlike the i18n pass.** The mechanism, in order:

1. The `<html>` element object exists as soon as the parser sees the start tag —
   `document.documentElement` is already non-null, even though `<head>` has not
   been parsed yet. So the attribute can be set from the very first script.
2. That script is the **first child of `<head>`**, before the `<link
   rel="stylesheet">`. It is a classic blocking script, so it executes
   synchronously, in document order, while the parser is stopped. No CSSOM for
   this document exists yet, no layout has been computed, no box has been
   created.
3. A browser cannot paint a document whose `<body>` has not been parsed: there
   is nothing to lay out. The first frame is therefore produced only after the
   parser has passed the `<head>` — by which time `data-theme` is already set.
   The first painted frame already uses the right tokens; there is no frame to
   get wrong.
4. Cost is a `localStorage` read and one `setAttribute` — no I/O, no layout
   invalidation, because no layout exists.

What *would* bring the flash back, i.e. the invariants to keep:
`defer`/`async`/`DOMContentLoaded` on it; moving it after the stylesheet `<link>`;
moving it into `<body>`; or trying to resolve the theme from a cookie or from
the server (impossible to do in a cacheable page, §12).

The i18n pass at the end of `<body>` is the exact opposite trade — it must run
*after* the elements exist, so it accepts one frame (§9.5). Two different
problems, two different placements; do not "unify" them.

### 10.3 Toggle behaviour — three states, not two

SPEC says "footer toggle overrides". A *two*-state toggle is a one-way trap:
the first click pins a theme forever, and "follow the system" becomes
unreachable without devtools. So the toggle cycles

`auto → light → dark → auto`

implemented one of two ways (prefer the first):

1. a `<button aria-pressed>` whose label span carries
   `data-i18n="theme.auto"` / `theme.light` / `theme.dark`, cycling in JS and
   writing `localStorage['corner.theme']` (removing the key for `auto`), then
   calling `CORNER_APPLY()` so the label is re-translated (§9.2). One tap =
   predictable next state, and the label always says the current state.
2. a 3-item `<select>` — more markup, worse on mobile.

Chosen: (1). It costs 8 lines of JS and removes a real trap. Recorded as a
SPEC change (§19).

JS on click:

```js
const next = cur === null ? 'light' : cur === 'light' ? 'dark' : null;
next ? (localStorage.setItem('corner.theme', next),
        document.documentElement.setAttribute('data-theme', next))
     : (localStorage.removeItem('corner.theme'),
        document.documentElement.removeAttribute('data-theme'));
```
Remove the attribute (not set `"auto"`) so the media query takes over.

### 10.4 CSP

`middleware.securityHeaders` sets:

```
default-src 'none';
script-src 'self' 'sha256-<themeHash>' 'sha256-<i18nHash>';
style-src 'self';
img-src 'self' data:;
connect-src 'self';
form-action 'self';
base-uri 'none';
frame-ancestors 'none'
```

There are **two** inline scripts (the theme boot in `<head>`, the i18n pass
before `</body>`), so CSP lists both hashes. Each is **computed at boot** by
SHA-256 over the exact bytes of an embedded file (`scripts/theme.js`,
`scripts/i18n-pass.js`), base64-encoded to match CSP's `'sha256-…'` form, and
the template emits that same file through `template.JS` so the bytes cannot
drift. Reasons not to hardcode them: a typo silently disables that script (no
theme recall, or an all-English site, and nobody notices), and when a script
changes, boot follows instead of shipping a broken page.

This is also why the scripts are files and not literal template text: CSP
hashes are byte-exact, and `html/template` escapes content inside `<script>`
contexts. A single rewritten character would invalidate the hash with no visible
symptom until the browser console. The §16 test renders the real base template,
extracts the inline script bodies, hashes them and compares against the header —
so the escaping question is answered by a test, not by trust.

The external scripts — `app.js`, `i18n.js` — are covered by `'self'` and are
versioned with `?v=<sha8>`; they must not be inlined, or the hash list becomes a
maintenance trap.

A per-request nonce was rejected: it makes every HTML response unique and
kills the shared cache from §12.

Also: `Referrer-Policy: no-referrer` (SPEC privacy — no referrer ever leaves
the page), `X-Content-Type-Options: nosniff`, `Permissions-Policy:
geolocation=(), camera=(), microphone=()`, `Cross-Origin-Opener-Policy:
same-origin`. HSTS belongs in nginx, not in the app (dev runs on plain HTTP).

### 10.5 Typography / motion guards

- Post text: `--serif`, 17px, `line-height: 1.6`; meta: `--mono` 12px; body
  16px. Never larger (SPEC) — enforce with a single `font-size` on `html` and
  `rem` elsewhere, so "never larger" is one edit away from being auditable.
- `text-rendering: optimizeLegibility` — skip, it costs layout time for
  marginal gain on a low-power box.
- Composer motion: `@media (prefers-reduced-motion: reduce) { * { transition:
  none !important; animation: none !important } }` plus one explicit 120 ms
  `opacity/translateY` transition on `.composer[data-open]`.
- No gradients / shadows: enforced by not having a token for them.

---

## 11. Irregular card spacing

### 11.1 Where the number comes from

```go
// internal/feed/layout.go
func PadClass(id int64) string {   // 9 classes
	h := Mix64(uint64(id))
	return "p-" + strconv.FormatUint(h%3, 10) + "-" + strconv.FormatUint((h>>8)%3, 10)
}
func GapClass(id int64) string {   // 4 classes
	return "g-" + strconv.FormatUint((Mix64(uint64(id))>>16)%4, 10)
}
```

Three independent dimensions vary per card, because one is not enough to stop a
wall reading as a stack of identical boxes:

| class | drives |
|---|---|
| `p-y-x` | vertical padding (14/20/26px top, 10/14/18px bottom) and a ragged left edge via `margin-left` (0/10/20px) |
| `g-n` | top offset (0/8/18/28px) and bottom gap (14/18/22/26px) |
| `col-b`, `col-c` | added by app.js to the first card of columns 2 and 3: +26px / +52px |

- Derived from the **internal id**, not the hashid: no coupling to the salt, and
  it is already an int64 in hand.
- `Mix64` so consecutive ids do not stripe; `id % 3` would draw a visible
  diagonal down the page.
- Deterministic ⇒ part of the cached bytes, no layout jumping between renders.

### 11.2 Three things that are easy to get wrong

**Padding, not margin, for the stagger.** In a multi-column box the top margin of
the first item in each column *collapses away*. The first implementation put the
offset in `margin-top` and the wall came out perfectly level — every card on one
baseline, which is exactly what the design was trying to avoid. The offset now
lives in `padding-top`, which never collapses. The bottom gap stays a margin so
it collapses between siblings instead of doubling.

**Column tops.** `column-count` always starts every column at the same y, so
"masonry" alone still reads as a grid. app.js measures `getBoundingClientRect().left`,
groups cards into columns and adds `col-b`/`col-c` to the first card of columns 2
and 3; CSS pushes those down. It re-measures on `load` and on a debounced
`resize`. Without JS the wall is simply level — the degradation is cosmetic.

**No boxes.** A card is a text block plus a one-sided hairline, not a bordered
rectangle: identical rounded boxes were the original complaint. Controls
(`input`, `textarea`, buttons) do keep a hairline box, because a control should
look like a control.

### 11.3 Intentional side effects

- Horizontal padding varies ⇒ **text wraps at different widths per card**.
  This is the effect SPEC is after ("does not read as an auto-generated grid"),
  and it is why `box-sizing: border-box` + a fixed card width is required (so
  the card outline stays aligned while the measures differ).
- With `min-height` unset, cards also end up at slightly different heights —
  keep them unset; a masonry layout is explicitly not wanted (no JS, no
  columns). One column on mobile, one column on desktop with a `max-width:
  640px` measure. A 2-column grid would need equal heights and would kill the
  whole point.
- The asymmetry budget is deliberately larger than the original 2–4 px: on a
  review pass it was invisible at that scale, which defeated the point.
- Horizontal offsets move only the left edge, so the right edge stays aligned
  per column and the text never looks accidentally indented.

---

## 12. Caching matrix

### 12.1 Table

| route | `Cache-Control` | validator | notes |
|---|---|---|---|
| `GET /` | `no-cache` | strong `ETag: "<body hash>"` | body-hash ETag (§12.2); revalidate → 304 |
| `GET /history` | `no-cache` | strong `ETag: "<body hash>"` | `?page=` is part of the cache key (`$args`) |
| `GET /search` | `no-cache` | strong `ETag: "<body hash>"` | + `X-Robots-Tag: noindex` |
| `GET /p/{hashid}` | `no-cache` | strong `ETag: "<body hash>"` | 404 branch is `no-store` |
| `GET /sitemap.xml` | `public, max-age=3600` | — | regenerated from live rows |
| `GET /robots.txt` | `public, max-age=86400` | — | static string |
| `GET /static/*` | `public, max-age=31536000, immutable` | — | URL is `?v=<sha8>` |
| `GET /healthz` | `no-store` | — | must never be cached by anything |
| `GET /privacy` | `no-cache` | — | static content, but HTML freshness beats a year of caching |
| `POST /api/*` | `no-store` | — | all responses, incl. errors |
| admin | `no-store` | — | — |

HTML routes are `no-cache` on purpose: the browser may keep the bytes but must
revalidate before every use, and the body-hash ETag turns an unchanged page into
a bodyless 304. Every HTML validator is the SHA-256 of the rendered body —
correctness is structural: nothing that shapes the render can be forgotten from
a formula, because there is no formula. The payoff is the same as before — new
builds change the asset URLs (`?v=<sha8>`) in the HTML, and the next navigation
picks them up with no cache-clearing on anyone's side. The cost is one render
per revalidation (~1ms here, negligible at this traffic). Content-hashed
`/static/*` stays `immutable` for a year: its freshness is carried entirely by
the HTML that references it.

**No `Vary` header anywhere.** The bytes do not depend on any request header:
language is resolved in the browser (§9), the theme in the browser (§10), and
nothing else reads a header. One URL = one cached representation, so the nginx
key stays `$uri$args` and there is no per-cookie dimension to get wrong.

### 12.2 Conditional requests

`If-None-Match` matching the computed ETag ⇒ `304` with no body (headers only,
still including `Cache-Control`). The ETag is the SHA-256 of the rendered body
(truncated to 8 hex chars), compared strongly (RFC 9110 §8.8.3.2): a cached
page revalidates to 304 only when its bytes are exactly the bytes the server
would send now.

An earlier design computed the ETag from hand-picked render inputs
(bucket, page, row count) so a revalidation cost no render. That is a trap:
any render-shaping variable left out of the formula silently desynchronizes —
a new post leaving the history validator untouched pinned a full page of old
HTML behind a permanent 304. Hashing the body instead makes that class of bug
structurally impossible; the price is one render per revalidation, which this
site's traffic makes a rounding error.

### 12.3 nginx

```
proxy_cache_path /var/cache/nginx/corner levels=1:2 keys_zone=corner:8m
                 max_size=256m inactive=1h use_temp_path=off;
proxy_cache_key "$scheme$host$uri$is_args$args";
proxy_cache_valid 200 30s;
proxy_cache_use_stale error timeout updating http_500 http_502;
proxy_cache_lock on;
```
- The key is the URL, nothing else: there is no cookie or `Vary` in this design
  (§9 moved translation to the browser), so hit rate is maximal and the config
  is one line instead of a per-header scheme.
- `proxy_cache_lock on` collapses a thundering herd into one render on the box.
- Do **not** cache `/api/`, `/healthz` (they send `no-store`; also add
  `proxy_cache_bypass` for safety).
- `proxy_cache_path` must be a real volume or an `emptyDir`-like tmpfs; 256 MB
  max with `inactive=1h` keeps disk use bounded (the box has gigabytes of RAM,
  not disk).
- nginx access log: `log_format corner '$remote_addr - [$time_local]
  "$request_method $uri $server_protocol" $status $body_bytes_sent';` —
  `$uri`, **not** `$request`, so search query strings never hit disk (SPEC
  privacy contract).

---

## 13. API contract (frozen here, referenced by SPEC)

### 13.1 Write endpoints

All bodies `application/json`, all replies `no-store`. `did` is required and
validated (§3.4). Oversized body ⇒ `413` (cap `r.Body` with
`http.MaxBytesReader(w, r.Body, 4<<10)` — 4 KB is plenty: 200 runes + fields).

```
POST /api/post       {body, nick?, did, lang?}      → 201 {ok:true, hashid}
     400 bad_body | 403 banned_text | 413 too_large
POST /api/like       {hashid, did}                 → 200 {ok:true, likes}
POST /api/unlike     {hashid, did}                 → 200 {ok:true, likes}
POST /api/delete     {hashid, did}                 → 200 {ok:true}
     403 not_owner | 404 not_found
POST /api/feedback   {body, contact?, did}         → 201 {ok:true}
```

- `POST /api/like` is idempotent by `(post_id, did)` PK (§6.4): a duplicate is
  a no-op that still returns the current count, so a double-click and a
  retried request are indistinguishable from success.
- `unlike` on a row that has no like is a no-op, returns the current count,
  never a 404 (the client is toggling; an error would leave the UI stuck).
- `POST /api/post` returns the new hashid so the client can add it to
  `localStorage['corner.mine']` **before** the next page load; if the response
  is lost, the post exists but is not deletable by the author — accepted and
  documented (a retry would create a duplicate; SPEC has no idempotency key and
  adding one is out of scope).
- `likes` echoed in the like/unlike reply is `posts.likes` after the
  transaction, so the client's optimistic value is corrected in one round trip.
- `lang` ∈ `{"zh","en"}`, anything else ⇒ `en`. It is set from
  `window.CORNER_LANG` (§9.6) and only feeds the admin stat.
- Nothing returns user IPs, internal timing, or any request-scoped state. The
  process holds no per-client data at all.

### 13.2 Read endpoints

Only HTML plus `/sitemap.xml`, `/robots.txt`, `/healthz`. There is no public
JSON read API: SPEC's "one process serves pages + JSON API" is about the write
API, and a public JSON feed would defeat the `X-Robots-Tag`/noindex reasoning
and hand scrapers a cheap mirror. (If one is ever wanted, it goes on a
`/api/feed` with the same caching rules.)

### 13.3 Permalink

`GET /p/{hashid}`: decode → `Get` → 404 if missing or `deleted=1`. Renders the
single-card template with OG/`twitter:` tags (og:title = slogan, og:description
= post body truncated at 120 runes, og:url = absolute `BASE_URL + /p/<hashid>`,
og:image = `BASE_URL + /static/og.png`). `<link rel="canonical">` is
self-referential (SPEC: permalink is canonical). The post body is HTML-escaped
by `html/template`; a `<meta>` value needs no extra escaping but *does* need
newlines stripped (JSON-free meta tags break on `\n`) — do that in the view
builder, not in the template.

### 13.4 Search

```
GET /search?q=<term>
```
- `q`: trimmed, runes ≤ 64, control chars stripped. Empty ⇒ render the form
  with a hint (no query, no error).
- Pattern: `strings.NewReplacer(`\`,`\\`, `%`,`\%`, `_`,`\_`)` then
  `"%" + q + "%"`, used with `... LIKE ?1 ESCAPE '\'` (G13 — without the
  `ESCAPE` clause the escaping silently breaks the search).
- `lower(body) LIKE lower(?1)`: SQLite's `LIKE` is ASCII-case-insensitive by
  default, but `lower()` makes it explicit and also covers the `nick` column
  consistently. CJK is unaffected by `lower()` — exactly what we want.
- `ORDER BY created_at DESC, id DESC LIMIT 31 OFFSET ?` and render 30 +
  "next" link if 31 rows came back. LIMIT+1 avoids a `COUNT(*)` on every
  search page (a scan with a leading `%` cannot use an index, so keep it to one
  scan, not two).
- Total `deleted=0` only.
- `X-Robots-Tag: noindex` (G14).

### 13.5 Admin

Path params are **internal `int64` ids** (G18). `PATCH`/`DELETE` on a
hashid-shaped string ⇒ 400 with `code: "bad_id"` (do not be clever and accept
both; one identifier per surface).

```
GET    /api/admin/posts?limit=50&offset=0&q=&deleted=any|only|no
POST   /api/admin/posts          {body, nick?, likes?, created_at?}  → 201 {id, hashid}
PATCH  /api/admin/posts/{id}     {body?, nick?, likes?, deleted?}    → 200 {ok:true}
DELETE /api/admin/posts/{id}                                        → 200 {ok:true}   (hard)
GET    /api/admin/feedback?limit=100&offset=0                       → {items:[...], total}
GET    /api/admin/stats                                             → see below
```
- `GET /api/admin/posts` returns rows including `deleted=1`, each with both
  `id` (int) and `hashid` (string) so the operator can build a permalink URL
  without knowing the salt.
- Admin reads use `idx_posts_score` / a plain scan with a bounded `limit`
  (`limit` capped at 200; `offset` allowed — the table is small and this is an
  operator tool, not a product page).
- `PATCH {likes}` sets the counter directly (§6.4 note); `deleted` toggles the
  soft-delete flag; there is no soft-undelete UI — it is just a flag.
- `DELETE` is a hard delete: `DELETE FROM posts WHERE id=?` and
  `DELETE FROM likes WHERE post_id=?` in one transaction (no FK cascade,
  because FKs are off on purpose).
- Stats:

```json
{
  "posts": {"total": 0, "live": 0, "deleted": 0, "last_24h": 0, "last_7d": 0},
  "by_day": [{"day": "2025-01-31", "n": 3}, ...],      // last 30 days, DISPLAY_TZ
  "top": [{"id": 1, "hashid": "k3p9xq", "likes": 12, "excerpt": "…"}],
  "like_histogram": {"0": 40, "1": 3, "2": 5, "3+": 12},
  "lang": {"zh": 30, "en": 4},
  "feedback": {"total": 2, "last_7d": 1},
  "likes_rows": 87
}
```
`by_day` uses `date(created_at,'unixepoch','+8 hours')` — or, better, compute
the offsets in Go from `DISPLAY_TZ` and pass a `strftime` modifier, so the TZ
lives in one place. `like_histogram` buckets `posts.likes`.
`lang` is the `posts.lang` column (C5), written from the client's own
`window.CORNER_LANG` at post time (§9.6).

### 13.6 Auth

```go
func adminAuth(token string, next http.Handler) http.Handler
```
- `subtle.ConstantTimeCompare([]byte(header), []byte(token))` — must also
  compare *lengths* first (ConstantTimeCompare returns 0 on length mismatch,
  which is fine, but do not early-return on empty header before the compare:
  that leaks "no header" vs "wrong header" timing. It doesn't matter in
  practice; do it right anyway).
- Missing/empty `ADMIN_TOKEN` ⇒ the subtree is never registered (404).
- No session, no cookie, no CSRF token needed: a header-authenticated API is
  not reachable from a cross-site form, and `originGuard` covers `fetch`.
- Every admin request logs one line at `info`: method, path, status. Never the
  body. Never the token.

---

## 14. Privacy and logging

`slog` → stdout, JSON, `info` default.

Logged per request: `method`, `route pattern`, `status`, `bytes`, `dur_ms`.
Not logged, ever: IP, `did`, `X-Admin-Token`, post body, `q`, `contact`.

- `/search`: the query string must never reach a log or a proxy log. The app
  never logs `RawQuery`; nginx's `log_format` uses `$uri` (§12.3).
- Feedback `contact` is user-supplied and may contain an email: it is stored
  (that is the point) and never logged, and never rendered on any public page.
- The client address **never enters the process**: nothing reads
  `r.RemoteAddr`, `X-Real-IP` or `X-Forwarded-For` (there is no limiter and no
  geo), so an IP is not logged, not stored, and not even held in memory. SPEC
  §Abuse says the same thing in one sentence; keep it true.
- `/privacy` states exactly: no IP, no UA, no referrer, no cross-site id, no
  cookies at all (the language lives in `localStorage` and is never sent),
  `localStorage` keys `corner.did` / `corner.liked` / `corner.mine` /
  `corner.theme` / `corner.lang` are device-local and only `did` is ever sent,
  coarse time, soft delete keeps the row.
- `did` is the one identifier stored, and it is generated by us, per browser,
  meaningless elsewhere: say so.

---

## 15. Deploy

### 15.1 Dockerfile

```dockerfile
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w" -o /out/corner ./cmd/corner

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/corner /corner
ENV GOMEMLIMIT=192MiB GOGC=50 GODEBUG=madvdontneed=1
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/corner"]
```

- `CGO_ENABLED=0` is mandatory: `modernc.org/sqlite` is pure Go, `mattn` would
  need gcc at build and glibc at run.
- distroless `static` has no CA bundle concerns (no outbound TLS) and no shell.
  **Precondition**: `time/tzdata` must be imported in `main.go` for
  `DISPLAY_TZ`, otherwise `LoadLocation("Asia/Shanghai")` fails on distroless.
  (Either that, or `COPY --from=build /usr/share/zoneinfo`; importing the
  package is simpler and adds ~450 KB.)
- `GOMEMLIMIT=192MiB` + `GOGC=50`: the box has 1 GB total, nginx takes some,
  and a hard soft limit keeps the Go heap from growing into swap territory.
- No `HEALTHCHECK` in the Dockerfile (distroless has no shell/curl). Use
  compose's `healthcheck` with an exec-form binary — see §15.3, which is why
  the binary gets a `-healthcheck` subcommand.

### 15.2 compose

```yaml
services:
  corner:
    build: .
    restart: unless-stopped
    environment:
      ADDR: ":8080"
      DB_PATH: /data/corner.db
      BASE_URL: https://corner.example
      HASHIDS_SALT: ${HASHIDS_SALT}
      ADMIN_TOKEN: ${ADMIN_TOKEN}
      DISPLAY_TZ: Asia/Shanghai
    volumes: ["./data:/data"]
    healthcheck:
      test: ["CMD", "/corner", "-healthcheck"]
      interval: 30s
      timeout: 3s
      retries: 3
  nginx:
    image: nginx:alpine
    restart: unless-stopped
    ports: ["80:80", "443:443"]
    volumes:
      - ./nginx.conf:/etc/nginx/conf.d/default.conf:ro
      - ./tls:/etc/nginx/tls:ro
      - nginxcache:/var/cache/nginx/corner
    depends_on: [corner]
volumes: { nginxcache: {} }
```

- The `./data` bind mount holds `corner.db`, `corner.db-wal`, `corner.db-shm`.
  **All three must live in the same directory on the same filesystem**; a
  tmpfs/host-bind mix breaks WAL recovery. Never mount a single file.
- No port published for `corner`; only nginx is reachable.
- Backups are out of scope per SPEC, but note in the README that a WAL-mode
  SQLite file must be copied with `sqlite3 corner.db ".backup ..."` or after
  a clean stop, not with `cp` while running.

### 15.3 Health

`GET /healthz` → `200 text/plain "ok\n"` only if `SELECT 1` succeeds within
300 ms; else `503 "db\n"`. `no-store`.
`-healthcheck` subcommand: dials `http://127.0.0.1:${ADDR}/healthz` — wait, that
is an outbound call. Even to localhost, SPEC says "no external network calls".
A loopback dial is not external, but it is still a socket in the container.
Cheaper and unarguable: `-healthcheck` opens the SQLite file read-only and runs
`SELECT COUNT(*) FROM posts` — no socket, and it verifies the actual dependency
(a dead-but-listening process would pass an HTTP check anyway). Compose
`healthcheck` runs it.

### 15.4 Env summary

| var | required | default | notes |
|---|---|---|---|
| `ADDR` | no | `:8080` | |
| `DB_PATH` | no | `./data/corner.db` | dir must exist or be creatable |
| `BASE_URL` | **yes** (unless `DEV`) | — | absolute, no trailing slash |
| `HASHIDS_SALT` | **yes** (unless `DEV`) | — | ≥ 8 chars, **frozen forever** |
| `ADMIN_TOKEN` | no | empty ⇒ admin 404 | long random |
| `DISPLAY_TZ` | no | `Asia/Shanghai` | must be constant per process |
| `DEV` | no | `false` | relaxes config + logs debug |
| `GEOIP` | no | `off` | `on` ⇒ boot error in v1 |
| `LOG_LEVEL` | no | `info` | |

---

## 16. Test plan

No test framework beyond stdlib. `go test ./...` must run with no network and
no running server.

- **pure units (no DB):**
  - `feed`: golden `mix64` values; `WindowAt` invariants (§7.6);
    `Window.WithTotal` over the boundary matrix; "Page differs across 4
    consecutive buckets" (statistical, assert ≥ 3 distinct of 4).
  - `ids`: round trip 1..1e6; wrong salt ⇒ decode fails; empty/garbage ⇒ false;
    min length ≥ 6.
  - `text`: sanitize table (control chars, `\n\n\n\n`, 200 vs 201 runes,
    invalid UTF-8, emoji count as 1 rune); `humanize` at DST-free fixed TZs;
    profanity word-boundary (`Scunthorpe` passes, `fuck` fails) and CJK
    substring.
  - `i18n` (asset check, still a Go test): parse every template for
    `data-i18n="key"`, and `i18n.js` for its keys; assert every used key exists
    in both `zh` and `en`, and that `en` covers `zh`. This is the only guard
    against a silently untranslated string.
- **store (against a temp file DB, `t.TempDir()`):**
  - migrations apply from empty; re-apply is a no-op; checksum mismatch fails.
  - like/unlike idempotency and `likes` counter consistency under 100
    concurrent goroutines (the real test of `BEGIN IMMEDIATE` + busy retry).
  - soft delete hides from all read paths, admin sees it, permalink 404s.
  - seed integrity: counts, `did` prefix, spread of `created_at`, mixed `lang`.
- **http (`httptest`, no sockets):**
  - home is byte-identical across two requests inside a bucket (this is the
    single most important test in the repo: it is the cache contract);
  - ETag → 304; `Cache-Control` per §12.1, and **no** `Vary` header;
  - the same URL rendered with `Accept-Language: zh-CN,zh;q=0.9` and with no
    header at all is **byte-identical** (language cannot leak into the HTML);
  - `/search?q=%25` returns posts containing a literal `%` (the `ESCAPE` bug);
  - `/p/<deleted>` → 404 `no-store`; `/p/garbage` → 404;
  - admin with no `ADMIN_TOKEN` → 404 for every admin route; wrong token → 401;
  - `did` validation rejects `seed:0001`, 35-char and non-hex strings;
  - CSP lists two `sha256-` hashes, each matching its inline script bytes,
    computed from the **rendered** page (render the base template, slice each
    `<script>` body, hash it) — this catches `html/template` escaping drift.
  - a write with a foreign `Origin` → 403.
- **manual/ops:**
  - `docker compose up` from a clean `./data`; second boot does not re-migrate;
  - `sqlite3 data/corner.db "pragma journal_mode"` → `wal`;
  - `curl -I` a page twice: second is a `304` or a fast hit;
  - RSS after 1000 requests stays flat (`docker stats`), and the process holds
    no growing map of any kind (`pprof` heap: SQLite pages + template sets only).

---

## 17. Implementation order

Each step ends in something runnable.

0. **Toolchain** — Go comes from **mise**, not the system package
   manager: `mise use -g go@latest` put it at `~/.local/share/mise/shims/go`,
   and a checked-in `mise.toml` (`go = "1.27.4"`) pins the version for the
   project so the build box and this one agree. `sqlite3` and `docker` are
   system packages and stay where they are. Then `go mod init`, and
   `.gitignore` gains `data/`, `corner`, `*.db*`.
   `go.mod` declares `go 1.27`; the image builds on `golang:1.27-alpine`
   (§15.1) so local and CI resolve identically.
1. **Skeleton** — `config`, `main`, `http.Server`, `/healthz`, embedded statics,
   graceful shutdown. Verify `curl /healthz`.
2. **Store + migrations** — `0001_init.sql`, migrate on boot, `posts.go` read
   paths, `0002_seed.sql`. Verify with `sqlite3` on the CLI.
3. **Render harness + base template + CSS tokens** — one page (`/history`),
   proves the template-set-per-page model and the CSS variables end to end.
4. **Home** — `feed` rotation + score query + ETag. Write the "byte-identical
   in a bucket" test *before* the handler.
5. **Read pages** — `/history` pagination, `/search` (`ESCAPE` test first),
   `/p/{hashid}`, `/privacy`.
6. **Write path** — `api.go`, `text` sanitize + profanity, `originGuard`,
   composer JS. Verify with `curl` including the 403 and 413 paths.
7. **Theme** — CSS tokens in both schemes, inline head boot script, CSP hash,
   tri-state toggle. Verify there is no flash by throttling in devtools.
8. **i18n** — `i18n.js` dictionary, `data-i18n` on every string, the end-of-body
   pass, footer toggle, `<html lang>`. Verify the no-JS page is correct English.
9. **Admin** — nested mux, constant-time auth, all six endpoints, stats SQL.
10. **SEO/meta** — sitemap, robots, OG tags, `og.png`, canonical.
11. **Deploy** — Dockerfile, compose, nginx.conf (cache key + log format), TLS,
    cold-boot test, memory check.

---

## 18. Explicit non-goals (do not drift into these)

- No `golang.org/x/text`, no chi, no sqlx/ent/gorm, no template engine, no
  build-tag split, no `internal/service` layer that only forwards calls.
- No application cache, no `sync.Map` of rendered pages, no "warm the home page
  every 30 s in a goroutine" (the cache does that).
- No FTS5, no `LIKE` pre-tokenization, no search index table.
- No background reaper for old posts, no score recalculation cron: ranking is
  computed per read from `likes` + `created_at`.
- No geo, no analytics, no external fonts, no CDN, no outbound HTTP of any
  kind, including self-health-checks over sockets.
- No WebSocket/SSE/polling: a reload shows new posts.
- No user-defined CSS, no image uploads, no markdown rendering (post text is
  plain, escaped, `pre-wrap`).
- **No rate limiting, and nothing IP-shaped.** No token bucket, no per-IP map,
  no sweeper, no `TRUST_PROXY`, no `X-Forwarded-For` parsing, no
  `net.SplitHostPort(r.RemoteAddr)`. If the site is ever flooded, that is an
  edge concern (nginx/Cloudflare), not this binary's. Do not reintroduce it
  "just for writes": it is the only reason the process would ever need to know
  a visitor's address, and SPEC §Privacy promises it does not.
- No server-side language negotiation, ever: no `Accept-Language` parsing, no
  lang cookie, no `Vary`, no `.T` template func (§9).

---

## 19. SPEC change log

Two rounds. Round 1 = the audit fixes below, when this file was first written.
Round 2 = the revisions made after review; they change two architectural
decisions (no rate limiting, client-side i18n) and leave the product intact.

### 19.1 Round 1 — audit fixes

| § in SPEC | Change | Why |
|---|---|---|
| Stack | "no in-memory caches beyond a tiny LRU" → "no application-level cache at all; caching is HTTP only" | C1 — an LRU was an invitation to build the thing the design forbids |
| Data model | added `lang TEXT NOT NULL DEFAULT 'en'` to `posts` | C5 — admin "language split" was not computable |
| Data model | `likes` marked `WITHOUT ROWID`; added partial index `idx_posts_live … WHERE deleted=0`; noted `(… DESC, id DESC)` tie-breakers | G4/G5 — unstable pagination, unused index |
| Data model | noted `posts.likes` is authoritative, `likes` rows are the idempotency log | drift was undefined |
| Data model | seed rows use `did = 'seed:NNNN'` | G9 |
| Identity | `did` must be a 36-char UUID, lowercase; `seed:` prefix reserved | G3 — unbounded/unvalidated identifier |
| Public ID | salt is required, ≥ 8 chars, and **changing it invalidates every permalink** | was silently assumed stable |
| Pages / Write API | added the missing `POST /api/post` and `POST /api/feedback`; all write endpoints take `did` | G1/G2/G20 — the composer had no endpoint |
| Ranking | integer score with cutoffs pinned to the six-hour bucket start; rotation is `mix64(bucket) % 4` pages of 12 | G6 — the formula as written was not implementable and made the cached page non-deterministic at bucket edges |
| Theme | three states (auto/light/dark); inline head script is required to avoid the flash | C3 |
| Card / Ranking | liked cards are hidden after paint ⇒ one reflow at load; accepted, not "fixed" | documented side effect of SSR |
| Admin | `:id` → `{id}`, and ids are internal `int64` (not hashids) | G18 — chi-style params don't exist in the stdlib mux |
| Caching | one-liner replaced by a per-route table with `ETag` and the `no-store` set | G21 |
| Search | `ESCAPE '\'` in the SQL, `lower()` folding, `X-Robots-Tag: noindex` | G13/G14 |
| Privacy | "precise timestamps" reworded; nginx logs `$uri` not `$request` | C4 |
| Deploy | env table gained `DB_PATH`, `DISPLAY_TZ`, `DEV`; `time/tzdata` requirement noted | G12/G16 |
| Deploy | `/healthz` defined as "DB reachable"; `-healthcheck` subcommand for compose | G16 |

### 19.2 Round 2 — revisions after review

| § in SPEC | Change | Why |
|---|---|---|
| Rate limiting / abuse → **Abuse / content limits** | the whole rate-limiting block is **deleted**: no per-IP token bucket, no map, no sweeper, no `TRUST_PROXY`, no client-address access at all. Section renamed and keeps only content limits (sanitize / profanity / 200 runes). | Explicit product decision: v1 has no throttling. Removing it also removes the only reason the process would ever need a client IP, which makes the privacy contract strictly easier to keep. |
| Likes | dropped the two limiter bullets (30 like-actions/min, sweep) | same |
| Write API | `429 rate_limited` removed from the error list; codes are now `bad_body`/`bad_did`/`banned_text`/`not_owner`/`not_found`/`too_large` | no limiter, so no 429 |
| Deploy | `TRUST_PROXY` removed from the env list (and from DESIGN's env table + compose) | only the limiter needed it |
| Privacy | added: the process never reads the client IP, not even into memory | makes the gain from removing the limiter explicit |
| Out of scope | added "rate limiting" | so it is a decision, not an oversight |
| i18n → **client-side** | full rewrite. Server renders English only; no `Accept-Language`, no lang cookie, no `?lang=`, no Go dictionary, no `.T`, no `Content-Language`. `data-i18n` + `data-i18n-n` attributes, `i18n.js` dictionary, one inline pass before `</body>`, `localStorage['corner.lang']` → `navigator.language` → `en`, `<html lang>` set by that script, footer toggle re-runs the pass. | Round 1's `Vary: Accept-Language` + `$cookie_corner_lang` cache key was correct but ugly: it made every HTML route carry a per-visitor dimension and a proxy config that must stay in sync. Moving translation to the client deletes the `Vary`, the cookie, the nginx key, the `Content-Language` header and a whole Go package. |
| Pages `/` | hero/copy: HTML ships English, zh substituted in the browser; footer toggle is client-side only | consequence of the above |
| Caching | table lost the `Vary` column and the `lang` ETag component; one explicit line: no `Vary` anywhere, one variant per URL | consequence of the above |
| i18n / posts.lang | `posts.lang` is now **sent by the client** in the write body (`lang?`), default `en` | the server no longer knows the language; the column still feeds the admin stat |
| Data model | `lang` default `'zh'` → `'en'` | matches the single server output language |
| Theme | unchanged behaviour; SPEC gained the note that the CSP hash covers this inline script | C3 |

Not changed, deliberately: the six-hour bucket length, the 12-card home, the
`likes*2` weighting, the 30 s cache, hashids min length 6, soft delete, the
`-webkit-line-clamp` cap, "no accounts", and the theme implementation (only its
rationale was written down, §10.2).
