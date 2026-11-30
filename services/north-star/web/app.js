// North Star page: one tab per pillar, rendered from GET /api/plans.
// All plan text is set with textContent (plans are files people edit; never treat them as markup).
(function () {
  "use strict";
  const NEXT_COUNT = 5;
  const REFRESH_MS = 5 * 60 * 1000;
  const KEY_STORE = "north-star-api-key";
  const NAMES = { company: "Company", career: "Career", health: "Health", family: "Family" };
  const $ = (id) => document.getElementById(id);
  const view = $("view"), tabs = $("tabs"), status = $("status");
  let plans = [];
  let active = (location.hash || "").slice(1);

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
  const fmtDate = (iso) => new Date(iso + "T00:00:00").toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric" });
  const nameOf = (pillar) => NAMES[pillar] || pillar.charAt(0).toUpperCase() + pillar.slice(1);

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
  function goalCard(p) {
    const share = p.progress.total ? p.progress.reached / p.progress.total : 0;
    return el("section", "card goal",
      el("div", "lbl", "Goal"),
      el("div", "spread", el("h2", null, p.goal || nameOf(p.pillar)), p.deadline ? duePill(p.deadline) : el("span", "pill mute", "no deadline")),
      bar(share),
      el("p", "small muted", `${p.progress.reached} of ${p.progress.total} milestones reached`));
  }

  // ---------- 2. milestones ----------
  function milestoneDate(m) {
    if (m.reached) return el("span", "date", "✓ " + fmtDate(m.reached));
    if (!m.due) return el("span", "date", "");
    const d = el("span", "date", (m.due.placeholder ? "≈ " : "") + m.due.label);
    if (m.state === "current") d.append(" · " + timeLeft(m.due.daysLeft));
    return d;
  }
  function milestonesCard(p) {
    const marks = { reached: "✓", current: "●", upcoming: "○" };
    const anyPlaceholder = p.milestones.some((m) => m.due && m.due.placeholder);
    return el("section", "card",
      el("div", "lbl", "Milestones"),
      el("ol", "ms", p.milestones.map((m) => el("li", m.state + (m.gate ? " gate" : ""),
        el("span", "mark", m.gate && m.state !== "reached" ? "⚑" : marks[m.state]),
        el("span", "t", m.title),
        milestoneDate(m)))),
      anyPlaceholder ? el("p", "small muted", "≈ placeholder date, not settled yet") : null);
  }

  // ---------- 3. now ----------
  function stepItem(s, isNext) {
    const logDone = el("button", "link", "log done");
    logDone.type = "button";
    logDone.title = "Write a note that this step is done";
    logDone.addEventListener("click", () => quick.prefill(s.title, active));
    return el("li", isNext ? "next" : "",
      el("span", "dot", isNext ? "→" : "○"),
      el("span", "t", s.title),
      isNext ? el("span", "pill acc", "next") : null,
      logDone);
  }
  function doneList(done) {
    if (!done.length) return null;
    return el("details", "done",
      el("summary", null, `Done (${done.length})`),
      el("ol", "steps", done.map((s) => el("li", null,
        el("span", "dot", "✓"), el("span", "t", s.title),
        el("span", "ev", [s.date ? fmtDate(s.date) : "", s.source || ""].filter(Boolean).join(" · "))))));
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
      replanCue(p.replan));
  }

  // ---------- shell ----------
  function renderTabs() {
    tabs.replaceChildren(...plans.map((p) => {
      const b = el("button", null, nameOf(p.pillar));
      b.type = "button";
      b.setAttribute("role", "tab");
      b.setAttribute("aria-selected", String(p.pillar === active));
      b.addEventListener("click", () => select(p.pillar));
      return b;
    }));
  }
  function render() {
    const p = plans.find((x) => x.pillar === active);
    renderTabs();
    if (!p) { view.replaceChildren(el("p", "empty", "No plans found yet. Run /north-star-sync on your Mac to copy them into the vault.")); return; }
    view.replaceChildren(goalCard(p), milestonesCard(p), nowCard(p), quick.card(), quick.notesCard());
  }
  function select(pillar) {
    active = pillar;
    try { history.replaceState(null, "", "#" + pillar); } catch (_) { /* hash is optional */ }
    render();
  }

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
      if (!plans.some((p) => p.pillar === active)) active = plans.length ? plans[0].pillar : "";
      render();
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

  const quick = window.NorthStarQuickLog({
    el, api, nameOf,
    pillars: () => plans.map((p) => ({ id: p.pillar, name: nameOf(p.pillar) })),
    activePillar: () => active,
  });
  const forget = $("forget");
  forget.addEventListener("click", () => { setKey(""); askForKey(""); });
  $("refresh").addEventListener("click", load);
  window.addEventListener("hashchange", () => { const h = location.hash.slice(1); if (h && h !== active) select(h); });
  setInterval(() => { if (getKey()) load(); }, REFRESH_MS);
  load();
})();
