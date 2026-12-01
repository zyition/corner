-- 0002_seed — 26 sentences so the shelf is not empty on day one (SPEC §Ranking).
--
-- These rows are decorative but honest: they have a real did in a namespace the
-- validator can never produce ('seed:'), real timestamps spread over ~28 days,
-- and like counts with no `likes` rows behind them (see DESIGN §6.4).
--
-- The NOT EXISTS guard is belt-and-braces: migrations run once, but a rebuilt
-- database should still come up looking alive.

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '今天什么都没发生，我很满意。', NULL, 'seed:0001', 'zh', 12, unixepoch('now') - 300
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0001');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'the kettle is still warm', 'm.', 'seed:0002', 'en', 5, unixepoch('now') - 5400
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0002');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '下雨了，我把窗户留了一条缝。', NULL, 'seed:0003', 'zh', 3, unixepoch('now') - 10800
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0003');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'nobody saw the moon but me, and I am telling you now', NULL, 'seed:0004', 'en', 9, unixepoch('now') - 21600
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0004');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '还好。', NULL, 'seed:0005', 'zh', 2, unixepoch('now') - 40000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0005');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'Called my mother. She talked about tomatoes for eleven minutes. I listened to all of it.', 's.', 'seed:0006', 'en', 15, unixepoch('now') - 72000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0006');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '地铁上有人给我让座，我说谢谢，然后我们都看着窗外。', NULL, 'seed:0007', 'zh', 4, unixepoch('now') - 90000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0007');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'quiet', NULL, 'seed:0008', 'en', 0, unixepoch('now') - 130000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0008');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '把去年冬天的大衣送去干洗了。', NULL, 'seed:0009', 'zh', 1, unixepoch('now') - 180000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0009');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'I keep the receipt of a coffee I did not drink.', NULL, 'seed:0010', 'en', 7, unixepoch('now') - 260000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0010');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '猫在键盘上睡着了，我把工作往后推了一小时。', NULL, 'seed:0011', 'zh', 21, unixepoch('now') - 300000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0011');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'It is fine.', NULL, 'seed:0012', 'en', 3, unixepoch('now') - 400000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0012');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '爷爷的收音机还能用。', NULL, 'seed:0013', 'zh', 6, unixepoch('now') - 500000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0013');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'walked home the long way just to finish the song', 'h.', 'seed:0014', 'en', 11, unixepoch('now') - 620000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0014');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '第一次自己煮了粥，没有糊。', NULL, 'seed:0015', 'zh', 8, unixepoch('now') - 700000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0015');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'The plant I thought died has a new leaf.', NULL, 'seed:0016', 'en', 30, unixepoch('now') - 900000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0016');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '楼下修鞋的师傅今天收摊很早。', NULL, 'seed:0017', 'zh', 2, unixepoch('now') - 1000000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0017');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '6:41 and the bakery light is already on.', NULL, 'seed:0018', 'en', 5, unixepoch('now') - 1200000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0018');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '买了一本看过的书，想再读一遍。', NULL, 'seed:0019', 'zh', 4, unixepoch('now') - 1300000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0019');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'She said see you tomorrow. She meant it.', 't.', 'seed:0020', 'en', 17, unixepoch('now') - 1600000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0020');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '今晚的月亮被云吃掉了一半。', NULL, 'seed:0021', 'zh', 9, unixepoch('now') - 1900000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0021');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'nothing to report, just wanted to write something down', NULL, 'seed:0022', 'en', 1, unixepoch('now') - 2100000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0022');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '换了一条路回家，发现一家很小的面馆。', NULL, 'seed:0023', 'zh', 13, unixepoch('now') - 2200000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0023');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'my father still calls the dog by my name', 'e.', 'seed:0024', 'en', 26, unixepoch('now') - 2300000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0024');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT '早上六点的公交只有四个人。', NULL, 'seed:0025', 'zh', 3, unixepoch('now') - 2400000
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0025');

INSERT INTO posts (body, nick, did, lang, likes, created_at)
SELECT 'Somewhere a door closes softly and that is the whole day.', NULL, 'seed:0026', 'en', 8, unixepoch('now') - 2419200
WHERE NOT EXISTS (SELECT 1 FROM posts WHERE did = 'seed:0026');
