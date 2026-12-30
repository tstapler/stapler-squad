/* Builds the doc header and identical desktop/phone chrome around each item's <template>s.
   Template attributes and placeholders are documented in ../README.md. Classic script: works from file://. */
(function () {
  var NAV = [["Work",["Sessions","Backlog","Up Next","Review Queue","Notifications","Owner Inbox","Artifacts","Import"]],
    ["Settings & Tools",["Settings","Logs","Errors","Help","Files","Feature Flags"]],
    ["Insights",["Insights","History"]],["Automation",["Workflows","Rules"]]];
  var TABS = ["Terminal","Diff","VCS","Files","Logs","Info","Browser","Artifacts","Summary"];
  var SESSION = "checkout-retry-backoff";

  var TERM = '<div class="term"><div><span class="u">❯ make the payment retry use exponential backoff</span>\n● Reading internal/payments/retry.go\n● Update(internal/payments/retry.go)\n  <span class="m">⎿ </span><span class="g">+ delay := base &lt;&lt; attempt</span>\n  <span class="m">⎿ </span><span class="r">- delay := base</span>\n● Bash(go test ./internal/payments/...)\n  <span class="m">⎿ ok   acme/shopfront/internal/payments  2.1s</span>\n● Now adding jitter and a cap so retries do not line up.\n\n<span class="y">✻ Working… (1m 12s · esc to interrupt)</span></div></div>';
  var CHAT = '<div class="bubble user">Make the payment retry use exponential backoff.</div><div class="tool">▸ Read retry.go</div><div class="tool">▸ Edit retry.go +14 −3</div><div class="tool">▸ Bash go test ./internal/payments ✓</div><div class="bubble">Backoff now doubles from 200 ms. I am adding jitter and a 30 s cap so retries do not line up.</div>';

  function el(cls, html, tag) { var e = document.createElement(tag || "div"); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; }
  function sessionList() {
    function row(n, sub, dot, sel) { return '<div class="srow' + (sel ? " sel" : "") + '"><span class="dot ' + dot + '"></span><div><b>' + n + '</b><small>' + sub + '</small></div></div>'; }
    return '<div class="pane list"><div class="panehead">⠿ Sessions</div><div class="listtitle">Sessions (6) <span class="btn primary sm">+</span></div><div class="search">Search sessions…</div>' +
      '<div class="cat">⌄ Pinned (2)</div>' + row(SESSION, "~/code/acme/shopfront", "", true) + row("docs-search-index", "~/code/acme/handbook", "idle") +
      '<div class="cat">⌄ Backlog (2)</div>' + row("backlog/billing-webhook-tests", '<span class="badge warn">Needs approval</span>', "paused") + row("backlog/image-resize-queue", '<span class="badge ok">✓ Done</span> PR #142', "") +
      '<div class="cat">⌄ Uncategorized (2)</div>' + row("mobile-onboarding", "Waiting for 2 tasks", "") + row("infra-lint-cleanup", "Rate limited", "err") + "</div>";
  }
  function drawer(active) {
    var h = "";
    NAV.forEach(function (g) {
      h += '<div class="navsec">' + g[0] + "</div>";
      g[1].forEach(function (n) {
        var c = n === "Review Queue" ? '<span class="count badge solid">2</span>' : n === "Notifications" ? '<span class="count badge solid">5</span>' : "";
        h += '<div class="navitem' + (n === active ? " active" : "") + '"><span class="ico"></span>' + n + c + "</div>";
      });
    });
    return el("drawer", h);
  }
  function tabs(active, hasChat, phone) {
    var t = TABS.slice();
    if (hasChat) t.splice(1, 0, "Chat");
    if (phone) t = t.slice(0, hasChat ? 6 : 5);
    return '<div class="tabs">' + t.map(function (n) {
      var on = n.toLowerCase() === active;
      return '<span class="tab' + (on ? " on" : "") + (n === "Chat" ? " new" : "") + '">' + n + "</span>";
    }).join("") + "</div>";
  }
  function fill(tpl) {
    var f = tpl.content.cloneNode(true);
    f.querySelectorAll("x-term").forEach(function (x) { var d = el("", TERM); x.replaceWith(d.firstChild); });
    f.querySelectorAll("x-chat").forEach(function (x) {
      var d = el("chat", (x.hasAttribute("data-empty") ? "" : CHAT) + x.innerHTML); x.replaceWith(d);
    });
    var overlays = Array.prototype.slice.call(f.querySelectorAll("[data-overlay]"));
    overlays.forEach(function (o) { o.remove(); });
    return { content: f, overlays: overlays };
  }
  function desktop(tpl) {
    var o = tpl.dataset, view = o.view || "session", tab = o.tab || "terminal", p = fill(tpl);
    var frame = el("frame desktop");
    frame.appendChild(drawer(o.nav || "Sessions"));
    var main = el("main", '<div class="wsbar"><span class="ws">Workspace 1</span><span class="ws on">Workspace 2</span></div>');
    var body = el("body");
    if (view === "session") {
      var panes = el("panes", sessionList());
      var s = el("pane session", '<div class="panehead">⠿ ' + SESSION + '<span class="grow"></span>' + (o.head || "") + "⋯ ⧉ ×</div>" + tabs(tab, tab === "chat" || o.chat != null, false) +
        (tab === "terminal" ? '<div class="termbar">● Connected <span class="grow"></span> ⌨ &nbsp; ↔ Redraw</div>' : ""));
      body.appendChild(p.content);
      s.appendChild(body); panes.appendChild(s); main.appendChild(panes);
    } else {
      main.innerHTML = "";
      if (o.title) main.appendChild(el("panehead", '<h2 class="h">' + o.title + "</h2>"));
      body.appendChild(p.content); main.appendChild(body);
    }
    frame.appendChild(main);
    p.overlays.forEach(function (x) { frame.appendChild(x); });
    return frame;
  }
  function bnav(active) {
    return el("bnav", ["Sessions","Backlog","Up Next","Review","Alerts","New","More"].map(function (n) {
      return '<span class="' + (n === active ? "on" : "") + '"><i class="ico"></i>' + n + "</span>";
    }).join(""));
  }
  function phone(tpl) {
    var o = tpl.dataset, view = o.view || "session", tab = o.tab || "terminal", p = fill(tpl);
    var frame = el("frame phone");
    if (view === "lock") {
      var lock = el("lock", '<div style="display:flex;justify-content:space-between;font-size:11px"><span></span><span>▮▮▮ 82%</span></div><div class="clock">9:41</div>');
      lock.appendChild(p.content); frame.appendChild(lock);
    } else {
      frame.appendChild(el("statusbar", "<span>9:41</span><span>▮▮▮ 82%</span>"));
      var body = el("body");
      if (view === "session") {
        frame.appendChild(el("phead", '<span class="btn sm ghost">←</span><span class="dot"></span><span class="grow">' + SESSION + "</span>" + (o.head || "") + "<span>⋯</span>"));
        frame.appendChild(el("", tabs(tab, tab === "chat" || o.chat != null, true)).firstChild);
      } else if (view === "page") {
        frame.appendChild(el("phead", '<span class="grow">' + (o.title || "") + "</span>" + (o.head || "")));
      }
      body.appendChild(p.content); frame.appendChild(body);
      if (view === "session" && tab === "terminal" && o.keys !== "false") frame.appendChild(el("mkeys", ["Esc","Tab","^C","←","↑","↓","→","⏎"].map(function (k) { return "<span>" + k + "</span>"; }).join("")));
      if (view !== "bare" && o.bnav !== "false") frame.appendChild(bnav(o.nav || "Sessions"));
    }
    p.overlays.forEach(function (x) { frame.appendChild(x); });
    return frame;
  }
  var VERDICT = { add: "ok", maybe: "warn", no: "err" };
  window.SSQ_VERDICT = VERDICT;
  if (/[?&]theme=clean/.test(location.search)) document.documentElement.classList.add("theme-clean");

  window.SSQ_render = function () {
    var id = document.body.dataset.id, items = window.SSQ_ITEMS || [];
    var it = items.filter(function (i) { return i.id === id; })[0] || { id: id, title: document.title, verdict: "?", value: "", journeys: "", category: "", effort: "" };
    var built = items.filter(function (i) { return i.done; }), at = built.indexOf(it);
    function link(i, label) { return i ? '<a href="' + i.id + '.html">' + label + " " + i.id + "</a>" : ""; }
    var doc = el("doc");
    doc.innerHTML = '<div class="meta"><a href="../index.html">← Gallery</a> ' + (at > -1 ? link(built[at - 1], "‹") + " " + link(built[at + 1], "›") : "") +
      '<span class="grow"></span><label><input type="checkbox" id="marks" checked> outline what is new</label></div>' +
      "<h1>" + it.id + " · " + it.title + "</h1>" +
      '<div class="meta"><span class="badge ' + (VERDICT[it.verdict] || "") + '">verdict: ' + it.verdict + '</span><span class="badge">effort ' + it.effort + "</span><span>" + it.category + "</span></div>" +
      '<p class="value"><b>Value:</b> ' + it.value + '</p><p class="journeys"><b>Source journeys:</b> ' + it.journeys + "</p>";
    var where = document.querySelector("[data-where]");
    if (where) { var w = el("where", "<b>Where it lives:</b> " + where.innerHTML); doc.appendChild(w); where.remove(); }
    var stage = el("stage");
    var figs = [["Desktop", "template[data-desktop]", desktop], ["Phone", "template[data-phone]", phone]];
    figs.forEach(function (f) {
      var t = document.querySelector(f[1]); if (!t) return;
      var fig = el("", "<figcaption>" + f[0] + "</figcaption>", "figure"); fig.appendChild(f[2](t)); stage.appendChild(fig);
    });
    doc.appendChild(stage);
    document.body.appendChild(doc);
    function fit() { stage.style.zoom = 1; var avail = doc.clientWidth - 48; stage.style.zoom = Math.min(1, avail / stage.scrollWidth); }
    fit(); window.addEventListener("resize", fit);
    doc.querySelector("#marks").addEventListener("change", function (e) { document.body.classList.toggle("no-marks", !e.target.checked); });
  };
})();
