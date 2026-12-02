/* corner — QR encoder for the share picture. No framework, no external
   library: this site forbids outside code. Byte mode, versions 1–3, EC
   level M, all 8 masks scored. window.CORNER_QR_TEST exposes it DOM-free:
   encode("<url>") returns {version, size, mask, modules}; rasterise
   .modules (quiet zone 4 modules) and scan it — it must decode back
   exactly. share.js calls encodeQR() from here. */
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

  if (typeof window !== "undefined") {
    window.CORNER_QR = { encode: encodeQR }; // consumed by share.js
    window.CORNER_QR_TEST = { encode: encodeQR, format: formatBits, rs: rsEncode, gfMul: gfMul };
  }
})();
