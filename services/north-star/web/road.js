// Milestones as a road strip: one dot per milestone, short labels, and a detail line
// that shows the next milestone, or whichever dot was clicked. All plan text uses textContent.
(function () {
  "use strict";
  const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

  // deps: { el, fmtDate(iso), timeLeft(days) }
  window.NorthStarRoad = function (deps) {
    const { el } = deps;
    const picked = {}; // plan file → milestone id the viewer clicked (kept across refreshes)

    // Compact date for under a dot: "13 Dec" this year, "Jan ’27" later, "2029" for year-only.
    function compact(iso, label, now) {
      const [y, mo, d] = iso.split("-").map(Number);
      if (/^\d{4}$/.test(label || "")) return String(y);
      const hasDay = /^\d/.test(label || iso);
      if (hasDay && y === now.getFullYear()) return `${d} ${MONTHS[mo - 1]}`;
      return `${MONTHS[mo - 1]} ’${String(y).slice(2)}`;
    }
    function dateUnder(m, now) {
      if (m.reached) return "✓ " + compact(m.reached, m.reached, now);
      if (!m.due) return "";
      return (m.due.placeholder ? "≈" : "") + compact(m.due.date, m.due.label, now);
    }
    function detailDate(m) {
      if (m.reached) return "reached " + deps.fmtDate(m.reached);
      if (!m.due) return "no date yet";
      const left = m.state === "current" ? " · " + deps.timeLeft(m.due.daysLeft) : "";
      return (m.due.placeholder ? "≈ " : "") + m.due.label + left + (m.due.placeholder ? " · rough date" : "");
    }

    // Which labels stay on a phone: the last reached, the current and the next milestone.
    function keyIds(ms) {
      const cur = ms.findIndex((m) => m.state === "current");
      const lastReached = ms.map((m) => m.state).lastIndexOf("reached");
      return new Set([ms[lastReached], ms[cur], ms[cur + 1]].filter(Boolean).map((m) => m.id));
    }
    function defaultPick(p) {
      const i = p.milestones.findIndex((m) => m.state === "current");
      const next = p.milestones[i + 1] || p.milestones[i] || p.milestones[p.milestones.length - 1];
      return next ? next.id : "";
    }

    // The road and its detail line, without a card around them.
    function strip(p) {
      const ms = p.milestones;
      if (!ms.length) return [el("p", "empty", "No milestones in this plan yet.")];
      const now = new Date();
      const keys = keyIds(ms);
      if (!ms.some((m) => m.id === picked[p.file])) picked[p.file] = defaultPick(p);
      const curIdx = ms.findIndex((m) => m.state === "current");

      const detail = el("div", "road-detail");
      const stops = ms.map((m, i) => {
        const b = el("button", "stop " + m.state + (m.gate ? " gate" : "") + (keys.has(m.id) ? "" : " minor") + (i <= curIdx && i > 0 ? " trail" : ""),
          el("span", "dot", m.gate && m.state !== "reached" ? "⚑" : ""),
          el("span", "name", m.short || m.title),
          el("span", "when", dateUnder(m, now)));
        b.type = "button";
        b.setAttribute("aria-label", `${m.title}, ${detailDate(m)}`);
        b.addEventListener("click", () => { picked[p.file] = m.id; show(m); });
        return el("li", null, b);
      });
      const road = el("ol", "road", stops);
      road.style.setProperty("--n", ms.length);

      function show(m) {
        const tag = m.state === "current" ? "Now" : m.state === "reached" ? "Done" : m.id === defaultPick(p) ? "Next up" : "Later";
        detail.replaceChildren(
          el("span", "tag", tag),
          el("span", "t" + (m.gate ? " gate" : ""), m.title),
          el("span", "when", detailDate(m)));
        road.querySelectorAll(".stop").forEach((s, i) => s.setAttribute("aria-pressed", String(ms[i].id === m.id)));
      }
      show(ms.find((m) => m.id === picked[p.file]));
      return [road, detail];
    }

    function card(p) {
      return el("section", "card", el("div", "lbl", "Milestones"), strip(p));
    }

    return { card, strip };
  };
})();
