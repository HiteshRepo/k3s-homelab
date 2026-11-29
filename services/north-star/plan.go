package main

// Plan files (goals/*.md from the north-star repo, copied into the vault) → structured plans.
// Format mirrors north-star/scripts/plan.js so step ids match the tracker.

import (
	"fmt"
	"regexp"
	"strings"
)

// Step is one checklist line in a plan.
type Step struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Done   bool   `json:"done"`
	Date   string `json:"date,omitempty"`
	Source string `json:"source,omitempty"`
}

// Milestone is a `### <id> · <title> (by …|reached …)` section with its steps.
type Milestone struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Gate    bool   `json:"gate"`
	Due     *Due   `json:"due,omitempty"`
	Reached string `json:"reached,omitempty"`
	State   string `json:"state"`
	Steps   []Step `json:"steps"`
}

// Plan is one pillar's plan file plus derived status (see status.go).
type Plan struct {
	Pillar     string      `json:"pillar"`
	File       string      `json:"file"`
	Goal       string      `json:"goal"`
	Deadline   *Due        `json:"deadline,omitempty"`
	Milestones []Milestone `json:"milestones"`
	Inbox      []Step      `json:"inbox"`
	Current    string      `json:"current"`
	Progress   Progress    `json:"progress"`
	Replan     Replan      `json:"replan"`
}

var (
	reMeta      = regexp.MustCompile(`(?m)^- \*\*(Pillar|Goal|Deadline):\*\*\s*(.+?)\s*$`)
	reMsHead    = regexp.MustCompile(`^### ([a-z]\d+) · (.+?)\s*$`)
	reMsSuffix  = regexp.MustCompile(`\s*\((by|reached) ([^)]+)\)$`)
	reInboxHead = regexp.MustCompile(`^### Inbox\s*$`)
	reStep      = regexp.MustCompile(`^- \[( |x|X)\] (.+?)(?: — (\d{4}-\d{2}-\d{2})(?: · (.+))?)?\s*$`)
	reNonSlug   = regexp.MustCompile(`[^a-z0-9]+`)
)

// slug matches plan.js: lowercase, dashes for runs of other characters, max 48 chars.
func slug(s string) string {
	out := strings.Trim(reNonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(out) > 48 {
		out = out[:48]
	}
	return strings.TrimRight(out, "-")
}

// ParsePlan reads one plan file. `file` is only used in errors and the result.
func ParsePlan(md, file string) (Plan, error) {
	p := Plan{File: file, Milestones: []Milestone{}, Inbox: []Step{}}
	for _, m := range reMeta.FindAllStringSubmatch(md, -1) {
		switch m[1] {
		case "Pillar":
			if p.Pillar == "" {
				p.Pillar = m[2]
			}
		case "Goal":
			if p.Goal == "" {
				p.Goal = m[2]
			}
		case "Deadline":
			if p.Deadline == nil {
				p.Deadline = parseDue(strings.Replace(m[2], " (placeholder)", ", placeholder", 1))
			}
		}
	}
	if p.Pillar == "" {
		return Plan{}, fmt.Errorf("%s: missing \"- **Pillar:** <id>\" in Metadata", file)
	}
	parseSections(planSection(md), &p)
	return p, nil
}

// planSection returns the lines between `## Plan` and the next `## ` heading.
func planSection(md string) []string {
	lines := strings.Split(md, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "## Plan" {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(lines[j], "## ") {
				return lines[i+1 : j]
			}
		}
		return lines[i+1:]
	}
	return nil
}

func parseSections(lines []string, p *Plan) {
	seen := map[string]bool{}
	cur, inInbox := -1, false
	for _, line := range lines {
		if h := reMsHead.FindStringSubmatch(line); h != nil {
			p.Milestones = append(p.Milestones, newMilestone(h[1], h[2]))
			cur, inInbox = len(p.Milestones)-1, false
			continue
		}
		if reInboxHead.MatchString(line) {
			cur, inInbox = -1, true
			continue
		}
		if strings.HasPrefix(line, "### ") {
			cur, inInbox = -1, false
			continue
		}
		s := reStep.FindStringSubmatch(line)
		if s == nil || (cur < 0 && !inInbox) {
			continue
		}
		step := Step{Title: strings.TrimSpace(s[2]), Done: s[1] != " ", Date: s[3], Source: s[4]}
		if inInbox {
			step.ID = "inbox-" + slug(step.Title)
		} else {
			step.ID = "plan-" + p.Milestones[cur].ID + "-" + slug(step.Title)
		}
		if seen[step.ID] {
			continue // duplicate line: first one wins, as in plan.js
		}
		seen[step.ID] = true
		if inInbox {
			p.Inbox = append(p.Inbox, step)
		} else {
			p.Milestones[cur].Steps = append(p.Milestones[cur].Steps, step)
		}
	}
}

func newMilestone(id, rest string) Milestone {
	m := Milestone{ID: id, Steps: []Step{}}
	if suf := reMsSuffix.FindStringSubmatch(rest); suf != nil {
		rest = strings.TrimSpace(rest[:len(rest)-len(suf[0])])
		if suf[1] == "reached" {
			m.Reached = strings.TrimSpace(suf[2])
		} else {
			m.Due = parseDue(suf[2])
		}
	}
	m.Title = rest
	m.Gate = strings.HasPrefix(rest, "Gate:")
	return m
}
