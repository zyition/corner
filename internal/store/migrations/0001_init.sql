-- 0001_init — the whole schema. See SPEC §Data model and DESIGN §6.3.

CREATE TABLE posts (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,  -- never reused: a reused id would rebuild a dead hashid
  body       TEXT    NOT NULL,
  nick       TEXT,
  did        TEXT    NOT NULL,                   -- 36-char lowercase UUID (or 'seed:NNNN')
  lang       TEXT    NOT NULL DEFAULT 'en',      -- client's active UI language at write time
  likes      INTEGER NOT NULL DEFAULT 0,         -- authoritative counter (display + ranking)
  deleted    INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL                    -- unix seconds
);

-- Every list query orders by (… DESC, id DESC): created_at has 1-second
-- resolution, so ties would otherwise swap between pages.
CREATE INDEX idx_posts_created ON posts(created_at DESC, id DESC);
CREATE INDEX idx_posts_score   ON posts(likes DESC, created_at DESC);   -- admin reads
-- Live rows only: the home count and the home scan both use it.
CREATE INDEX idx_posts_live    ON posts(created_at DESC, id DESC) WHERE deleted = 0;

-- Idempotency / ownership log, NOT the like counter.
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
