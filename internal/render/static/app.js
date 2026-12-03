/* corner — client-side glue. No framework, no build step, no cookies.

   Everything here is an enhancement: with JS off the wall still reads, and only
   the write controls do nothing. Nothing is sent anywhere except a same-origin
   fetch from an explicit user action. */
(function () {
  "use strict";

  var MAX = 200;

  /* ------------------------------------------------------------ helpers */

  function $(sel, root) { return (root || document).querySelector(sel); }
  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }

  function t(key, fallback) {
    if (window.CORNER_T) {
      var s = window.CORNER_T(key, fallback);
      if (s) return s;
    }
    return fallback || key;
  }

  function store(key, value) {
    try {
      if (value === null) { localStorage.removeItem(key); return null; }
      if (value === undefined) return localStorage.getItem(key);
      localStorage.setItem(key, value);
      return value;
    } catch (e) { return null; }
  }

  function list(key) {
    try {
      var raw = localStorage.getItem(key);
      if (!raw) return [];
      var v = JSON.parse(raw);
      return Array.isArray(v) ? v : [];
    } catch (e) { return []; }
  }

  function saveList(key, arr) { store(key, JSON.stringify(arr)); }

  // The device id: random, generated once, meaningless anywhere else.
  function did() {
    var d = store("corner.did");
    if (d && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(d)) return d;
    d = (window.crypto && crypto.randomUUID) ? crypto.randomUUID() : fallbackUUID();
    store("corner.did", d);
    return d;
  }

  function fallbackUUID() {
    var b = new Uint8Array(16);
    if (window.crypto && crypto.getRandomValues) crypto.getRandomValues(b);
    else for (var i = 0; i < 16; i++) b[i] = Math.floor(Math.random() * 256);
    b[6] = (b[6] & 0x0f) | 0x40;
    b[8] = (b[8] & 0x3f) | 0x80;
    var h = Array.prototype.map.call(b, function (x) { return ("0" + x.toString(16)).slice(-2); }).join("");
    return h.slice(0, 8) + "-" + h.slice(8, 12) + "-" + h.slice(12, 16) + "-" + h.slice(16, 20) + "-" + h.slice(20);
  }

  function api(path, payload) {
    return fetch(path, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    }).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (body) {
        if (!res.ok) {
          var err = new Error((body.error && body.error.code) || "http_" + res.status);
          err.code = body.error && body.error.code;
          throw err;
        }
        return body;
      });
    });
  }

  function busy(el, on) {
    if (!el) return;
    if (on) { el.setAttribute("aria-busy", "true"); el.disabled = true; }
    else { el.removeAttribute("aria-busy"); el.disabled = false; }
  }

  function reducedMotion() {
    return !!(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);
  }

  /* ------------------------------------------------------ toast + confirm */

  var toastTimer;

  function toast(message) {
    var el = document.getElementById("toast");
    if (!el) return;
    el.textContent = message;
    el.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { el.hidden = true; }, 4200);
  }

  function errorText(code) {
    if (code === "not_owner") return t("error.not_yours", "That one isn't yours.");
    if (code === "not_found") return t("error.gone", "That sentence is already gone.");
    if (code === "http_500" || code === "internal") return t("error.server", "Something broke on my side. Try again?");
    if (code === "banned_text") return t("compose.rejected", "That word is not welcome here.");
    return t("error.network", "No connection. Nothing was lost.");
  }

  // Native <dialog>: focus trap, Esc-to-cancel and the backdrop for free.
  function ask() {
    var dlg = document.getElementById("confirm");
    if (!dlg || typeof dlg.showModal !== "function") {
      return Promise.resolve(window.confirm(t("card.confirm_title", "Delete this sentence?")));
    }
    return new Promise(function (resolve) {
      function done() {
        dlg.removeEventListener("close", done);
        resolve(dlg.returnValue === "ok");
      }
      dlg.returnValue = "";
      dlg.addEventListener("close", done);
      dlg.showModal();
    });
  }

  /* -------------------------------------------------------- like / delete */

  var liked = list("corner.liked");
  var mine = list("corner.mine");

  function markLiked(hashid, on) {
    var i = liked.indexOf(hashid);
    if (on && i < 0) liked.push(hashid);
    if (!on && i >= 0) liked.splice(i, 1);
    saveList("corner.liked", liked);
  }

  // Same sprite the server renders, so a JS-built note and an SSR note are
  // identical (and the outline/solid switch lives in one place).
  function heartIcon() {
    var NS = "http://www.w3.org/2000/svg";
    var svg = document.createElementNS(NS, "svg");
    svg.setAttribute("class", "heart");
    svg.setAttribute("viewBox", "0 0 16 16");
    svg.setAttribute("width", "14");
    svg.setAttribute("height", "14");
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("focusable", "false");
    var use = document.createElementNS(NS, "use");
    use.setAttribute("href", "#i-heart");
    svg.appendChild(use);
    return svg;
  }

  function deleteButton(hashid) {
    var tpl = document.getElementById("tpl-del");
    if (!tpl) return null;
    var node = tpl.content.firstElementChild.cloneNode(true);
    node.setAttribute("data-hashid", hashid);
    node.setAttribute("aria-label", t("card.delete_aria", "delete this sentence"));
    return node;
  }

  // Same pattern as deleteButton: the share icon is owned by share.js's
  // delegated click handler, the button itself just has to exist.
  function shareButton(hashid) {
    var tpl = document.getElementById("tpl-share");
    if (!tpl) return null;
    var node = tpl.content.firstElementChild.cloneNode(true);
    node.setAttribute("data-hashid", hashid);
    node.setAttribute("aria-label", t("card.share_aria", "save as an image"));
    return node;
  }

  function paintNote(note) {
    if (!note) return;
    var hashid = note.getAttribute("data-hashid");

    var like = $(".like", note);
    if (like) like.setAttribute("aria-pressed", liked.indexOf(hashid) >= 0 ? "true" : "false");

    var del = $(".del", note);
    if (mine.indexOf(hashid) >= 0) {
      if (!del) {
        var foot = $(".note-foot", note);
        if (foot) {
          var fresh = deleteButton(hashid);
          // After the share glyph, before the coarse time — the meta row reads
          // like → share → delete, then the timestamp takes the slack.
          if (fresh) foot.insertBefore(fresh, $(".when", note));
        }
      }
    } else if (del) {
      del.remove();
    }
  }

  function paintAll() { $$(".note").forEach(paintNote); }

  function setCount(like, n) {
    var num = $(".n", like);
    if (num) num.textContent = String(n);
  }

  function twitch(note) {
    if (!note || reducedMotion()) return;
    note.classList.remove("is-twitching");
    void note.offsetWidth; // restart the animation
    note.classList.add("is-twitching");
  }

  function toggleLike(like) {
    var hashid = like.getAttribute("data-hashid");
    var on = like.getAttribute("aria-pressed") !== "true";
    var num = $(".n", like);
    var before = parseInt(num ? num.textContent : "0", 10) || 0;

    like.setAttribute("aria-pressed", on ? "true" : "false");
    setCount(like, Math.max(0, before + (on ? 1 : -1)));
    markLiked(hashid, on);
    twitch(like.closest(".note"));
    busy(like, true);

    api(on ? "/api/like" : "/api/unlike", { hashid: hashid, did: did() })
      .then(function (body) {
        if (typeof body.likes === "number") setCount(like, body.likes);
      })
      .catch(function (e) {
        like.setAttribute("aria-pressed", on ? "false" : "true");
        setCount(like, before);
        markLiked(hashid, !on);
        toast(errorText(e.code));
      })
      .then(function () { busy(like, false); });
  }

  function removeCard(btn) {
    var hashid = btn.getAttribute("data-hashid");

    ask().then(function (ok) {
      if (!ok) return;

      busy(btn, true);
      api("/api/delete", { hashid: hashid, did: did() })
        .then(function () {
          var note = btn.closest(".note");
          if (note) note.parentNode.removeChild(note);

          var i = mine.indexOf(hashid);
          if (i >= 0) { mine.splice(i, 1); saveList("corner.mine", mine); }

          if (!$$(".note").length) window.location.reload();
        })
        .catch(function (e) {
          busy(btn, false);
          toast(errorText(e.code));
          if (e.code === "not_owner" || e.code === "not_found") {
            var j = mine.indexOf(hashid);
            if (j >= 0) { mine.splice(j, 1); saveList("corner.mine", mine); }
            paintNote(btn.closest(".note"));
          }
        });
    });
  }

  /* ------------------------------------------------------------ new note */

  // The server sends the class list (paper/tilt/off/dly/taped): recomputing
  // Mix64 in JS would be a second implementation that silently drifts.
  function flipLean(cls) {
    var first = $(".wall .note");
    if (!first) return cls;
    var want = first.classList.contains("lean-p") ? "lean-n" : "lean-p";
    return cls.replace(/\blean-[pn]\b/, want);
  }

  function noteEl(data) {
    function el(tag, cls, text) {
      var n = document.createElement(tag);
      if (cls) n.className = cls;
      if (text) n.textContent = text;
      return n;
    }

    var art = el("article", "note " + flipLean(data.cls || ""));
    art.setAttribute("data-hashid", data.hashid);

    var idp = el("p", "note-id");
    var link = el("a", null, "#" + data.hashid);
    link.href = "/p/" + data.hashid;
    idp.appendChild(link);
    art.appendChild(idp);

    art.appendChild(el("p", "note-body", data.body));
    if (data.nick) art.appendChild(el("p", "note-nick", data.nick));

    var foot = el("p", "note-foot");

    var like = el("button", "like");
    like.type = "button";
    like.setAttribute("data-hashid", data.hashid);
    like.setAttribute("aria-pressed", "false");
    like.setAttribute("aria-label", t("card.like", "like"));
    like.appendChild(heartIcon());
    like.appendChild(el("span", "n", "0"));
    foot.appendChild(like);

    var share = shareButton(data.hashid);
    if (share) foot.appendChild(share);

    foot.appendChild(el("span", "when", t("time.today", "today")));
    art.appendChild(foot);

    return art;
  }

  /* ------------------------------------------------------------ composer */

  function initComposer() {
    var form = $("#composer");
    if (!form) return;

    var open = $("#compose-open");
    var fields = $("#composer-fields");
    var body = $("#compose-body");
    var nick = $("#compose-nick");
    var counter = $("#compose-counter");
    var errBox = $("#compose-error");
    var submit = $("#compose-submit");
    var cancel = $("#compose-cancel");

    function setOpen(on) {
      form.setAttribute("data-open", on ? "true" : "false");
      if (open) {
        open.setAttribute("aria-expanded", on ? "true" : "false");
        open.hidden = on;
      }
      if (fields) fields.hidden = !on;
      if (on && body) body.focus();
    }

    function count() {
      if (!body || !counter) return;
      var n = Array.from(body.value).length;
      counter.textContent = n + " / " + MAX;
      counter.setAttribute("data-over", n > MAX ? "true" : "false");
    }

    if (open) open.addEventListener("click", function () { setOpen(true); });
    if (cancel) cancel.addEventListener("click", function () { setOpen(false); });
    if (body) body.addEventListener("input", count);
    count();

    // Remembered signature: prefill from the last submission.
    var savedNick = store("corner.nick");
    if (nick && savedNick) nick.value = savedNick;

    form.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var value = body ? body.value.trim() : "";
      if (!value) { if (body) body.focus(); return; }

      if (errBox) errBox.textContent = "";
      busy(submit, true);

      // Record the signature at submit time, before the request goes out:
      // body failures (too long / banned word) are the common case and the
      // nick was already typed, so it must survive regardless of the outcome.
      // Empty means "don't sign me" — forget the memory entirely.
      var nickValue = nick ? nick.value.trim() : "";
      store("corner.nick", nickValue || null);

      api("/api/post", {
        body: value,
        nick: nick ? nick.value : "",
        did: did(),
        lang: window.CORNER_LANG || "en"
      })
        .then(function (out) {
          mine.push(out.hashid);
          saveList("corner.mine", mine);

          var wall = $(".wall");
          if (!wall) { window.location.reload(); return; }

          var note = noteEl({ hashid: out.hashid, body: value, nick: nick ? nick.value.trim() : "", cls: out.cls });
          wall.insertBefore(note, wall.firstChild);
          paintNote(note);

          form.reset();
          if (nick && nickValue) nick.value = nickValue;
          count();
          setOpen(false);
          note.scrollIntoView({ block: "center", behavior: reducedMotion() ? "auto" : "smooth" });
        })
        .catch(function (e) {
          if (errBox) {
            if (e.code === "banned_text") errBox.textContent = t("compose.rejected", "That word is not welcome here.");
            else if (e.code === "too_large" || e.code === "bad_body") errBox.textContent = t("compose.too_long", "One sentence, 200 characters at most.");
            else errBox.textContent = t("compose.error", "Could not post. Try again?");
          }
          busy(submit, false);
        })
        .then(function () { busy(submit, false); });
    });
  }

  /* ------------------------------------------------------------ feedback */

  function initFeedback() {
    var form = $("#feedback-form");
    if (!form) return;

    var button = $('button[type="submit"]', form);
    var errBox = $(".form-error", form);
    var done = $("#feedback-done");

    form.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var body = form.elements.body.value.trim();
      if (!body) { form.elements.body.focus(); return; }

      errBox.textContent = "";
      busy(button, true);

      api("/api/feedback", { body: body, contact: form.elements.contact.value, did: did() })
        .then(function () {
          form.reset();
          form.hidden = true;
          if (done) done.hidden = false;
        })
        .catch(function () {
          errBox.textContent = t("feedback.error", "Could not send. Try again?");
          busy(button, false);
        });
    });
  }

  /* --------------------------------------------------------------- theme */

  var THEMES = ["auto", "light", "dark"];

  function currentTheme() {
    var attr = document.documentElement.getAttribute("data-theme");
    return (attr === "light" || attr === "dark") ? attr : "auto";
  }

  // Three 16px stroke icons, swapped by innerHTML on theme change — the old
  // Unicode glyphs (◐ ☀ ☾) rendered at 10x22px with platform-dependent width,
  // visibly smaller than the 16px SVG icons next to them.
  var THEME_GLYPH = {
    auto: '<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false"><circle cx="8" cy="8" r="5.6" fill="none" stroke="currentColor" stroke-width="1.6"/><path d="M8 2.4a5.6 5.6 0 0 1 0 11.2z" fill="currentColor"/></svg>',
    light: '<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true" focusable="false"><circle cx="8" cy="8" r="3.1"/><path d="M8 1.2v1.6M8 13.2v1.6M1.2 8h1.6M13.2 8h1.6M3.2 3.2l1.1 1.1M11.7 11.7l1.1 1.1M12.8 3.2l-1.1 1.1M4.3 11.7l-1.1 1.1"/></svg>',
    dark: '<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" aria-hidden="true" focusable="false"><path d="M13.4 9.6A5.8 5.8 0 0 1 6.4 2.6a5.8 5.8 0 1 0 7 7z"/></svg>'
  };

  function paintThemeButton(state) {
    var label = document.getElementById("theme-label");
    var glyph = document.getElementById("theme-glyph");
    var btn = document.getElementById("theme-toggle");
    if (label) {
      label.setAttribute("data-i18n", "theme." + state);
      label.textContent = t("theme." + state, state);
    }
    if (glyph) glyph.innerHTML = THEME_GLYPH[state] || THEME_GLYPH.auto;
    if (btn) {
      // No aria-label, no aria-pressed: the sr-only #theme-label text is the
      // single accessible name (跟随系统/浅色/深色) and this is a three-state
      // cycle, not a switch — aria-pressed previously reported pressed=true
      // for both light and dark, which was wrong semantics.
      btn.title = t("theme." + state, state);
    }
  }

  function applyTheme(state) {
    if (state === "auto") {
      document.documentElement.removeAttribute("data-theme");
      store("corner.theme", null);
    } else {
      document.documentElement.setAttribute("data-theme", state);
      store("corner.theme", state);
    }
    window.CORNER_THEME = state;
    paintThemeButton(state);
  }

  function initTheme() {
    paintThemeButton(currentTheme());
    var btn = document.getElementById("theme-toggle");
    if (!btn) return;
    btn.addEventListener("click", function () {
      applyTheme(THEMES[(THEMES.indexOf(currentTheme()) + 1) % THEMES.length]);
    });
  }

  /* ------------------------------------------------------------ language */

  function paintLangButton(lang) {
    var label = document.getElementById("lang-label");
    if (label) label.textContent = lang === "zh" ? "EN" : "中文";
  }

  function initLang() {
    paintLangButton(window.CORNER_LANG || "en");
    var btn = document.getElementById("lang-toggle");
    if (!btn) return;
    btn.addEventListener("click", function () {
      var next = (window.CORNER_LANG === "zh") ? "en" : "zh";
      if (window.CORNER_SET_LANG) window.CORNER_SET_LANG(next);
      else paintLangButton(next);
    });
  }

  /* ----------------------------------------------------------------- init */

  function init() {
    did();
    paintAll();
    initTheme();
    initLang();
    initComposer();
    initFeedback();

    // Like/delete ride one document-level delegation. It used to bind to the
    // .wall container only — which is why likes worked on home and /history
    // but were dead on /p/{hashid}: the permalink renders its single card
    // inside .single, so the button existed and yet no listener ever fired.
    // document level covers every page that can show a note.
    document.addEventListener("click", function (ev) {
      var t = ev.target;
      if (!t || !t.closest) return;
      var like = t.closest(".like");
      if (like) { toggleLike(like); return; }
      var del = t.closest(".del");
      if (del) { removeCard(del); }
    });

    // The drop animation is once per session: remember that we have seen it.
    try { sessionStorage.setItem("corner.seen", "1"); } catch (e) {}
  }

  document.addEventListener("animationend", function (ev) {
    if (ev.target && ev.target.classList) ev.target.classList.remove("is-twitching");
  });

  document.addEventListener("corner:lang", function () {
    $$(".note").forEach(function (note) {
      paintNote(note);
      var del = $(".del", note);
      if (!del) return;
      del.setAttribute("aria-label", t("card.delete_aria", "delete this sentence"));
    });
    paintThemeButton(currentTheme());
    paintLangButton(window.CORNER_LANG || "en");
  });

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
