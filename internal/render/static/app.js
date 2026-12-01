/* corner — client-side glue. No framework, no build step, no cookies.

   Everything here is an enhancement: with JS off the site still reads, and only
   the write controls do nothing. Nothing is sent anywhere except a same-origin
   fetch from an explicit user action. */
(function () {
  "use strict";

  var MAX = 200;

  /* ------------------------------------------------------------ helpers */

  function $(sel, root) { return (root || document).querySelector(sel); }
  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }

  // Translation comes from the inline i18n pass; the English default is the
  // fallback so this file works on its own.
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

  // The device id: random, generated once, meaningless anywhere else. It is the
  // only identifier the server ever sees, and only on writes.
  function did() {
    var d = store("corner.did");
    if (d && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(d)) return d;
    d = (window.crypto && crypto.randomUUID) ? crypto.randomUUID() : fallbackUUID();
    store("corner.did", d);
    return d;
  }

  function fallbackUUID() {
    var b = new Uint8Array(16);
    (window.crypto || {}).getRandomValues ? crypto.getRandomValues(b) : b.forEach(function (_, i) { b[i] = Math.floor(Math.random() * 256); });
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

  /* ------------------------------------------------------ toast + confirm */

  var toastTimer;

  // One visible place for "that did not work", with the reason the user can act
  // on. Silent failures were the bug: .catch() used to only un-busy the button.
  function toast(message) {
    var el = document.getElementById("toast");
    if (!el) return;
    el.textContent = message;
    el.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { el.hidden = true; }, 4200);
  }

  function errorText(code) {
    if (code === "not_owner") return t("error.not_yours", "That one belongs to another browser.");
    if (code === "not_found") return t("error.gone", "That sentence is already gone.");
    if (code === "http_500" || code === "internal") return t("error.server", "Something broke on my side. Try again?");
    if (code === "banned_text") return t("compose.rejected", "That word is not welcome here.");
    return t("error.network", "No connection. Nothing was lost.");
  }

  // A native <dialog> gives us the focus trap, Esc-to-cancel and the backdrop
  // for free. Browsers without it fall back to the platform confirm, which is
  // ugly but never lies.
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

  // The markup ships no delete control at all: it cannot be shown by accident,
  // whichever way the CSS cascade resolves (the old bug).
  function deleteButton(hashid) {
    var tpl = document.getElementById("tpl-del");
    if (!tpl) return null;
    var node = tpl.content.firstElementChild.cloneNode(true);
    node.setAttribute("data-hashid", hashid);
    node.setAttribute("aria-label", t("card.delete_aria", "delete"));
    var label = node.querySelector("span");
    if (label) {
      label.setAttribute("data-i18n", "card.delete");
      label.textContent = t("card.delete", "delete");
    }
    return node;
  }

  function paintCard(card) {
    var hashid = card.getAttribute("data-hashid");

    var like = $(".like", card);
    if (like) like.setAttribute("aria-pressed", liked.indexOf(hashid) >= 0 ? "true" : "false");

    var del = $(".del", card);
    if (mine.indexOf(hashid) >= 0) {
      if (!del) {
        var meta = $(".meta", card);
        if (meta) {
          var fresh = deleteButton(hashid);
          if (fresh) meta.appendChild(fresh);
        }
      }
    } else if (del) {
      del.remove();
    }
  }

  function paintAll() {
    $$(".card").forEach(paintCard);
  }

  // The count is always rendered: a fresh post that stays at 0 while you press
  // the heart reads as "nothing happened".
  function setCount(like, n) {
    var num = $(".n", like);
    if (num) num.textContent = String(n);
  }

  function toggleLike(like) {
    var hashid = like.getAttribute("data-hashid");
    var on = like.getAttribute("aria-pressed") !== "true";
    var num = $(".n", like);
    var before = parseInt(num ? num.textContent : "0", 10) || 0;

    // Optimistic: paint first, correct from the server afterwards.
    like.setAttribute("aria-pressed", on ? "true" : "false");
    setCount(like, Math.max(0, before + (on ? 1 : -1)));
    markLiked(hashid, on);
    busy(like, true);

    api(on ? "/api/like" : "/api/unlike", { hashid: hashid, did: did() })
      .then(function (body) {
        if (typeof body.likes === "number") setCount(like, body.likes);
      })
      .catch(function (e) {
        // Revert: the server is the truth.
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
          var card = btn.closest(".card");
          if (card) card.parentNode.removeChild(card);

          var i = mine.indexOf(hashid);
          if (i >= 0) { mine.splice(i, 1); saveList("corner.mine", mine); }

          // The wall is empty now, but the empty state is server-rendered.
          if (!$$(".card").length) window.location.reload();
        })
        .catch(function (e) {
          busy(btn, false);
          toast(errorText(e.code));
          // A 403 means our own bookkeeping is wrong, not the user's click:
          // drop the stale hashid so the button disappears.
          if (e.code === "not_owner" || e.code === "not_found") {
            var j = mine.indexOf(hashid);
            if (j >= 0) { mine.splice(j, 1); saveList("corner.mine", mine); }
            paintCard(btn.closest(".card"));
          }
        });
    });
  }

  /* ------------------------------------------------------------ composer */

  // Same sprite the server renders, so a JS-built card and an SSR card are
  // visually identical (and the outline/solid switch lives in one place).
  function heartIcon() {
    var NS = "http://www.w3.org/2000/svg";
    var svg = document.createElementNS(NS, "svg");
    svg.setAttribute("class", "heart");
    svg.setAttribute("viewBox", "0 0 16 16");
    svg.setAttribute("width", "13");
    svg.setAttribute("height", "13");
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("focusable", "false");
    var use = document.createElementNS(NS, "use");
    use.setAttribute("href", "#i-heart");
    svg.appendChild(use);
    return svg;
  }

  function cardEl(data) {
    function el(tag, cls, text) {
      var n = document.createElement(tag);
      if (cls) n.className = cls;
      if (text) n.textContent = text;
      return n;
    }

    var art = el("article", "card p-1-1 g-1 is-new");
    art.setAttribute("data-hashid", data.hashid);
    art.appendChild(el("p", "body", data.body));
    if (data.nick) art.appendChild(el("p", "nick", "— " + data.nick));

    var meta = el("p", "meta");

    var like = el("button", "like");
    like.type = "button";
    like.setAttribute("data-hashid", data.hashid);
    like.setAttribute("aria-pressed", "false");
    like.setAttribute("aria-label", t("card.like", "like"));
    like.appendChild(heartIcon());
    like.appendChild(el("span", "n", "0"));
    meta.appendChild(like);

    var id = el("span", "id");
    var link = el("a", null, data.hashid);
    link.href = "/p/" + data.hashid;
    id.appendChild(link);
    meta.appendChild(id);

    meta.appendChild(el("span", "when", t("time.today", "today")));

    var del = el("button", "del");
    del.type = "button";
    del.hidden = false;
    del.setAttribute("data-hashid", data.hashid);
    del.setAttribute("aria-label", t("card.delete_aria", "delete"));
    del.appendChild(el("span", null, t("card.delete", "delete")));
    meta.appendChild(del);

    art.appendChild(meta);
    return art;
  }

  function initComposer() {
    var open = $("#compose-open");
    var form = $("#composer");
    if (!open || !form) return;

    var body = $("#compose-body", form);
    var nick = $('input[name="nick"]', form);
    var counter = $("#compose-counter");
    var errBox = $("#compose-error");
    var submit = $("#compose-submit");
    var cancel = $("#compose-cancel");

    // Progressive enhancement: the markup ships disabled, because without JS
    // this button would be a dead control.
    open.disabled = false;
    open.removeAttribute("aria-disabled");

    function setOpen(on) {
      form.hidden = !on;
      open.setAttribute("aria-expanded", on ? "true" : "false");
      if (on) {
        form.setAttribute("data-open", "true");
        body.focus();
      } else {
        form.removeAttribute("data-open");
      }
    }

    function count() {
      var n = Array.from(body.value).length;
      counter.textContent = n + " / " + MAX;
      counter.setAttribute("data-over", n > MAX ? "true" : "false");
    }

    open.addEventListener("click", function () {
      setOpen(form.hidden);
    });
    if (cancel) cancel.addEventListener("click", function () { setOpen(false); });
    body.addEventListener("input", count);
    count();

    form.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var value = body.value.trim();
      if (!value) { body.focus(); return; }

      errBox.textContent = "";
      busy(submit, true);

      api("/api/post", { body: value, nick: nick ? nick.value : "", did: did(), lang: window.CORNER_LANG || "en" })
        .then(function (out) {
          mine.push(out.hashid);
          saveList("corner.mine", mine);

          var list = $(".cards");
          if (!list) {
            window.location.reload();
            return;
          }
          var card = cardEl({
            hashid: out.hashid,
            body: value,
            nick: nick ? nick.value.trim() : ""
          });
          list.insertBefore(card, list.firstChild);
          paintCard(card);
          staggerColumns();

          form.reset();
          count();
          setOpen(false);
          var reduce = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
          card.scrollIntoView({ block: "center", behavior: reduce ? "auto" : "smooth" });
        })
        .catch(function (e) {
          if (e.code === "banned_text") errBox.textContent = t("compose.rejected", "That word is not welcome here.");
          else if (e.code === "too_large" || e.code === "bad_body") errBox.textContent = t("compose.too_long", "One sentence, 200 characters at most.");
          else errBox.textContent = t("compose.error", "Could not post. Try again?");
          busy(submit, false);
        })
        .then(function () {
          // On success the button was replaced in the DOM; restoring is harmless.
          busy(submit, false);
        });
    });
  }

  /* --------------------------------------------------------------- theme */

  var THEMES = ["auto", "light", "dark"];

  // The <html data-theme> attribute is the truth: the boot script in <head>
  // already set it from localStorage before the first paint (DESIGN §10.2).
  function currentTheme() {
    var attr = document.documentElement.getAttribute("data-theme");
    return (attr === "light" || attr === "dark") ? attr : "auto";
  }

  var THEME_GLYPH = { auto: "◐", light: "☀", dark: "☾" };

  function paintThemeButton(state) {
    var label = document.getElementById("theme-label");
    var glyph = document.getElementById("theme-glyph");
    var btn = document.getElementById("theme-toggle");
    if (label) {
      label.setAttribute("data-i18n", "theme." + state);
      label.textContent = t("theme." + state, state);
    }
    if (glyph) glyph.textContent = THEME_GLYPH[state] || THEME_GLYPH.auto;
    if (btn) {
      btn.setAttribute("aria-pressed", state === "auto" ? "false" : "true");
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
      var next = THEMES[(THEMES.indexOf(currentTheme()) + 1) % THEMES.length];
      applyTheme(next);
    });
  }

  /* ------------------------------------------------------------ language */

  // The label names the *other* language, so it is deliberately not translated:
  // a translated "switch to 中文" would be a loop.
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

  /* --------------------------------------------------------- wall stagger */

  // The wall is one list laid out in CSS columns, so the browser decides where
  // the columns start. Marking the first card of columns 2 and 3 lets CSS push
  // them down, which is the difference between "masonry" and "a grid".
  function staggerColumns() {
    var cards = $$(".cards .card");
    if (!cards.length) return;

    cards.forEach(function (c) { c.classList.remove("col-b", "col-c"); });

    var seen = [];
    cards.forEach(function (c) {
      // Rounding: subpixel column offsets must not look like a new column.
      var x = Math.round(c.getBoundingClientRect().left / 2) * 2;
      if (seen.indexOf(x) !== -1) return;
      seen.push(x);
      if (seen.length === 2) c.classList.add("col-b");
      if (seen.length === 3) c.classList.add("col-c");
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

      api("/api/feedback", {
        body: body,
        contact: form.elements.contact.value,
        did: did()
      })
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

  /* ----------------------------------------------------------------- init */

  function init() {
    did();
    paintAll();

    $$(".cards").forEach(function (list) {
      list.addEventListener("click", function (ev) {
        var like = ev.target.closest(".like");
        if (like) { toggleLike(like); return; }
        var del = ev.target.closest(".del");
        if (del) { removeCard(del); }
      });
    });

    initTheme();
    initLang();
    remarkColumns();
    initComposer();
    initFeedback();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }

  /* The i18n pass re-runs on language change; repaint dynamic labels. */
  // The column split depends on the viewport and on final text metrics, so it is
  // measured again after load and on resize (debounced), not just at init.
  function remarkColumns() {
    if (window.requestAnimationFrame) requestAnimationFrame(staggerColumns);
    else staggerColumns();
  }

  window.addEventListener("load", remarkColumns);

  var staggerTimer;
  window.addEventListener("resize", function () {
    clearTimeout(staggerTimer);
    staggerTimer = setTimeout(remarkColumns, 120);
  });

  document.addEventListener("corner:lang", function () {
    $$(".card").forEach(function (card) {
      paintCard(card);
      var del = $(".del", card);
      if (!del) return;
      del.setAttribute("aria-label", t("card.delete_aria", "delete"));
      var label = $("span", del);
      if (label) label.textContent = t("card.delete", "delete");
    });
    paintThemeButton(currentTheme());
    paintLangButton(window.CORNER_LANG || "en");
  });
})();
