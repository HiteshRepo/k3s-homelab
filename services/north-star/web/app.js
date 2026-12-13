// North Star page: one tab per pillar, rendered from GET /api/plans. A pillar's main plan gets
// the full layout; side bets (Role other than "Main bet", e.g. a slow cook) get a compact card.
// All plan text is set with textContent (plans are files people edit; never treat them as markup).
(function () {
  "use strict";
  const NEXT_COUNT = 5;
  const REFRESH_MS = 5 * 60 * 1000;
  const KEY_STORE = "north-star-api-key";
  const NAMES = { company: "Company", career: "Career", health: "Health", family: "Family", youtube: "YouTube", trading: "Trading" };
  const OVERVIEW = "overview";
  const VISION = "vision"; // the first tab and the default: the board you read every morning
  const $ = (id) => document.getElementById(id);
  const view = $("view"), tabs = $("tabs"), status = $("status");
  let plans = [];
  let active = (location.hash || "").slice(1) || VISION;

  // The API key lives only in this browser. Storage can be blocked (private mode), so fall back to memory.
  let memKey = "";
  function getKey() { try { return localStorage.getItem(KEY_STORE) || memKey; } catch (_) { return memKey; } }
  function setKey(k) { memKey = k; try { k ? localStorage.setItem(KEY_STORE, k) : localStorage.removeItem(KEY_STORE); } catch (_) { /* memory only */ } }

  // fetch with the key; on 401 forget it, ask again and resolve to null.
  async function api(path, opts) {
    const o = Object.assign({}, opts);
    o.headers = Object.assign({}, o.headers, { Authorization: "Bearer " + getKey() });
    const res = await fetch(path, o);
    if (res.status === 401) { setKey(""); askForKey("That key didn't work. Check it and try again."); return null; }
    return res;
  }

  function el(tag, cls, ...kids) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    kids.flat().forEach((k) => k != null && k !== false && e.append(k instanceof Node ? k : String(k)));
    return e;
  }
  // `code` in plan text → <code> nodes; everything stays textContent, never HTML.
  const rich = (text) => String(text).split("`").map((part, i) => (i % 2 ? el("code", null, part) : part)).filter((x) => x !== "");
  const fmtDate = (iso) => new Date(iso + "T00:00:00").toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric" });
  const nameOf = (pillar) => NAMES[pillar] || pillar.charAt(0).toUpperCase() + pillar.slice(1);
  const SIDE_STEPS = 2;
  const pillarIds = () => [...new Set(plans.map((p) => p.pillar))];
  const mainOf = (pillar) => plans.find((p) => p.pillar === pillar && !p.side) || plans.find((p) => p.pillar === pillar);
  const sidesOf = (pillar, main) => plans.filter((p) => p.pillar === pillar && p !== main);

  function timeLeft(days) {
    if (days < 0) return `${-days} day${days === -1 ? "" : "s"} overdue`;
    if (days === 0) return "due today";
    if (days > 730) return `${Math.round(days / 365)} yrs left`;
    if (days > 60) return `${Math.round(days / 30)} months left`;
    return `${days} day${days === 1 ? "" : "s"} left`;
  }
  function bar(share) {
    const i = el("i");
    i.style.width = Math.round(Math.max(0, Math.min(1, share)) * 100) + "%";
    return el("div", "bar", i);
  }
  function duePill(due) {
    if (!due) return null;
    const tone = due.daysLeft < 0 ? "bad" : due.daysLeft <= 7 ? "warn" : "acc";
    return el("span", "pill " + tone, `by ${due.label} · ${timeLeft(due.daysLeft)}${due.placeholder ? " · placeholder" : ""}`);
  }

  // ---------- 1. goal ----------
  // withSides: the pillar also has side bets, so name this plan and its cadence.
  function goalCard(p, withSides) {
    const share = p.progress.total ? p.progress.reached / p.progress.total : 0;
    const who = withSides ? [p.name, p.role, p.cadence].filter(Boolean).join(" · ") : "";
    return el("section", "card goal",
      el("div", "spread", el("div", "lbl", "Goal"), who ? el("span", "small muted", who) : null),
      el("div", "spread", el("h2", null, p.goal || nameOf(p.pillar)), p.deadline ? duePill(p.deadline) : el("span", "pill mute", "no deadline")),
      bar(share),
      el("p", "small muted", `${p.progress.reached} of ${p.progress.total} milestones reached`));
  }

  // ---------- 2. milestones (road.js) ----------
  const road = window.NorthStarRoad({ el, fmtDate, timeLeft });

  // ---------- 3. now ----------
  function stepItem(s, isNext) {
    const logDone = el("button", "link", "log done");
    logDone.type = "button";
    logDone.title = "Write a note that this step is done";
    logDone.addEventListener("click", () => quick.prefill(s.title, active));
    return el("li", isNext ? "next" : "",
      el("span", "dot", isNext ? "→" : "○"),
      el("span", "t", rich(s.title)),
      isNext ? el("span", "pill acc", "next") : null,
      logDone);
  }
  function doneList(done) {
    if (!done.length) return null;
    return el("details", "done",
      el("summary", null, `Done (${done.length})`),
      el("ol", "steps", done.map((s) => el("li", null,
        el("span", "dot", "✓"), el("span", "t", rich(s.title)),
        el("span", "ev", [s.date ? fmtDate(s.date) : "", s.source || ""].filter(Boolean).join(" · "))))));
  }
  // Inbox items: ideas tracked for later, not planned under a milestone yet. Folded by default.
  function laterList(p) {
    const items = (p.inbox || []).filter((s) => !s.done);
    if (!items.length) return null;
    return el("details", "later",
      el("summary", null, `Later (${items.length})`),
      el("p", "small muted", "Ideas tracked for later. Ask Claude to move one under a milestone when it's time."),
      el("ol", "steps", items.map((s) => el("li", null, el("span", "dot", "◇"), el("span", "t", rich(s.title))))));
  }
  function replanCue(r) {
    if (r.level === "ok") return null;
    const nothing = r.total === 0;
    const title = r.level === "low"
      ? `${Math.round(r.share * 100)}% of steps done: time to plan the next set`
      : nothing ? "Nothing planned for this milestone yet" : "All steps done: plan the next set";
    return el("div", "cue " + r.level,
      el("strong", null, title),
      nothing ? null : bar(r.share),
      el("span", "small", nothing
        ? "Ask Claude to plan the next steps."
        : "Ask Claude to replan. You approve the proposed steps in chat."));
  }
  function nowCard(p) {
    const m = p.milestones.find((x) => x.id === p.current);
    if (!m) return el("section", "card", el("div", "lbl", "Where we are now"), el("p", "empty", "Every milestone is reached."));
    const open = m.steps.filter((s) => !s.done), done = m.steps.filter((s) => s.done);
    const shown = open.slice(0, NEXT_COUNT);
    return el("section", "card",
      el("div", "spread", el("div", "lbl", "Where we are now"), el("span", "small muted", `${done.length} of ${m.steps.length} steps done`)),
      el("div", "spread", el("h3", null, m.title), duePill(m.due)),
      shown.length ? el("ol", "steps", shown.map((s, i) => stepItem(s, i === 0))) : null,
      open.length > shown.length ? el("p", "small muted", `+${open.length - shown.length} more planned`) : null,
      doneList(done),
      laterList(p),
      replanCue(p.replan));
  }

  // ---------- 3b. side bets ----------
  function sideCard(p) {
    const m = p.milestones.find((x) => x.id === p.current);
    const open = m ? m.steps.filter((s) => !s.done) : [];
    const done = m ? m.steps.filter((s) => s.done) : [];
    const shown = open.slice(0, SIDE_STEPS), rest = open.slice(SIDE_STEPS);
    return el("section", "card side",
      el("div", "spread",
        el("div", "side-head", el("h3", null, p.name), p.role ? el("span", "pill mute", p.role) : null),
        p.cadence ? el("span", "pill acc", p.cadence) : null),
      p.goal ? el("p", "small muted", p.goal + (p.deadline ? " · by " + p.deadline.label : "")) : null,
      road.strip(p),
      m ? el("div", "spread", el("strong", "side-now", m.title), duePill(m.due)) : el("p", "empty", "Every milestone is reached."),
      shown.length ? el("ol", "steps", shown.map((s, i) => stepItem(s, i === 0))) : null,
      rest.length || done.length ? el("details", "more",
        el("summary", null, [rest.length ? `${rest.length} more planned` : "", done.length ? `${done.length} done` : ""].filter(Boolean).join(" · ")),
        rest.length ? el("ol", "steps", rest.map((s) => stepItem(s, false))) : null,
        doneList(done)) : null,
      laterList(p),
      replanCue(p.replan));
  }

  // ---------- shell ----------
  function renderTabs() {
    tabs.replaceChildren(...[VISION, OVERVIEW, ...pillarIds()].map((id) => {
      const b = el("button", null, id === VISION ? "Vision" : id === OVERVIEW ? "Overview" : nameOf(id));
      b.type = "button";
      b.setAttribute("role", "tab");
      b.setAttribute("aria-selected", String(id === active));
      b.addEventListener("click", () => select(id));
      return b;
    }));
  }
  function render() {
    renderTabs();
    if (active === VISION) { view.replaceChildren(...vision.build()); return; }
    if (active === OVERVIEW) {
      view.replaceChildren(...(plans.length ? overview.cards(plans) : [el("p", "empty", "No plans found yet. Run /north-star-push on your Mac to copy them into the vault.")]), quick.card(), quick.notesCard());
      return;
    }
    const p = mainOf(active);
    if (!p) { view.replaceChildren(el("p", "empty", "No plans found yet. Run /north-star-push on your Mac to copy them into the vault.")); return; }
    const sides = sidesOf(active, p);
    view.replaceChildren(goalCard(p, sides.length > 0), road.card(p), nowCard(p), ...sides.map(sideCard), quick.card(), quick.notesCard());
  }
  function select(pillar) {
    active = pillar;
    try { history.replaceState(null, "", "#" + pillar); } catch (_) { /* hash is optional */ }
    render();
    window.scrollTo(0, 0);
    if (pillar === VISION) refreshVision();
  }
  const refreshVision = () => vision.refresh(() => { if (active === VISION) render(); });

  // ---------- api key ----------
  function keyForm(message) {
    const input = el("input");
    // Plain text field, not "password": stops the browser's password manager filling in or saving another value.
    input.type = "text";
    input.autocomplete = "off";
    input.spellcheck = false;
    input.className = "secret";
    input.setAttribute("autocapitalize", "off");
    input.setAttribute("data-1p-ignore", "");
    input.setAttribute("data-lpignore", "true");
    input.placeholder = "API key";
    input.setAttribute("aria-label", "API key");
    const submit = el("button", null, "Unlock");
    submit.type = "submit";
    const form = el("form", "card key",
      el("div", "lbl", "API key needed"),
      el("p", "small muted", "Paste the key from make north-star-secret. It's kept in this browser only."),
      el("div", "row", input, submit),
      message ? el("p", "small err", message) : null);
    form.addEventListener("submit", (e) => {
      e.preventDefault();
      // Drop spaces, line breaks and invisible characters picked up while copying.
      const k = input.value.replace(/[\s\u200B-\u200D\u2060\uFEFF"'`]/g, "");
      if (!k) { input.focus(); return; }
      if (!/^[0-9a-f]{64}$/i.test(k)) {
        form.querySelector(".err")?.remove();
        form.append(el("p", "small err", `That doesn't look like the key: got ${k.length} characters, expected 64 letters a–f and digits.`));
        input.focus();
        return;
      }
      setKey(k);
      load();
    });
    return form;
  }
  function askForKey(message) {
    plans = [];
    tabs.replaceChildren();
    view.replaceChildren(keyForm(message));
    status.textContent = "";
    status.classList.remove("err");
    forget.hidden = true;
    const input = view.querySelector("input");
    if (input) input.focus();
  }

  async function load() {
    const key = getKey();
    if (!key) { askForKey(""); return; }
    try {
      const res = await api("api/plans", { cache: "no-store" });
      if (!res) return;
      forget.hidden = false;
      const body = await res.json();
      if (!res.ok || !body.success) throw new Error(body.error || "HTTP " + res.status);
      plans = body.data || [];
      if (active !== OVERVIEW && active !== VISION && !plans.some((p) => p.pillar === active)) active = OVERVIEW;
      render();
      refreshVision();
      quick.loadNotes();
      const skipped = (body.skipped || []).length ? ` · couldn't read ${body.skipped.join(", ")}` : "";
      status.textContent = "Updated " + new Date().toLocaleTimeString("en-IN", { hour: "2-digit", minute: "2-digit" }) + skipped;
      status.classList.toggle("err", !!skipped);
    } catch (e) {
      status.textContent = "Couldn't load your plans. Check that the north-star service can read the vault.";
      status.classList.add("err");
      if (!plans.length) view.replaceChildren(el("p", "empty", "Your plans aren't available right now."));
    }
  }

  const overview = window.NorthStarOverview.create({ el, rich, nameOf, timeLeft, select });
  const vision = window.NorthStarVision.create({ el, api });
  const quick = window.NorthStarQuickLog({
    el, api, nameOf,
    pillars: () => pillarIds().map((id) => ({ id, name: nameOf(id) })),
    activePillar: () => (active === OVERVIEW ? "" : active),
  });
  const forget = $("forget");
  forget.addEventListener("click", () => { setKey(""); askForKey(""); });
  $("refresh").addEventListener("click", load);
  window.addEventListener("hashchange", () => { const h = location.hash.slice(1); if (h && h !== active) select(h); });
  setInterval(() => { if (getKey()) load(); }, REFRESH_MS);
  load();
})();
