// Quick log + recent notes. Notes go to POST api/log (→ brain-capture → vault/north-star),
// where /north-star-sync imports them. All note text is set with textContent.
(function () {
  "use strict";
  const MAX_CHARS = 2000;

  // deps: { el, api(path, opts) → Response, pillars() → [{id, name}], activePillar() → id }
  window.NorthStarQuickLog = function (deps) {
    const { el } = deps;
    let notes = [], notesError = "";

    // ---------- the box (built once so refreshes never wipe a half-typed note) ----------
    const text = el("textarea");
    text.rows = 3;
    text.maxLength = MAX_CHARS;
    text.placeholder = "What did you do? e.g. Walked 10 min after dinner. Fasting sugar 118.";
    text.setAttribute("aria-label", "Note");
    const pillar = el("select");
    pillar.setAttribute("aria-label", "Pillar");
    const save = el("button", "primary", "Save note");
    save.type = "submit";
    const IDLE = "Goes to your vault's north-star folder. /north-star-sync reads it and ticks steps.";
    const msg = el("p", "small muted", IDLE);
    const count = el("span", "small muted", "");
    const form = el("form", "card log",
      el("div", "spread", el("div", "lbl", "Quick log"), count),
      text,
      el("div", "row", pillar, save),
      msg);

    let pillarTouched = false;
    pillar.addEventListener("change", () => { pillarTouched = true; });
    text.addEventListener("input", () => {
      count.textContent = text.value.length > MAX_CHARS * 0.8 ? `${text.value.length}/${MAX_CHARS}` : "";
    });
    text.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) form.requestSubmit();
    });

    function syncPillars() {
      const current = pillar.value;
      pillar.replaceChildren(
        ...deps.pillars().map((p) => { const o = el("option", null, p.name); o.value = p.id; return o; }),
        (() => { const o = el("option", null, "No pillar"); o.value = ""; return o; })());
      pillar.value = pillarTouched ? current : deps.activePillar();
    }
    function say(text, tone) {
      msg.textContent = text;
      msg.className = "small " + (tone || "muted");
    }

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      const body = { text: text.value.trim(), pillar: pillar.value };
      if (!body.text) { text.focus(); return; }
      save.disabled = true;
      say("Saving…");
      try {
        const res = await deps.api("api/log", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
        if (!res) return; // key rejected; the page is asking for it again
        const out = await res.json().catch(() => ({}));
        if (!res.ok || !out.success) throw new Error(out.error || "HTTP " + res.status);
        text.value = "";
        count.textContent = "";
        pillarTouched = false;
        pillar.value = deps.activePillar();
        say("Saved. It shows below; run /north-star-sync to tick steps from it.", "ok");
        loadNotes();
      } catch (err) {
        say(err.message && !err.message.startsWith("HTTP") ? err.message : "Couldn't save the note. Your text is still here; try again.", "err");
      } finally {
        save.disabled = false;
      }
    });

    // "Log done" on a step: prefill, don't send, so you can add detail first.
    function prefill(stepTitle, pillarId) {
      text.value = "Done: " + stepTitle;
      pillar.value = pillarId;
      pillarTouched = true;
      say("Add any detail (a number, how it went), then save.");
      form.scrollIntoView({ behavior: "smooth", block: "center" });
      text.focus();
      text.setSelectionRange(text.value.length, text.value.length);
    }

    // ---------- recent notes ----------
    const list = el("ol", "notes");
    const notesCard = el("section", "card", el("div", "lbl", "Recent notes"), list);

    function renderNotes() {
      if (notesError) { list.replaceChildren(el("li", "empty", notesError)); return; }
      if (!notes.length) { list.replaceChildren(el("li", "empty", "No notes yet. Your Quick log and phone notes show up here.")); return; }
      list.replaceChildren(...notes.map((n) => el("li", null,
        el("div", "spread",
          el("span", "t", n.title),
          el("span", "pill " + (n.synced ? "ok" : "mute"), n.synced ? "synced" : "waiting for sync")),
        n.pillar ? el("span", "pill acc tag", deps.nameOf(n.pillar)) : null,
        n.excerpt ? el("p", "small muted", n.excerpt) : null,
        el("span", "ev", n.date || ""))));
    }
    async function loadNotes() {
      try {
        const res = await deps.api("api/notes", { cache: "no-store" });
        if (!res) return;
        const out = await res.json();
        if (!res.ok || !out.success) throw new Error(out.error);
        notes = out.data || [];
        notesError = "";
      } catch (_) {
        notesError = "Couldn't read your notes right now.";
      }
      renderNotes();
    }
    renderNotes();

    return {
      card() { syncPillars(); return form; },
      notesCard() { return notesCard; },
      prefill,
      loadNotes,
    };
  };
})();
