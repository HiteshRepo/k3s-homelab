// Run: node --test services/north-star/webtest/
const test = require("node:test");
const assert = require("node:assert/strict");
const V = require("../web/vision.js");

const MD = [
  "# Quietly, then all at once.",
  "",
  "I learn and build in public.",
  "",
  "## The gate to freedom",
  "**Six months at 2× my salary.**",
  "Quiet Lever pays the bills.",
  "",
  "## Company · Quiet Lever",
  "**Clients find me through my work.**",
  "Demos in the org.",
  "Second line.",
  "→ ₹1L a month → ₹100cr",
  "",
  "## Today, it starts small",
  "Four things, 15 minutes each.",
  "- Body · a 10-minute walk",
  "- Family · phone in another room",
  "",
  "> Goal + deadline + plan + consistency = reality.",
].join("\n");

test("title, lead and closing quote come from the top and the > line", () => {
  const v = V.parse(MD);
  assert.equal(v.title, "Quietly, then all at once.");
  assert.equal(v.lead, "I learn and build in public.");
  assert.equal(v.quote, "Goal + deadline + plan + consistency = reality.");
});

test("each ## is a section with headline, body lines and a target", () => {
  const [gate, company] = V.parse(MD).sections;
  assert.equal(gate.label, "The gate to freedom");
  assert.equal(gate.headline, "Six months at 2× my salary.");
  assert.deepEqual(gate.body, ["Quiet Lever pays the bills."]);
  assert.equal(gate.target, "");
  assert.equal(company.headline, "Clients find me through my work.");
  assert.deepEqual(company.body, ["Demos in the org.", "Second line."]);
  assert.equal(company.target, "₹1L a month → ₹100cr");
});

test("- lines become items, split into a tag and text on the first ' · '", () => {
  const today = V.parse(MD).sections[2];
  assert.deepEqual(today.items, [
    { tag: "Body", text: "a 10-minute walk" },
    { tag: "Family", text: "phone in another room" },
  ]);
  assert.deepEqual(today.body, ["Four things, 15 minutes each."]);
});

test("empty or headless input does not throw", () => {
  assert.deepEqual(V.parse(""), { title: "", lead: "", quote: "", sections: [] });
  const v = V.parse("Just a line\n## A\nbody");
  assert.equal(v.title, "");
  assert.equal(v.lead, "Just a line");
  assert.equal(v.sections[0].headline, "");
  assert.deepEqual(v.sections[0].body, ["body"]);
});

test("Windows line endings parse the same", () => {
  assert.deepEqual(V.parse(MD.replace(/\n/g, "\r\n")), V.parse(MD));
});
