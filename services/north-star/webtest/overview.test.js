// Run: node --test services/north-star/webtest/
const test = require("node:test");
const assert = require("node:assert/strict");
const O = require("../web/overview.js");

const ms = (id, short, daysLeft, steps, extra = {}) => ({
  id, short, title: short + " (full title)", state: "current",
  due: daysLeft == null ? undefined : { label: "13 Dec 2026", date: "2026-12-13", daysLeft, placeholder: false },
  steps, ...extra,
});
const step = (title, done = false) => ({ id: title, title, done });
const plan = (pillar, name, side, current, extra = {}) => ({
  pillar, name, side, file: name.toLowerCase() + ".md", goal: name + " goal", current: current ? current.id : "",
  milestones: current ? [current] : [], ...extra,
});

const chron = plan("company", "ChronicLog", false, ms("c2", "Live", 12, [step("a", true), step("Decide"), step("c")]), { role: "Main bet", cadence: "Mon–Fri 30 min", deadline: { label: "Dec 2035" } });
const clap = plan("company", "Clapmatic", true, ms("k1", "Deployed", 34, [step("Fix blockers")]), { role: "Slow cook" });
const ql = plan("company", "Quiet Lever", true, ms("q1", "Name", 90, [step("Confirm name")], { due: { label: "Feb 2027", date: "2027-02-28", daysLeft: 89, placeholder: true } }), { role: "Enabler" });
const career = plan("career", "Career", false, ms("j1", "Offer", 6, [step("Ask for the letter")]));
const done = plan("health", "Health", false, null);

test("pillars keep API order, main plan first, with the pillar goal from the main plan", () => {
  const groups = O.groupPillars([chron, clap, ql, career]);
  assert.deepEqual(groups.map((g) => g.pillar), ["company", "career"]);
  assert.deepEqual(groups[0].plans.map((p) => p.name), ["ChronicLog", "Clapmatic", "Quiet Lever"]);
  assert.equal(groups[0].goal, "ChronicLog goal");
  assert.equal(groups[0].deadline.label, "Dec 2035");
  assert.equal(groups[1].plans.length, 1);
});

test("a pillar whose only plans are marked side still gets them", () => {
  const groups = O.groupPillars([clap]);
  assert.equal(groups[0].plans[0].name, "Clapmatic");
});

test("row shows current milestone, next open step and step progress", () => {
  const r = O.rowOf(chron);
  assert.equal(r.short, "Live");
  assert.equal(r.next, "Decide");
  assert.equal(r.done, 1);
  assert.equal(r.total, 3);
  assert.equal(r.daysLeft, 12);
  assert.equal(r.tone, "");
});

test("row tone: amber within a week, red when overdue", () => {
  assert.equal(O.rowOf(career).tone, "warn");
  const late = plan("x", "Late", false, ms("x1", "Late", -2, [step("s")]));
  assert.equal(O.rowOf(late).tone, "bad");
});

test("row for a plan with every milestone reached", () => {
  const r = O.rowOf(done);
  assert.equal(r.short, "");
  assert.equal(r.next, "");
  assert.equal(r.reachedAll, true);
});

test("due soon lists current milestones within 35 days, soonest first", () => {
  const list = O.dueSoon([chron, clap, ql, career, done], 35);
  assert.deepEqual(list.map((d) => d.name + ":" + d.short), ["Career:Offer", "ChronicLog:Live", "Clapmatic:Deployed"]);
  assert.equal(list[0].pillar, "career");
});

test("due soon keeps overdue milestones at the front", () => {
  const late = plan("x", "Late", false, ms("x1", "Late", -2, [step("s")]));
  assert.equal(O.dueSoon([career, late], 35)[0].name, "Late");
});

test("short date for tiles", () => {
  assert.equal(O.shortDate("2026-12-13"), "13 Dec");
  assert.equal(O.shortDate("2027-01-04"), "4 Jan");
});

test("a pillar's goal comes from its umbrella plan when it has one", () => {
  const consulting = plan("company", "AI Consulting", false, ms("a1", "Research", 25, [step("Collect posts")]), { role: "Main bet", deadline: { label: "Dec 2027" } });
  const umbrella = plan("company", "Quiet Lever", true, ms("q1", "Identity", 25, [step("Confirm name")]), { role: "Umbrella company", goal: "₹100cr revenue", deadline: { label: "Dec 2035" } });
  const g = O.groupPillars([consulting, umbrella])[0];
  assert.equal(g.goal, "₹100cr revenue");
  assert.equal(g.deadline.label, "Dec 2035");
  assert.deepEqual(g.plans.map((p) => p.name), ["AI Consulting", "Quiet Lever"]);
});
