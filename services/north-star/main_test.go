package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	return newMux(&server{planDir: dir, now: now, apiKey: testKey})
}

const testKey = "test-key"

func get(t *testing.T, h http.Handler, path string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()
	return getWithAuth(t, h, path, "Bearer "+testKey)
}

func getWithAuth(t *testing.T, h http.Handler, path, auth string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	h.ServeHTTP(rec, req)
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

func TestAPIRequiresKey(t *testing.T) {
	h := testServer(t, map[string]string{"chroniclog.md": samplePlan})
	for _, auth := range []string{"", "Bearer wrong", testKey, "Bearer "} {
		for _, path := range []string{"/api/plans", "/api/plans/company"} {
			rec, env := getWithAuth(t, h, path, auth)
			if rec.Code != http.StatusUnauthorized || env.Success || env.Data != nil {
				t.Errorf("%s with %q: status %d env %+v", path, auth, rec.Code, env)
			}
		}
	}
	for _, path := range []string{"/", "/healthz"} {
		if rec, _ := getWithAuth(t, h, path, ""); rec.Code != http.StatusOK {
			t.Errorf("%s without key: status %d", path, rec.Code)
		}
	}
}

func TestAPIRejectsEverythingWhenNoKeyConfigured(t *testing.T) {
	h := newMux(&server{planDir: t.TempDir(), now: time.Now})
	for _, auth := range []string{"", "Bearer "} {
		if rec, _ := getWithAuth(t, h, "/api/plans", auth); rec.Code != http.StatusUnauthorized {
			t.Errorf("auth %q: status %d", auth, rec.Code)
		}
	}
}

func TestStaticFilesAreNotCached(t *testing.T) {
	h := testServer(t, nil)
	for _, path := range []string{"/", "/app.js", "/style.css"} {
		rec, _ := getWithAuth(t, h, path, "")
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: status %d Cache-Control %q", path, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
}

func TestPlansPutMainBeforeSideWithinPillar(t *testing.T) {
	side := "## Metadata\n- **Pillar:** company\n- **Role:** Slow cook\n\n## Plan\n### k1 · Deployed\n- [ ] Fix\n"
	h := testServer(t, map[string]string{"aaa-clapmatic.md": side, "chroniclog.md": samplePlan, "family.md": familyPlan})
	_, env := get(t, h, "/api/plans")
	plans := env.Data.([]interface{})
	order := []string{}
	for _, p := range plans {
		m := p.(map[string]interface{})
		order = append(order, m["file"].(string))
	}
	if strings.Join(order, ",") != "chroniclog.md,aaa-clapmatic.md,family.md" {
		t.Errorf("order = %v", order)
	}
	_, env = get(t, h, "/api/plans/company")
	if env.Data.(map[string]interface{})["file"] != "chroniclog.md" {
		t.Errorf("pillar lookup should return the main plan, got %v", env.Data.(map[string]interface{})["file"])
	}
}

func TestYouTubeTabComesAfterFamily(t *testing.T) {
	yt := "## Metadata\n- **Pillar:** youtube\n\n## Plan\n### y1 · Setup\n- [ ] Pick posts\n"
	h := testServer(t, map[string]string{"youtube.md": yt, "family.md": familyPlan, "aaa-other.md": "## Metadata\n- **Pillar:** other\n\n## Plan\n"})
	_, env := get(t, h, "/api/plans")
	order := []string{}
	for _, p := range env.Data.([]interface{}) {
		order = append(order, p.(map[string]interface{})["pillar"].(string))
	}
	if strings.Join(order, ",") != "family,youtube,other" {
		t.Errorf("order = %v", order)
	}
}
