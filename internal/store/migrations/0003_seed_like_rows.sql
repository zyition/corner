-- 0003_seed_like_rows — make posts.likes provable.
--
-- Seeded rows shipped with decorative like counts and no `likes` rows behind
-- them (DESIGN §6.4). That made `posts.likes = count(likes)` false for 26 of the
-- 26 seed rows, which is exactly the drift the operator noticed.
--
-- From here on the invariant holds for every row: the counter is a
-- denormalisation of the log, nothing else. This inserts only the *deficit* per
-- seed post, so a seed that already collected a real like keeps its number.
-- INSERT OR IGNORE + the (post_id, did) primary key make it re-runnable.

INSERT OR IGNORE INTO likes (post_id, did, at)
SELECT p.id,
       'seed:like:' || p.id || ':' || n,
       p.created_at
FROM posts p
CROSS JOIN (
  WITH RECURSIVE counter(n) AS (
    SELECT 1
    UNION ALL
    SELECT n + 1 FROM counter WHERE n < 64
  )
  SELECT n FROM counter
)
WHERE p.did LIKE 'seed:%'
  AND n <= p.likes - (SELECT COUNT(*) FROM likes l WHERE l.post_id = p.id);
