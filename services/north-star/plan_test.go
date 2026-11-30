package main

import (
	"testing"
	"time"
)

const samplePlan = `# ChronicLog

## Metadata
- **Pillar:** company
- **Goal:** ₹100cr revenue, solo
- **Deadline:** Dec 2035 (placeholder)

## Strategy
- [ ] not a step, outside the plan

## Plan

> - [ ] not a step, inside a quote

### c1 · Main bet chosen (reached 2026-11-29)
- [x] Pick the main bet — 2026-11-29 · tracker

### c2 · Live on chroniclog.com (by 13 Dec 2026)
- [x] Point the domain — 2026-11-30 · voice note
- [ ] Log sugar daily
- [ ] Fix top annoyance (Sat)
- [ ] Fix next two

### c6 · Gate: 2× salary a month (by 2029, placeholder)

### Inbox
- [ ] Mobile login is clunky

## Notes
- [ ] outside again
`

func mustParse(t *testing.T, md string) Plan {
	t.Helper()
	p, err := ParsePlan(md, "chroniclog.md")
	if err != nil {
		t.Fatalf("ParsePlan: %v", err)
	}
	return p
}

func TestParsePlanMetadata(t *testing.T) {
	p := mustParse(t, samplePlan)
	if p.Pillar != "company" || p.Goal != "₹100cr revenue, solo" {
		t.Fatalf("metadata = %q %q", p.Pillar, p.Goal)
	}
	if p.Deadline == nil || p.Deadline.Label != "Dec 2035" || !p.Deadline.Placeholder || p.Deadline.Date != "2035-12-31" {
		t.Fatalf("deadline = %+v", p.Deadline)
	}
}

func TestParsePlanMilestonesAndSteps(t *testing.T) {
	p := mustParse(t, samplePlan)
	if len(p.Milestones) != 3 {
		t.Fatalf("milestones = %d, want 3", len(p.Milestones))
	}
	c1, c2, c6 := p.Milestones[0], p.Milestones[1], p.Milestones[2]
	if c1.Reached != "2026-11-29" || c1.Title != "Main bet chosen" || c1.Due != nil {
		t.Errorf("c1 = %+v", c1)
	}
	if c2.Due == nil || c2.Due.Date != "2026-12-13" || c2.Due.Placeholder {
		t.Errorf("c2 due = %+v", c2.Due)
	}
	if len(c2.Steps) != 4 || !c2.Steps[0].Done || c2.Steps[0].Date != "2026-11-30" || c2.Steps[0].Source != "voice note" {
		t.Errorf("c2 steps = %+v", c2.Steps)
	}
	if c2.Steps[1].ID != "plan-c2-log-sugar-daily" {
		t.Errorf("step id = %q", c2.Steps[1].ID)
	}
	if !c6.Gate || c6.Title != "Gate: 2× salary a month" || c6.Due.Date != "2029-12-31" {
		t.Errorf("c6 = %+v due %+v", c6, c6.Due)
	}
	if len(p.Inbox) != 1 || p.Inbox[0].ID != "inbox-mobile-login-is-clunky" {
		t.Errorf("inbox = %+v", p.Inbox)
	}
}

func TestParsePlanRequiresPillar(t *testing.T) {
	if _, err := ParsePlan("## Plan\n### c1 · x\n", "x.md"); err == nil {
		t.Fatal("want error for missing pillar")
	}
}

func TestSlugMatchesPlanJS(t *testing.T) {
	cases := map[string]string{
		"Point chroniclog.com at Vercel!":                              "point-chroniclog-com-at-vercel",
		"Keep a list of what annoys you while using it; fix the top 3": "keep-a-list-of-what-annoys-you-while-using-it-fi",
		"Ship the paid tier at ₹149/month to your weekly users (Sat)":  "ship-the-paid-tier-at-149-month-to-your-weekly-u",
	}
	for in, want := range cases {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStatusCurrentAndReplan(t *testing.T) {
	now := time.Date(2026, 11, 29, 21, 0, 0, 0, time.Local)
	p := WithStatus(mustParse(t, samplePlan), now)
	if p.Current != "c2" {
		t.Fatalf("current = %q", p.Current)
	}
	if p.Progress.Reached != 1 || p.Progress.Total != 3 {
		t.Errorf("progress = %+v", p.Progress)
	}
	states := []string{p.Milestones[0].State, p.Milestones[1].State, p.Milestones[2].State}
	if states[0] != "reached" || states[1] != "current" || states[2] != "upcoming" {
		t.Errorf("states = %v", states)
	}
	if p.Milestones[1].Due.DaysLeft != 14 {
		t.Errorf("days left = %d", p.Milestones[1].Due.DaysLeft)
	}
	if p.Replan.Level != "ok" || p.Replan.Done != 1 || p.Replan.Total != 4 {
		t.Errorf("replan = %+v", p.Replan)
	}
}

func TestReplanLevels(t *testing.T) {
	steps := func(done, open int) []Step {
		var s []Step
		for i := 0; i < done; i++ {
			s = append(s, Step{Done: true})
		}
		for i := 0; i < open; i++ {
			s = append(s, Step{})
		}
		return s
	}
	cases := []struct {
		done, open int
		want       string
	}{{1, 3, "ok"}, {3, 1, "low"}, {2, 1, "ok"}, {4, 0, "empty"}, {0, 0, "empty"}}
	for _, c := range cases {
		if got := replanFor(steps(c.done, c.open)).Level; got != c.want {
			t.Errorf("done=%d open=%d: level %q, want %q", c.done, c.open, got, c.want)
		}
	}
}

func TestParseDue(t *testing.T) {
	cases := []struct {
		in, label, date string
		ph              bool
	}{
		{"13 Dec 2026", "13 Dec 2026", "2026-12-13", false},
		{"6 Dec 2026", "6 Dec 2026", "2026-12-06", false},
		{"Feb 2027, placeholder", "Feb 2027", "2027-02-28", true},
		{"2029, placeholder", "2029", "2029-12-31", true},
		{"2026-12-13", "13 Dec 2026", "2026-12-13", false},
	}
	for _, c := range cases {
		d := parseDue(c.in)
		if d == nil || d.Label != c.label || d.Date != c.date || d.Placeholder != c.ph {
			t.Errorf("parseDue(%q) = %+v", c.in, d)
		}
	}
	if parseDue("someday") != nil {
		t.Error("want nil for unparseable date")
	}
}

func TestMilestoneShortLabel(t *testing.T) {
	cases := []struct{ head, title, short, due string }{
		{"10 people with diabetes logging in it every week [10 users] (by 31 Jan 2027)", "10 people with diabetes logging in it every week", "10 users", "2027-01-31"},
		{"Gate: 2× salary a month → leave job [2× salary] (by 2029, placeholder)", "Gate: 2× salary a month → leave job", "2× salary", "2029-12-31"},
		{"Main bet chosen: ChronicLog [Bet] (reached 2026-11-29)", "Main bet chosen: ChronicLog", "Bet", ""},
		{"Physique you're proud of [Physique]", "Physique you're proud of", "Physique", ""},
		{"First paying user (by Mar 2027, placeholder)", "First paying user", "First paying user", "2027-03-31"},
		{"Gate: HbA1c on target, 2 tests in a row", "Gate: HbA1c on target, 2 tests in a row", "HbA1c on target", ""},
		{"₹100cr a year (by Dec 2035, placeholder)", "₹100cr a year", "₹100cr a year", "2035-12-31"},
	}
	for _, c := range cases {
		m := newMilestone("c1", c.head)
		due := ""
		if m.Due != nil {
			due = m.Due.Date
		}
		if m.Title != c.title || m.Short != c.short || due != c.due {
			t.Errorf("%q → title %q short %q due %q", c.head, m.Title, m.Short, due)
		}
	}
}

func TestRoleAndCadence(t *testing.T) {
	side := mustParse(t, "# Clapmatic\n\n## Metadata\n- **Pillar:** company\n- **Role:** Slow cook — complex, fund it later (decided 29 Nov 2026)\n- **Cadence:** 1 hr on weekends\n\n## Plan\n### k1 · Deployed\n- [ ] Fix blockers\n")
	if side.Name != "Clapmatic" || side.Role != "Slow cook" || side.Cadence != "1 hr on weekends" {
		t.Errorf("side: name %q role %q cadence %q", side.Name, side.Role, side.Cadence)
	}
	main := mustParse(t, "## Metadata\n- **Pillar:** company\n- **Role:** Main bet (decided 29 Nov 2026)\n\n## Plan\n")
	if main.Role != "Main bet" || main.Cadence != "" {
		t.Errorf("main: role %q cadence %q", main.Role, main.Cadence)
	}
}

func TestMarkSides(t *testing.T) {
	plans := []Plan{
		{Pillar: "company", File: "clapmatic.md", Role: "Slow cook"},
		{Pillar: "company", File: "chroniclog.md", Role: "Main bet"},
		{Pillar: "career", File: "career.md", Role: "Keep the job, and grow in it"},
		{Pillar: "family", File: "a.md"},
		{Pillar: "family", File: "b.md"},
		{Pillar: "health", File: "x.md", Role: "Mini stride"},
		{Pillar: "health", File: "y.md"},
	}
	got := markSides(plans)
	want := map[string]bool{"clapmatic.md": true, "chroniclog.md": false, "career.md": false, "a.md": false, "b.md": true, "x.md": true, "y.md": false}
	for _, p := range got {
		if p.Side != want[p.File] {
			t.Errorf("%s side = %v, want %v", p.File, p.Side, want[p.File])
		}
	}
	if plans[0].Side {
		t.Error("markSides changed its input")
	}
}

func TestISODueGetsReadableLabel(t *testing.T) {
	d := parseDue("2027-01-04")
	if d == nil || d.Label != "4 Jan 2027" || d.Date != "2027-01-04" {
		t.Fatalf("due = %+v", d)
	}
	if d := parseDue("2027-04-27, placeholder"); d == nil || d.Label != "27 Apr 2027" || !d.Placeholder {
		t.Fatalf("placeholder due = %+v", d)
	}
}
