// Overview tab: every pillar at a glance. Pillars are the top rows; a pillar with several plans
// (Company: ChronicLog, Clapmatic, Quiet Lever) lists them underneath as equals, role as a label.
// Pure helpers are exported for node tests (webtest/); rendering uses textContent only.
(function (root) {
  "use strict";
  const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  const DUE_DAYS = 35;
  const WARN_DAYS = 7;

  /** Plans grouped by pillar in API order; the main plan first. Pillar goal = the umbrella plan's, else the main plan's. */
  function groupPillars(plans) {
    const order = [], by = {};
    plans.forEach((p) => {
      if (!by[p.pillar]) { by[p.pillar] = []; order.push(p.pillar); }
      by[p.pillar].push(p);
    });
    return order.map((pillar) => {
      const list = by[pillar];
      const main = list.find((p) => !p.side) || list[0];
      const rest = list.filter((p) => p !== main);
      // The pillar's goal: an umbrella plan's (the company itself) if there is one, else the main plan's.
      const head = list.find((p) => /^umbrella/i.test(p.role || "")) || main;
      return { pillar, goal: head.goal || "", deadline: head.deadline || null, plans: [main, ...rest] };
    });
  }

  const toneOf = (days) => (days == null ? "" : days < 0 ? "bad" : days <= WARN_DAYS ? "warn" : "");

  /** One plan's row: current milestone, its next open step and step progress. */
  function rowOf(p) {
    const m = (p.milestones || []).find((x) => x.id === p.current);
    if (!m) return { name: p.name, role: p.role || "", cadence: p.cadence || "", short: "", next: "", done: 0, total: 0, reachedAll: true, tone: "" };
    const steps = m.steps || [];
    const open = steps.find((s) => !s.done);
    const daysLeft = m.due ? m.due.daysLeft : null;
    return {
      name: p.name, role: p.role || "", cadence: p.cadence || "",
      short: m.short || m.title, title: m.title, next: open ? open.title : "",
      done: steps.filter((s) => s.done).length, total: steps.length,
      due: m.due || null, daysLeft, tone: toneOf(daysLeft), reachedAll: false,
    };
  }

  /** Current milestones due within `days` (overdue included), soonest first. */
  function dueSoon(plans, days = DUE_DAYS) {
    return plans
      .map((p) => ({ p, r: rowOf(p) }))
      .filter(({ r }) => r.due && r.daysLeft != null && r.daysLeft <= days)
      .sort((a, b) => a.r.daysLeft - b.r.daysLeft)
      .map(({ p, r }) => ({ pillar: p.pillar, name: p.name, short: r.short, date: r.due.date, placeholder: r.due.placeholder, daysLeft: r.daysLeft, tone: r.tone }));
  }

  function shortDate(iso) {
    const [, m, d] = iso.split("-").map(Number);
    return `${d} ${MONTHS[m - 1]}`;
  }
  const left = (d) => (d < 0 ? `${-d}d late` : d === 0 ? "today" : `${d}d`);

  // deps: { el, rich, nameOf, timeLeft, select(pillar) }
  function create(deps) {
    const { el } = deps;

    function dueCard(plans) {
      const list = dueSoon(plans);
      const body = list.length
        ? el("ol", "due-list", list.map((d) => {
          const b = el("button", "due " + d.tone,
            el("strong", null, d.short),
            el("span", "who", d.name),
            el("span", "when", (d.placeholder ? "≈ " : "") + shortDate(d.date) + " · " + left(d.daysLeft)));
          b.type = "button";
          b.setAttribute("aria-label", `${d.name}: ${d.short}, ${deps.timeLeft(d.daysLeft)}`);
          b.addEventListener("click", () => deps.select(d.pillar));
          return el("li", null, b);
        }))
        : el("p", "empty", `Nothing due in the next ${DUE_DAYS / 7} weeks.`);
      return el("section", "card", el("div", "lbl", `Due soon · next ${DUE_DAYS / 7} weeks`), body);
    }

    function planRow(p, kid) {
      const r = rowOf(p);
      const share = r.total ? r.done / r.total : 0;
      const fill = el("i");
      fill.style.width = Math.round(share * 100) + "%";
      const b = el("button", "ov-row" + (kid ? " kid" : "") + (r.tone ? " " + r.tone : ""),
        el("span", "nm",
          el("span", "t", p.name, kid && r.role ? el("span", "role" + (p.side ? "" : " main"), r.role.toLowerCase()) : null),
          kid && r.cadence ? el("small", null, r.cadence) : null),
        r.reachedAll
          ? el("span", "ms", "All reached")
          : el("span", "ms", r.short, el("span", "n", r.due ? (r.due.placeholder ? "≈ " + r.due.label : left(r.daysLeft) + " left") : "no date")),
        el("span", "nx", r.next ? deps.rich(r.next) : r.reachedAll ? "" : "Nothing planned yet"),
        el("span", "pg", el("span", "bar", fill), el("span", "pc", `${r.done}/${r.total}`)));
      b.type = "button";
      b.title = r.title ? `${p.name}: ${r.title}` : p.name;
      b.addEventListener("click", () => deps.select(p.pillar));
      return b;
    }

    function pillarsCard(plans) {
      const rows = groupPillars(plans).flatMap((g) => {
        if (g.plans.length === 1) return [el("div", "ov-group", planRow(g.plans[0], false))];
        const head = el("button", "ov-pillar",
          el("span", "t", deps.nameOf(g.pillar)),
          el("span", "goal", g.goal + (g.deadline ? " · by " + g.deadline.label : "")));
        head.type = "button";
        head.addEventListener("click", () => deps.select(g.pillar));
        return [el("div", "ov-group", head, g.plans.map((p) => planRow(p, true)))];
      });
      return el("section", "card", el("div", "lbl", "Every pillar · current milestone and next step"), rows);
    }

    return { cards: (plans) => [dueCard(plans), pillarsCard(plans)] };
  }

  const api = { groupPillars, rowOf, dueSoon, shortDate, create };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.NorthStarOverview = api;
})(typeof window !== "undefined" ? window : globalThis);
