package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testServer(t *testing.T, files map[string]string) http.Handler {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	now := func() time.Time { return time.Date(2026, 11, 29, 21, 0, 0, 0, time.Local) }
	return newMux(&server{planDir: dir, now: now})
}

func get(t *testing.T, h http.Handler, path string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var env envelope
	if rec.Header().Get("Content-Type") == "application/json; charset=utf-8" {
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
	}
	return rec, env
}

const familyPlan = "## Metadata\n- **Pillar:** family\n- **Goal:** Good parent\n\n## Plan\n### f1 · Phone-free time\n- [ ] Pick a slot\n"

func TestPlansListsInPillarOrderAndSkipsBadFiles(t *testing.T) {
	h := testServer(t, map[string]string{"family.md": familyPlan, "chroniclog.md": samplePlan, "broken.md": "# no pillar", "notes.txt": "ignored"})
	rec, env := get(t, h, "/api/plans")
	if rec.Code != http.StatusOK || !env.Success {
		t.Fatalf("status %d env %+v", rec.Code, env)
	}
	plans := env.Data.([]interface{})
	if len(plans) != 2 || plans[0].(map[string]interface{})["pillar"] != "company" {
		t.Fatalf("plans = %v", plans)
	}
	if len(env.Skipped) != 1 || env.Skipped[0] != "broken.md" {
		t.Errorf("skipped = %v", env.Skipped)
	}
}

func TestPlanByPillar(t *testing.T) {
	h := testServer(t, map[string]string{"chroniclog.md": samplePlan})
	rec, env := get(t, h, "/api/plans/company")
	if rec.Code != http.StatusOK || env.Data.(map[string]interface{})["current"] != "c2" {
		t.Fatalf("status %d data %v", rec.Code, env.Data)
	}
	rec, env = get(t, h, "/api/plans/../../etc")
	if rec.Code == http.StatusOK {
		t.Errorf("traversal path returned 200: %v", env)
	}
	rec, _ = get(t, h, "/api/plans/space")
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown pillar status = %d", rec.Code)
	}
}

func TestPageAndHeaders(t *testing.T) {
	h := testServer(t, nil)
	rec, _ := get(t, h, "/")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("page status %d headers %v", rec.Code, rec.Header())
	}
	rec, _ = get(t, h, "/healthz")
	if rec.Body.String() != "ok" {
		t.Errorf("healthz = %q", rec.Body.String())
	}
}

func TestRealPlanFilesParse(t *testing.T) {
	dir := os.Getenv("NORTH_STAR_GOALS")
	if dir == "" {
		t.Skip("set NORTH_STAR_GOALS to the north-star repo's goals/ folder to check real plans")
	}
	for _, name := range []string{"chroniclog.md", "career.md", "health.md", "family.md"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		p, err := ParsePlan(string(raw), name)
		if err != nil || len(p.Milestones) == 0 || p.Goal == "" {
			t.Errorf("%s: err %v, %d milestones, goal %q", name, err, len(p.Milestones), p.Goal)
		}
	}
}
