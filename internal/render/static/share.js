/* corner — share-as-image. No framework, no external library, no build step.

   Every note gets a small share icon in its footer (same 12px glyph, same
   busy pattern as like/delete). Clicking it renders a portrait PNG on a
   canvas — the note's own paper tint, tape, grain, serif body — plus the
   permalink and a QR code (encoder in qr.js), then opens the self-drawn
   #share dialog with a scaled preview of that very canvas. The dialog is
   the preview plus one tight action row: copy picture (clipboard.write +
   ClipboardItem), share picture (Web Share API, revealed only after
   canShare says the browser can carry files, i.e. phones) and copy link.
   There is no done button on purpose: the corner X, Esc and a backdrop
   click all close it, and a phone saves the picture by long-pressing the
   preview. When the clipboard cannot take an image (e.g. Firefox) copy
   falls back to a download + toast. Paper height adapts
   to the body's line count — a short note must not sit on half a page of
   empty paper — floored so the picture stays clearly portrait, with the QR
   and footer riding the paper's bottom edge, not the canvas's. The picture
   is always light paper, whatever theme the viewer has: it is made for
   chat apps on white backgrounds. Deterministic on purpose — colours are
   hardcoded (never computedStyle) and tilt/grain derive from the hashid,
   so the same note renders identically. */
(function () {
  "use strict";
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
    var PW = 936, PX = 72, pad = 64, i;
    // Measure first: paper height follows the body's line count (64 per line),
    // floored so even a one-liner keeps a note's proportions. The picture
    // itself never drops below 1080×1248, so it stays clearly portrait.
    ctx.font = "44px " + SERIF;
    var lines = layout(ctx, data.body, PW - pad * 2, 8);
    var PH = Math.max(464, 968 - 64 * (8 - Math.max(1, lines.length)));
    var FOOT = 286; // below the paper: gap 48 + QR 176 + caption 30 + pad 32
    var H = Math.max(1248, 96 + PH + FOOT);
    var PY = 96 + Math.floor((H - 96 - PH - FOOT) / 2); // centre paper + footer
    canvas.width = 1080; canvas.height = H;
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
    ctx.fillStyle = C.ink; ctx.font = "44px " + SERIF;
    var y = -PH / 2 + 172;
    for (i = 0; i < lines.length; i++, y += 64) ctx.fillText(lines[i], -PW / 2 + pad, y);
    if (data.nick) { // optional nickname, same treatment as .note-nick
      ctx.fillStyle = C.ink2; ctx.font = "26px " + MONO;
      ctx.fillText("— " + data.nick, -PW / 2 + pad, y + 36); }
    ctx.restore();
    // Footer rides the paper's bottom edge, never the canvas's.
    var QR_Y = PY + PH + 48;
    ctx.fillStyle = C.ink2; ctx.font = "26px " + MONO;
    if (ctx.measureText(data.url).width > 832 - PX - 32) ctx.font = "22px " + MONO;
    ctx.fillText(data.url, PX, QR_Y + 97);
    drawQR(ctx, data.qr, 832, QR_Y, 176);
    ctx.textAlign = "center"; ctx.font = "20px " + MONO;
    ctx.fillText("corner", 832 + 88, QR_Y + 206);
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

  /* ------------------------------------------- share dialog: #share ----- */

  var dlg, preview, btnCopy, btnSend, btnLink, current;

  // The encoder lives in qr.js, loaded before this file (both defer).
  function encodeQR(url) { return window.CORNER_QR ? window.CORNER_QR.encode(url) : null; }
  function fileName(data) { return "corner-" + data.hashid + ".png"; }
  function blobOf(canvas) {
    return new Promise(function (resolve) { canvas.toBlob(resolve, "image/png"); });
  }
  function save(blob, name) { // the fallback path: a plain download + toast
    var url = URL.createObjectURL(blob), a = document.createElement("a");
    a.href = url;
    a.download = name;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(function () { URL.revokeObjectURL(url); }, 4000);
    toast(t("share.saved", "Image saved."));
  }

  // Clipboard path: PNG blob via ClipboardItem. Browsers that cannot put an
  // image on the clipboard (Firefox) fall back to the download above.
  function copyImage() {
    if (!current || !current.blob) return;
    var name = fileName(current.data), done = function () { dlg.close(); };
    if (navigator.clipboard && window.ClipboardItem) {
      navigator.clipboard.write([new ClipboardItem({ "image/png": current.blob })])
        .then(function () { toast(t("share.copied", "Picture copied.")); done(); })
        .catch(function () { save(current.blob, name); done(); });
    } else {
      save(current.blob, name); done();
    }
  }
  function legacyCopy(text) { // last resort: hidden textarea + execCommand
    var ta = document.createElement("textarea");
    ta.className = "scratch";
    ta.value = text;
    ta.setAttribute("readonly", "");
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); } catch (e) {}
    ta.remove();
  }
  function copyLink() {
    if (!current) return;
    var url = current.data.url;
    function ok() { toast(t("share.linked", "Link copied.")); }
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(url).then(ok, function () { legacyCopy(url); ok(); });
    } else { legacyCopy(url); ok(); }
  }
  function webShare() {
    if (current && current.file) navigator.share({ files: [current.file] }).catch(function () {});
  }

  function openShare(note, btn) {
    var data = readNote(note);
    if (!data) return;
    busy(btn, true);
    data.qr = encodeQR(data.url);
    var canvas = document.createElement("canvas");
    if (!draw(canvas, data)) { busy(btn, false); toast(t("share.error", "Could not make the image.")); return; }
    busy(btn, false);
    current = { data: data, canvas: canvas, blob: null, file: null };
    preview.textContent = "";
    preview.appendChild(canvas); // the dialog shows the real canvas, scaled by CSS
    btnSend.hidden = true;
    busy(btnCopy, true);
    blobOf(canvas).then(function (blob) {
      if (!current || current.canvas !== canvas) return;
      current.blob = blob;
      busy(btnCopy, false);
      if (!blob) return;
      try { current.file = new File([blob], fileName(data), { type: "image/png" }); } catch (e) { return; }
      // The share button only exists where the system sheet can carry files.
      if (navigator.canShare && navigator.canShare({ files: [current.file] })) btnSend.hidden = false;
    });
    dlg.showModal();
  }
  // No <dialog> support: behave like the old one-shot flow (share sheet or
  // download), so the button never dead-ends.
  function directShare(note, btn) {
    var data = readNote(note);
    if (!data) return;
    busy(btn, true);
    data.qr = encodeQR(data.url);
    var canvas = document.createElement("canvas");
    if (!draw(canvas, data)) { busy(btn, false); toast(t("share.error", "Could not make the image.")); return; }
    blobOf(canvas).then(function (blob) {
      busy(btn, false);
      if (!blob) { toast(t("share.error", "Could not make the image.")); return; }
      var file = null;
      try { file = new File([blob], fileName(data), { type: "image/png" }); } catch (e) {}
      if (file && navigator.canShare && navigator.canShare({ files: [file] })) {
        navigator.share({ files: [file] }).catch(function () {});
      } else save(blob, fileName(data));
    });
  }
  function wireDialog() {
    var el = document.getElementById("share-dialog");
    if (!el || typeof el.showModal !== "function") return;
    preview = el.querySelector(".share-preview");
    btnCopy = document.getElementById("share-copy");
    btnSend = document.getElementById("share-send");
    btnLink = document.getElementById("share-link");
    if (!preview || !btnCopy || !btnLink) return;
    dlg = el; // only fully wired dialogs take over the click
    btnCopy.addEventListener("click", copyImage);
    btnLink.addEventListener("click", copyLink);
    if (btnSend) btnSend.addEventListener("click", webShare);
    var close = document.getElementById("share-close"); // corner X
    if (close) close.addEventListener("click", function () { dlg.close(); });
    dlg.addEventListener("click", function (ev) { // backdrop click = cancel
      if (ev.target === dlg) dlg.close();
    });
  }
  /* ------------------------------------------------ test hooks ---------- */

  if (typeof window !== "undefined") {
    window.CORNER_SHARE_TEST = { draw: draw, readNote: readNote, layout: layout };
  }
  if (typeof document !== "undefined" && document.addEventListener) {
    wireDialog();
    document.addEventListener("click", function (ev) {
      var btn = ev.target && ev.target.closest && ev.target.closest(".share");
      if (!btn || btn.disabled) return;
      var note = btn.closest(".note");
      if (!note) return;
      ev.preventDefault(); // the whole note is a stretched link; this is ours
      if (dlg) openShare(note, btn);
      else directShare(note, btn);
    });
  }
})();
