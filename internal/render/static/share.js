/* corner — share-as-image. No framework, no external library, no build step.

   Every note gets a small share icon in its footer (same 12px glyph, same
   busy pattern as like/delete — no animation of its own, so it is inert under
   prefers-reduced-motion by construction). Clicking it renders a 1080×1350
   portrait PNG on a canvas — the note's own paper tint, tape, grain, serif
   body — plus the permalink and a QR code, then hands the file to the Web
   Share API when the browser can carry files (mobile system sheet) or
   downloads it as corner-<hashid>.png. The picture is always light paper,
   whatever theme the viewer has: it is made for chat apps on white
   backgrounds. Deterministic on purpose — colours are hardcoded (never
   computedStyle) and tilt/grain derive from the hashid, so the same note
   renders identically. The QR encoder is from scratch (byte mode, versions
   1–3, EC M, all 8 masks scored) because this site forbids external code;
   window.CORNER_QR_TEST exposes it DOM-free: encode("<url>") returns
   {version, size, mask, modules}; rasterise .modules (quiet zone 4 modules)
   and scan it — it must decode back exactly. */
(function () {
  "use strict";
  /* -------------------------------------------- QR: minimal encoder ----- */

  // GF(256) arithmetic over x^8+x^4+x^3+x^2+1 (0x11d), tables built once.
  var GF_EXP = new Uint8Array(512), GF_LOG = new Uint8Array(256);
  (function () {
    var x = 1, i;
    for (i = 0; i < 255; i++) { GF_EXP[i] = x; GF_LOG[x] = i; x <<= 1; if (x & 0x100) x ^= 0x11d; }
    for (i = 255; i < 512; i++) GF_EXP[i] = GF_EXP[i - 255];
  })();
  function gfMul(a, b) { return (a === 0 || b === 0) ? 0 : GF_EXP[GF_LOG[a] + GF_LOG[b]]; }
  // Generator polynomial of degree n: prod_{i<n} (x - α^i), lowest-first.
  function rsGenPoly(n) {
    var p = [1], i, k, q;
    for (i = 0; i < n; i++) {
      q = new Array(p.length + 1).fill(0);
      for (k = 0; k < p.length; k++) { q[k] ^= gfMul(p[k], GF_EXP[i]); q[k + 1] ^= p[k]; }
      p = q;
    }
    return p;
  }
  // Reed–Solomon remainder (standard LFSR division, highest-first message).
  function rsEncode(data, ecCount) {
    var gen = rsGenPoly(ecCount), genHi = [], rem = [], i, k, factor;
    for (i = 0; i < ecCount; i++) { genHi.push(gen[ecCount - i]); rem.push(0); }
    genHi.push(gen[0]);
    for (i = 0; i < data.length; i++) {
      factor = data[i] ^ rem[0];
      for (k = 0; k < ecCount - 1; k++) rem[k] = rem[k + 1] ^ gfMul(factor, genHi[k + 1]);
      rem[ecCount - 1] = gfMul(factor, genHi[ecCount]);
    }
    return rem;
  }
  // 15-bit format string for one mask id; EC level M contributes 00.
  function formatBits(mask) {
    var rem = mask, i;
    for (i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >>> 9) & 1 ? 0x537 : 0);
    return ((mask << 10) | rem) ^ 0x5412;
  }
  function utf8(s) {
    if (typeof TextEncoder === "function") return new TextEncoder().encode(s);
    return Array.from(unescape(encodeURIComponent(s)), function (c) { return c.charCodeAt(0); });
  }
  function maskBit(id, r, c) { // the 8 standard mask conditions
    var x = (r * c) % 2 + (r * c) % 3, y = (r + c) % 2;
    return [(r + c) % 2 === 0, r % 2 === 0, c % 3 === 0, (r + c) % 3 === 0,
      (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0, x === 0, x % 2 === 0, (y + x) % 2 === 0][id];
  }
  // ISO penalty score, enough to pick a sane mask: runs ≥5, 2×2 blocks,
  // finder-like patterns, dark proportion.
  function runs(line) {
    var p = 0, run = 1, i;
    for (i = 1; i < line.length; i++) {
      if (line[i] === line[i - 1]) run++;
      else { if (run >= 5) p += 3 + run - 5; run = 1; }
    }
    return run >= 5 ? p + 3 + run - 5 : p;
  }
  function scoreMask(m, size) {
    var p = 0, r, c, i, line;
    for (r = 0; r < size; r++) {
      line = []; for (i = 0; i < size; i++) line.push(m[r][i]); p += runs(line);
      line = []; for (i = 0; i < size; i++) line.push(m[i][r]); p += runs(line);
    }
    for (r = 0; r < size - 1; r++) for (c = 0; c < size - 1; c++) {
      var v = m[r][c]; // 2×2 blocks of one colour
      if (m[r][c + 1] === v && m[r + 1][c] === v && m[r + 1][c + 1] === v) p += 3;
    }
    var F1 = [1, 0, 1, 1, 1, 0, 1, 0, 0, 0, 0], F2 = F1.slice().reverse();
    function hit(r, c, dr, dc) {
      for (i = 0; i < 11; i++) {
        var rr = r + dr * i, cc = c + dc * i;
        if (rr < 0 || rr >= size || cc < 0 || cc >= size || (m[rr][cc] !== F1[i] && m[rr][cc] !== F2[i])) return false;
      }
      return true;
    }
    for (r = 0; r < size; r++) for (c = 0; c <= size - 11; c++) if (hit(r, c, 0, 1)) p += 40;
    for (c = 0; c < size; c++) for (r = 0; r <= size - 11; r++) if (hit(r, c, 1, 0)) p += 40;
    var dark = 0; for (r = 0; r < size; r++) for (c = 0; c < size; c++) dark += m[r][c];
    return p + 10 * Math.floor(Math.abs(dark * 100 / (size * size) - 50) / 5);
  }

  function encodeQR(text) {
    var bytes = utf8(String(text));
    // Versions 1–3 at EC M hold 14 / 26 / 42 bytes. Permalinks are short.
    if (bytes.length > 42) return null;
    var version = bytes.length <= 14 ? 1 : bytes.length <= 26 ? 2 : 3;
    var size = 17 + 4 * version, dataCw = [16, 28, 44][version - 1], ecCw = [10, 16, 26][version - 1];
    var bits = [];
    function put(v, n) { for (var i = n - 1; i >= 0; i--) bits.push((v >>> i) & 1); }
    put(4, 4); put(bytes.length, 8); // byte mode, 8-bit count (versions 1–9)
    for (var i = 0; i < bytes.length; i++) put(bytes[i], 8);
    var cap = dataCw * 8, cw = [], pad = [0xEC, 0x11], j, b;
    for (i = 0; i < 4 && bits.length < cap; i++) bits.push(0); // terminator
    while (bits.length % 8) bits.push(0);
    for (i = 0; i < bits.length; i += 8) { b = 0; for (j = 0; j < 8; j++) b = (b << 1) | bits[i + j]; cw.push(b); }
    for (i = 0; cw.length < dataCw; i++) cw.push(pad[i % 2]);
    var all = cw.concat(rsEncode(cw, ecCw));
    var m = [], f = [], r, c;
    for (r = 0; r < size; r++) { m.push(new Array(size).fill(0)); f.push(new Array(size).fill(false)); }
    function setFn(rr, cc, dark) { m[rr][cc] = dark ? 1 : 0; f[rr][cc] = true; }
    function ring(r0, c0) { // finder + separator, 9×9
      for (var dr = -1; dr <= 7; dr++) for (var dc = -1; dc <= 7; dc++) {
        var rr = r0 + dr, cc2 = c0 + dc, inside = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6;
        if (rr < 0 || rr >= size || cc2 < 0 || cc2 >= size) continue;
        setFn(rr, cc2, inside && (dr === 0 || dr === 6 || dc === 0 || dc === 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4)));
      }
    }
    ring(0, 0); ring(0, size - 7); ring(size - 7, 0);
    for (i = 8; i < size - 8; i++) { // timing patterns
      if (!f[6][i]) setFn(6, i, i % 2 === 0);
      if (!f[i][6]) setFn(i, 6, i % 2 === 0);
    }
    if (version >= 2) { // one alignment pattern, centre 18 / 22
      var a = 4 * version + 10;
      for (var dr2 = -2; dr2 <= 2; dr2++) for (var dc2 = -2; dc2 <= 2; dc2++)
        setFn(a + dr2, a + dc2, Math.max(Math.abs(dr2), Math.abs(dc2)) !== 1);
    }
    for (i = 0; i < 9; i++) { // reserve the format strips
      if (i !== 6) { if (!f[8][i]) setFn(8, i, false); if (!f[i][8]) setFn(i, 8, false); }
      if (i < 8) {
        if (!f[8][size - 1 - i]) setFn(8, size - 1 - i, false);
        if (!f[size - 1 - i][8]) setFn(size - 1 - i, 8, false);
      }
    }
    setFn(size - 8, 8, true); // dark module
    var bitIdx = 0, totalBits = all.length * 8;
    for (var right = size - 1; right >= 1; right -= 2) { // standard zig-zag placement
      if (right === 6) right = 5;
      for (var vert = 0; vert < size; vert++) for (j = 0; j < 2; j++) {
        var cc3 = right - j, rr3 = ((right + 1) & 2) === 0 ? size - 1 - vert : vert;
        if (!f[rr3][cc3] && bitIdx < totalBits) { m[rr3][cc3] = (all[bitIdx >> 3] >>> (7 - (bitIdx & 7))) & 1; bitIdx++; }
      }
    }
    function toggle(id) {
      for (r = 0; r < size; r++) for (c = 0; c < size; c++) if (!f[r][c] && maskBit(id, r, c)) m[r][c] ^= 1;
    }
    var bestScore = Infinity, bestMask = 0;
    for (i = 0; i < 8; i++) { // try every mask, keep the least-penalised
      toggle(i);
      var s = scoreMask(m, size);
      if (s < bestScore) bestScore = s, bestMask = i;
      toggle(i);
    }
    toggle(bestMask); // m ends unmasked; re-apply the winning one
    // Format information, both copies; the dark module stays as placed.
    // Copy 1 around the top-left finder (bit 6 skips the timing row/col),
    // copy 2 along row 8 / col 8 near the other two finders.
    var bits15 = formatBits(bestMask);
    function bit(n) { return (bits15 >>> n) & 1; }
    for (i = 0; i <= 5; i++) { m[i][8] = bit(i); m[8][i] = bit(14 - i); }
    m[7][8] = bit(6); m[8][8] = bit(7); m[8][7] = bit(8);
    for (i = 0; i < 8; i++) m[8][size - 1 - i] = bit(i);
    for (i = 0; i < 7; i++) m[size - 7 + i][8] = bit(8 + i);
    return { version: version, size: size, mask: bestMask, modules: m };
  }
  /* ----------------------------------- deterministic note decoration ---- */

  function strSeed(s) { // FNV-1a
    var h = 2166136261, i;
    for (i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); }
    return h >>> 0;
  }
  function rng32(seed) { // mulberry32
    var a = seed >>> 0;
    return function () {
      var t = (a = (a + 0x6D2B79F5) >>> 0);
      t = Math.imul(t ^ (t >>> 15), t | 1);
      t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }
  /* -------------------------------------------- canvas: the picture ----- */

  // Light theme only (see header comment). Same values as style.css.
  var C = {
    desk: "#E6DECD", ink: "#2B2721", ink2: "#665D50", rule: "#D8D2C2",
    surface: "#F3EFE2", tape: "rgba(246, 238, 205, 0.62)",
    paper: ["#FCF4DA", "#FAE6DD", "#F3EFE2", "#FBEBCF", "#E9F0E1"]
  };
  var SERIF = '"Iowan Old Style","Palatino Linotype",Palatino,"Songti SC",' +
    '"Noto Serif CJK SC","Source Han Serif SC","SimSun",Georgia,serif';
  var MONO = 'ui-monospace,"SF Mono","JetBrains Mono","Cascadia Mono",' +
    '"Noto Sans Mono",monospace';

  // Break opportunities: spaces and after CJK glyphs (bodies may be zh/en).
  // Break opportunities: spaces and after CJK glyphs (bodies may be zh/en).
  function breakTokens(s) {
    function cjk(c) {
      var n = c.codePointAt(0);
      return (n >= 0x2E80 && n <= 0x9FFF) || (n >= 0xF900 && n <= 0xFAFF) || (n >= 0xFF00 && n <= 0xFFEF);
    }
    var out = [], cur = "", i, chars = Array.from(s);
    for (i = 0; i < chars.length; i++) {
      cur += chars[i];
      if (chars[i] === " " || cjk(chars[i])) { out.push(cur); cur = ""; }
    }
    if (cur) out.push(cur);
    return out;
  }
  // Greedy wrap with ellipsis truncation at maxLines.
  function layout(ctx, text, maxW, maxLines) {
    var lines = [], truncated = false, pi, j, paras = String(text).split("\n");
    for (pi = 0; pi < paras.length && !truncated; pi++) {
      var tk = breakTokens(paras[pi]), line = "";
      for (j = 0; j < tk.length; j++) {
        var t0 = tk[j];
        if (line && ctx.measureText(line + t0).width > maxW) {
          lines.push(line.replace(/\s+$/, ""));
          line = t0.replace(/^\s+/, "");
        } else if (!line && ctx.measureText(t0).width > maxW) {
          var chars = Array.from(t0), piece = "";
          for (var ci = 0; ci < chars.length; ci++) { // one long token: hard-break
            if (piece && ctx.measureText(piece + chars[ci]).width > maxW) { lines.push(piece); piece = chars[ci]; }
            else piece += chars[ci];
          }
          line = piece;
        } else line += t0;
        if (lines.length === maxLines) { truncated = true; break; }
      }
      if (!truncated && line) lines.push(line.replace(/\s+$/, ""));
      if (lines.length === maxLines) truncated = pi < paras.length - 1 || j < tk.length;
    }
    if (truncated) {
      var last = lines[maxLines - 1] || "";
      while (last && ctx.measureText(last + "…").width > maxW) last = last.slice(0, -1);
      lines[maxLines - 1] = last + "…";
    }
    return lines;
  }

  function drawQR(ctx, qr, x, y, box) {
    ctx.fillStyle = C.surface; ctx.fillRect(x, y, box, box);
    ctx.strokeStyle = C.rule; ctx.lineWidth = 2;
    ctx.strokeRect(x + 1, y + 1, box - 2, box - 2);
    if (!qr) return;
    var s = Math.floor(box / (qr.size + 8));
    var ox = x + Math.floor((box - (qr.size + 8) * s) / 2), oy = y + ox - x;
    ctx.fillStyle = C.ink; // modules in the site ink, not black
    for (var r = 0; r < qr.size; r++) for (var c = 0; c < qr.size; c++) {
      if (qr.modules[r][c]) ctx.fillRect(ox + (c + 4) * s, oy + (r + 4) * s, s, s);
    }
  }

  function draw(canvas, data) {
    var ctx = canvas.getContext && canvas.getContext("2d");
    if (!ctx || !data) return false;
    var PW = 936, PH = 968, PX = 72, PY = 96, pad = 64, i;
    // Tilt −2°..+2° and grain derive from the hashid: same note, same picture.
    var angle = (strSeed(data.hashid + "/tilt") % 41 - 20) / 10, rand = rng32(strSeed(data.hashid + "/grain"));
    ctx.fillStyle = C.desk; ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.save();
    ctx.translate(PX + PW / 2, PY + PH / 2);
    ctx.rotate(angle * Math.PI / 180);
    // Paper with the two-layer contact shadow from --note-shadow, plus the
    // same crease hairlines and −3° tape the page's notes carry.
    ctx.shadowColor = "rgba(74,58,38,0.18)"; ctx.shadowBlur = 24; ctx.shadowOffsetY = 8;
    ctx.fillStyle = C.paper[data.paper]; ctx.fillRect(-PW / 2, -PH / 2, PW, PH);
    ctx.shadowColor = "transparent"; ctx.shadowBlur = 0; ctx.shadowOffsetY = 0;
    ctx.fillStyle = "rgba(255,255,255,0.62)"; ctx.fillRect(-PW / 2, -PH / 2, PW, 2); // crease
    ctx.fillStyle = "rgba(0,0,0,0.045)"; ctx.fillRect(-PW / 2, PH / 2 - 2, PW, 2);
    // Grain: sparse light pixels, seeded so the note always renders alike.
    var dots = Math.floor(PW * PH / 2400);
    for (i = 0; i < dots; i++) {
      ctx.globalAlpha = 0.15 + rand() * 0.3;
      ctx.fillStyle = "#FFFFFF";
      ctx.fillRect(-PW / 2 + rand() * (PW - 2), -PH / 2 + rand() * (PH - 2), rand() < 0.85 ? 1 : 2, rand() < 0.85 ? 1 : 2);
    }
    ctx.globalAlpha = 1;
    ctx.save(); // tape across the top edge: colour, size, −3° of .note.taped::before
    ctx.translate(-PW / 2 + 96, -PH / 2); ctx.rotate(-3 * Math.PI / 180);
    ctx.shadowColor = "rgba(74,58,38,0.10)"; ctx.shadowBlur = 4; ctx.shadowOffsetY = 2;
    ctx.fillStyle = C.tape; ctx.fillRect(-72, -16, 144, 32);
    ctx.restore();
    ctx.textBaseline = "alphabetic";
    ctx.fillStyle = C.ink2; ctx.font = "26px " + MONO;
    ctx.fillText("#" + data.hashid, -PW / 2 + pad, -PH / 2 + 92);
    ctx.fillStyle = C.ink; ctx.font = "44px " + SERIF; // before layout: it measures
    var lines = layout(ctx, data.body, PW - pad * 2, 8), y = -PH / 2 + 172;
    for (i = 0; i < lines.length; i++, y += 64) ctx.fillText(lines[i], -PW / 2 + pad, y);
    if (data.nick) { // optional nickname, same treatment as .note-nick
      ctx.fillStyle = C.ink2; ctx.font = "26px " + MONO;
      ctx.fillText("— " + data.nick, -PW / 2 + pad, y + 36); }
    ctx.restore();
    // Footer, page chrome: permalink left, QR right, never rotated.
    ctx.fillStyle = C.ink2; ctx.font = "26px " + MONO;
    if (ctx.measureText(data.url).width > 832 - PX - 32) ctx.font = "22px " + MONO;
    ctx.fillText(data.url, PX, 1209);
    drawQR(ctx, data.qr, 832, 1112, 176);
    ctx.textAlign = "center"; ctx.font = "20px " + MONO;
    ctx.fillText("corner", 832 + 88, 1112 + 176 + 30);
    ctx.textAlign = "left";
    return true;
  }
  /* ------------------------------------------------ DOM wiring ---------- */

  function t(key, fallback) {
    if (window.CORNER_T) { var s = window.CORNER_T(key, fallback); if (s) return s; }
    return fallback || key;
  }
  var toastTimer;
  function toast(message) { // same #toast element app.js uses
    var el = document.getElementById("toast");
    if (!el) return;
    el.textContent = message;
    el.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { el.hidden = true; }, 4200);
  }
  function busy(el, on) { // the like/delete pattern; no animation involved
    if (!el) return;
    if (on) { el.setAttribute("aria-busy", "true"); el.disabled = true; }
    else { el.removeAttribute("aria-busy"); el.disabled = false; }
  }
  // BASE_URL travels in the canonical link tag; no backend change needed.
  function baseUrl() {
    var link = document.querySelector('link[rel="canonical"]');
    try { if (link && link.href) return new URL(link.href).origin; } catch (e) {}
    return location.origin;
  }

  function readNote(note) {
    if (!note) return null;
    var hashid = note.getAttribute("data-hashid");
    var bodyEl = note.querySelector(".note-body");
    if (!hashid || !bodyEl) return null;
    var nickEl = note.querySelector(".note-nick");
    var cls = note.className.match(/(?:^|\s)paper-([0-4])(?:\s|$)/);
    return {
      hashid: hashid, body: bodyEl.textContent, nick: nickEl ? nickEl.textContent : "",
      paper: cls ? +cls[1] : 2, url: baseUrl() + "/p/" + hashid
    };
  }

  function makeImage(note, btn) {
    var data = readNote(note);
    if (!data) return;
    busy(btn, true);
    var canvas = document.createElement("canvas");
    canvas.width = 1080; canvas.height = 1350;
    data.qr = encodeQR(data.url);
    var name = "corner-" + data.hashid + ".png", fail = function () { toast(t("share.error", "Could not make the image.")); };
    if (!draw(canvas, data)) { busy(btn, false); fail(); return; }
    canvas.toBlob(function (blob) {
      busy(btn, false);
      if (!blob) { fail(); return; }
      var file = null;
      try { file = new File([blob], name, { type: "image/png" }); } catch (e) {}
      // Web Share API when it can carry files (mobile system sheet); the user
      // cancelling the sheet is not an error. Otherwise: download.
      if (file && navigator.canShare && navigator.canShare({ files: [file] })) {
        navigator.share({ files: [file] }).catch(function () {});
      } else {
        var url = URL.createObjectURL(blob), a = document.createElement("a");
        a.href = url;
        a.download = name;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(function () { URL.revokeObjectURL(url); }, 4000);
        toast(t("share.saved", "Image saved."));
      }
    }, "image/png");
  }
  /* ------------------------------------------------ test hooks ---------- */

  if (typeof window !== "undefined") {
    window.CORNER_QR_TEST = { encode: encodeQR, format: formatBits, rs: rsEncode, gfMul: gfMul };
    window.CORNER_SHARE_TEST = { draw: draw, readNote: readNote, layout: layout };
  }
  if (typeof document !== "undefined" && document.addEventListener) {
    document.addEventListener("click", function (ev) {
      var btn = ev.target && ev.target.closest && ev.target.closest(".share");
      if (!btn || btn.disabled) return;
      var note = btn.closest(".note");
      if (!note) return;
      ev.preventDefault(); // the whole note is a stretched link; this is ours
      makeImage(note, btn);
    });
  }
})();
