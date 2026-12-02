<div align="center">

# corner

**世界很吵，一句就好。**
**Say one small thing.**

An anonymous wall where a sentence is all you leave behind.

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![SQLite](https://img.shields.io/badge/SQLite-WAL-044A64?logo=sqlite&logoColor=white)](https://sqlite.org)
[![SSR](https://img.shields.io/badge/rendering-server--side-orange)](https://pkg.go.dev/html/template)
[![client JS](https://img.shields.io/badge/client_JS-%3C10KB_gzip-blue)](internal/render/static)
[![no tracking](https://img.shields.io/badge/tracking-none-3FBF7F)](SPEC.md)

</div>

---

A tiny public site: anyone can post one sentence (≤ 200 characters), anyone can
read it and like it. No accounts, no names, no way to find out who wrote what.
The only person who can delete a note is the one whose browser wrote it.

## Highlights

- **Anonymous by construction** — no sign-up, no cookies, no IP stored, not even
  in memory. Deleting a note is authorised by a random id your browser generates
  locally and never sends anywhere except on a write.
- **One static Go binary + one SQLite file.** Pure Go (no cgo), single process,
  ~28 MB Docker image on distroless.
- **Server-rendered first paint.** `html/template`, no JS framework; the page
  reads fine with JavaScript off.
- **< 10 KB of client JS** (gzipped, across all scripts) — a dictionary, a
  compose form, a like button. Everything else is CSS.
- **A wall, not a table.** Notes are paper tints with a slight tilt, a strip of
  tape on every third one, and enough breathing room to read like something
  hand-placed. Light and dark are both warm; dark is not inverted white.

## Quick start

```bash
mise install                     # Go 1.27 (see mise.toml)
cp .env.example .env             # dev defaults work as-is
go run ./cmd/corner              # http://127.0.0.1:8080
```

The database is created and seeded on first boot. For tests, deployment behind
your own nginx, and the engineering constraints, see:

| Document | Contents |
|---|---|
| [AGENTS.md](AGENTS.md) | the repo tour for humans and coding agents |
| [SPEC.md](SPEC.md) | the product contract: data model, privacy, behaviour |
| [DEPLOY.md](DEPLOY.md) | deploy with docker compose behind an nginx gateway |
| [DESIGN.md](DESIGN.md) | engineering design: layering, caching, migrations |
| [DESIGN-UI-V2.md](DESIGN-UI-V2.md) | the sticky-note wall visual spec |

## Deployment

```bash
docker compose up -d --build     # binds 127.0.0.1:8080; put nginx in front
```

Details, backup and the nginx `location` block: [DEPLOY.md](DEPLOY.md).
