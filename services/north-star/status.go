package main

import (
	"strings"
	"time"
)

// Due is a target date as written in the plan ("13 Dec 2026", "Mar 2027", "2029").
// Month- and year-only dates resolve to the last day of that period.
type Due struct {
	Label       string `json:"label"`
	Date        string `json:"date"`
	Placeholder bool   `json:"placeholder"`
	DaysLeft    int    `json:"daysLeft"`
}

// Progress counts reached milestones.
type Progress struct {
	Reached int `json:"reached"`
	Total   int `json:"total"`
}

// Replan says whether the current milestone is running out of planned steps.
// Level: "ok" (< 75% done), "low" (≥ 75% done, steps left), "empty" (nothing left or nothing planned).
type Replan struct {
	Level string  `json:"level"`
	Done  int     `json:"done"`
	Total int     `json:"total"`
	Share float64 `json:"share"`
}

const replanShare = 0.75

func parseDue(raw string) *Due {
	s := strings.TrimSpace(raw)
	placeholder := false
	if strings.HasSuffix(s, ", placeholder") {
		s, placeholder = strings.TrimSpace(strings.TrimSuffix(s, ", placeholder")), true
	}
	for _, layout := range []string{"2006-01-02", "2 Jan 2006", "Jan 2006", "2006"} {
		t, err := time.ParseInLocation(layout, s, time.Local)
		if err != nil {
			continue
		}
		switch layout {
		case "Jan 2006":
			t = t.AddDate(0, 1, -1)
		case "2006":
			t = time.Date(t.Year(), 12, 31, 0, 0, 0, 0, time.Local)
		}
		label := s
		if layout == "2006-01-02" {
			label = t.Format("2 Jan 2006") // ISO in the plan reads as "4 Jan 2027" on the page
		}
		return &Due{Label: label, Date: t.Format("2006-01-02"), Placeholder: placeholder}
	}
	return nil
}

func daysUntil(date string, now time.Time) int {
	t, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return 0
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	return int(t.Sub(today).Hours()/24 + 0.5)
}

func replanFor(steps []Step) Replan {
	r := Replan{Total: len(steps)}
	for _, s := range steps {
		if s.Done {
			r.Done++
		}
	}
	if r.Total > 0 {
		r.Share = float64(r.Done) / float64(r.Total)
	}
	switch {
	case r.Done == r.Total:
		r.Level = "empty"
	case r.Share >= replanShare:
		r.Level = "low"
	default:
		r.Level = "ok"
	}
	return r
}

// WithStatus returns a copy of p with milestone states, days left, progress and the replan cue filled in.
func WithStatus(p Plan, now time.Time) Plan {
	out := p
	out.Milestones = make([]Milestone, len(p.Milestones))
	out.Current, out.Progress = "", Progress{Total: len(p.Milestones)}
	for i, m := range p.Milestones {
		m.State = "upcoming"
		if m.Due != nil {
			d := *m.Due
			d.DaysLeft = daysUntil(d.Date, now)
			m.Due = &d
		}
		if m.Reached != "" {
			m.State = "reached"
			out.Progress.Reached++
		} else if out.Current == "" {
			m.State = "current"
			out.Current = m.ID
			out.Replan = replanFor(m.Steps)
		}
		out.Milestones[i] = m
	}
	if out.Current == "" {
		out.Replan = Replan{Level: "ok"}
	}
	if p.Deadline != nil {
		d := *p.Deadline
		d.DaysLeft = daysUntil(d.Date, now)
		out.Deadline = &d
	}
	return out
}
