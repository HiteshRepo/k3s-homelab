package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testKey = "secret"

type testApp struct {
	store *store
	mux   *http.ServeMux
	vault string
}

func newTestApp(t *testing.T) testApp {
	t.Helper()
	db, err := openDB(filepath.Join(t.TempDir(), "study.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := newStore(db)
	if err := s.migrate(); err != nil {
		t.Fatal(err)
	}
	vault := t.TempDir()
	h := newHandler(s, newWorker(s, "", "", vault), testKey)
	mux := http.NewServeMux()
	h.register(mux)
	return testApp{store: s, mux: mux, vault: vault}
}

func (a testApp) post(t *testing.T, path, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("X-Api-Key", key)
	}
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, req)
	return rec
}

func (a testApp) get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

type importResp struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Created bool   `json:"created"`
}

func mustImport(t *testing.T, a testApp, body string) importResp {
	t.Helper()
	rec := a.post(t, "/api/topics/import", body, testKey)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("import: got %d %s", rec.Code, rec.Body.String())
	}
	var r importResp
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestImportCreatesReadyTopicWithDocAndVaultCopy(t *testing.T) {
	a := newTestApp(t)
	r := mustImport(t, a, `{"title":"AI Fundamentals","content":"# AI Fundamentals\n\nHello."}`)
	if !r.Created || r.Status != "ready" {
		t.Fatalf("got %+v, want created ready", r)
	}
	topic, err := a.store.getTopic(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if topic.Status != StatusReady || topic.Tier != TierFree {
		t.Fatalf("topic %+v: want ready, free tier by default", topic)
	}
	doc, err := a.store.latestDoc(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Content != "# AI Fundamentals\n\nHello." || doc.ModelUsed != "import:manual" {
		t.Fatalf("doc %+v", doc)
	}
	got, err := os.ReadFile(filepath.Join(a.vault, "study", "topics", "ai-fundamentals.md"))
	if err != nil || string(got) != doc.Content {
		t.Fatalf("vault copy: %q %v", got, err)
	}
}

func TestImportLessonUnderParentKeepsOrderAndSource(t *testing.T) {
	a := newTestApp(t)
	course := mustImport(t, a, `{"title":"Course","content":"# Course"}`)
	one := mustImport(t, a, `{"title":"1.1 Tokens","content":"# Tokens","parent_id":"`+course.ID+`","source":"claude-code","tier":"paid"}`)
	mustImport(t, a, `{"title":"1.2 Embeddings","content":"# Embeddings","parent_id":"`+course.ID+`"}`)

	kids, err := a.store.listChildren(course.ID)
	if err != nil || len(kids) != 2 || kids[0].Title != "1.1 Tokens" || kids[1].Title != "1.2 Embeddings" {
		t.Fatalf("children %+v %v", kids, err)
	}
	if kids[0].Tier != TierPaid {
		t.Fatalf("tier %s, want paid", kids[0].Tier)
	}
	doc, _ := a.store.latestDoc(one.ID)
	if doc.ModelUsed != "import:claude-code" {
		t.Fatalf("model_used %q, want the source", doc.ModelUsed)
	}
}

func TestReimportUpdatesTheSameTopic(t *testing.T) {
	a := newTestApp(t)
	first := mustImport(t, a, `{"title":"Tokens","content":"v1"}`)
	second := mustImport(t, a, `{"title":"Tokens","content":"v2"}`)
	if second.ID != first.ID || second.Created {
		t.Fatalf("second import %+v, want same id %s and created=false", second, first.ID)
	}
	doc, _ := a.store.latestDoc(first.ID)
	if doc.Content != "v2" {
		t.Fatalf("latest doc %q, want v2", doc.Content)
	}
	ready, _ := a.store.listByStatus(StatusReady)
	if len(ready) != 1 {
		t.Fatalf("%d ready topics, want 1", len(ready))
	}
}

func TestReimportReplacesAFailedGeneratedTopic(t *testing.T) {
	a := newTestApp(t)
	gen, _ := a.store.createTopic("Tokens", TierFree)
	_ = a.store.updateStatus(gen.ID, StatusFailed)
	r := mustImport(t, a, `{"title":"Tokens","content":"written by hand"}`)
	got, _ := a.store.getTopic(r.ID)
	if r.ID != gen.ID || got.Status != StatusReady {
		t.Fatalf("got %+v status %s, want the failed topic made ready", r, got.Status)
	}
}

func TestImportRejectsBadInput(t *testing.T) {
	a := newTestApp(t)
	cases := map[string]string{
		"no title":        `{"content":"x"}`,
		"no content":      `{"title":"T","content":"  "}`,
		"newline title":   `{"title":"a\nb","content":"x"}`,
		"long title":      `{"title":"` + strings.Repeat("a", 201) + `","content":"x"}`,
		"bad tier":        `{"title":"T","content":"x","tier":"gold"}`,
		"unknown parent":  `{"title":"T","content":"x","parent_id":"nope"}`,
		"bad source":      `{"title":"T","content":"x","source":"<script>"}`,
		"symbol title":    `{"title":"???","content":"x"}`,
		"unknown field":   `{"title":"T","content":"x","extra":1}`,
		"not json":        `title=T`,
		"content too big": `{"title":"T","content":"` + strings.Repeat("a", maxImportContent+1) + `"}`,
	}
	for name, body := range cases {
		if rec := a.post(t, "/api/topics/import", body, testKey); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, rec.Code)
		}
	}
	if ready, _ := a.store.listByStatus(StatusReady); len(ready) != 0 {
		t.Fatalf("bad input created %d topics", len(ready))
	}
}

func TestImportNeedsTheKey(t *testing.T) {
	a := newTestApp(t)
	if rec := a.post(t, "/api/topics/import", `{"title":"T","content":"x"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", rec.Code)
	}
}

func TestIndexHidesLessonsAndTopicPageLinksThem(t *testing.T) {
	a := newTestApp(t)
	course := mustImport(t, a, `{"title":"The Course","content":"# Course"}`)
	lesson := mustImport(t, a, `{"title":"Lesson One","content":"# One","parent_id":"`+course.ID+`"}`)

	index := a.get(t, "/").Body.String()
	if !strings.Contains(index, "The Course") || strings.Contains(index, "Lesson One") {
		t.Fatalf("index should list the course but not its lessons")
	}

	coursePage := a.get(t, "/topics/"+course.ID).Body.String()
	if !strings.Contains(coursePage, "Lessons") || !strings.Contains(coursePage, "Lesson One") {
		t.Fatalf("course page should list lessons")
	}
	if strings.Contains(coursePage, "Regenerate with Claude") {
		t.Fatalf("imported docs should not offer regenerate")
	}

	lessonPage := a.get(t, "/topics/"+lesson.ID).Body.String()
	if !strings.Contains(lessonPage, `href="/topics/`+course.ID+`"`) {
		t.Fatalf("lesson page should link back to its course")
	}
}

func TestCoursePageListsLessonsInOrderAndLessonsLinkPrevNext(t *testing.T) {
	a := newTestApp(t)
	course := mustImport(t, a, `{"title":"The Course","content":"# Course"}`)
	var ids []string
	for _, title := range []string{"1.1 First", "1.2 Second", "1.3 Third"} {
		ids = append(ids, mustImport(t, a, `{"title":"`+title+`","content":"# x","parent_id":"`+course.ID+`"}`).ID)
	}

	page := a.get(t, "/topics/"+course.ID).Body.String()
	if !strings.Contains(page, `class="lesson-list"`) || strings.Contains(page, `class="prereq-pill`) {
		t.Fatalf("course page should list lessons one per row, not as pills")
	}
	first, second, third := strings.Index(page, "1.1 First"), strings.Index(page, "1.2 Second"), strings.Index(page, "1.3 Third")
	if first < 0 || !(first < second && second < third) {
		t.Fatalf("lessons out of order: %d %d %d", first, second, third)
	}

	cases := []struct {
		name       string
		id         string
		prev, next string // "" means the link must be absent
	}{
		{"first lesson", ids[0], "", ids[1]},
		{"middle lesson", ids[1], ids[0], ids[2]},
		{"last lesson", ids[2], ids[1], ""},
	}
	for _, c := range cases {
		body := a.get(t, "/topics/"+c.id).Body.String()
		for rel, want := range map[string]string{"prev": c.prev, "next": c.next} {
			has := strings.Contains(body, `rel="`+rel+`"`)
			if want == "" && has {
				t.Errorf("%s: unexpected %s link", c.name, rel)
			}
			if want != "" && !strings.Contains(body, `href="/topics/`+want+`" rel="`+rel+`"`) {
				t.Errorf("%s: missing %s link to %s", c.name, rel, want)
			}
		}
	}
}

func TestGeneratedTopicsKeepPrerequisitesAndRegenerate(t *testing.T) {
	a := newTestApp(t)
	root, _ := a.store.createTopic("RBAC", TierFree)
	child, _ := a.store.createChildTopic("Roles", TierFree, root.ID)
	for _, id := range []string{root.ID, child.ID} {
		_ = a.store.createDoc(id, "# doc", modelFree)
		_ = a.store.updateStatus(id, StatusReady)
	}
	page := a.get(t, "/topics/"+root.ID).Body.String()
	if !strings.Contains(page, "Prerequisites") || !strings.Contains(page, "Regenerate with Claude") {
		t.Fatalf("generated topic page lost prerequisites label or regenerate button")
	}
}

func TestImportRefusesATopicTheWorkerOwns(t *testing.T) {
	a := newTestApp(t)
	for _, st := range []Status{StatusQueued, StatusDecomposed, StatusGenerating} {
		title := "Busy " + string(st)
		gen, _ := a.store.createTopic(title, TierFree)
		_ = a.store.updateStatus(gen.ID, st)
		rec := a.post(t, "/api/topics/import", `{"title":"`+title+`","content":"x"}`, testKey)
		if rec.Code != http.StatusConflict {
			t.Errorf("%s: got %d, want 409", st, rec.Code)
		}
		if _, err := a.store.latestDoc(gen.ID); err == nil {
			t.Errorf("%s: a doc was saved despite the conflict", st)
		}
	}
}

func TestLessonsWithTheSameTitleKeepSeparateVaultFiles(t *testing.T) {
	a := newTestApp(t)
	c1 := mustImport(t, a, `{"title":"Course A","content":"# A"}`)
	c2 := mustImport(t, a, `{"title":"Course B","content":"# B"}`)
	mustImport(t, a, `{"title":"Introduction","content":"intro A","parent_id":"`+c1.ID+`"}`)
	mustImport(t, a, `{"title":"Introduction","content":"intro B","parent_id":"`+c2.ID+`"}`)
	dir := filepath.Join(a.vault, "study", "topics")
	for file, want := range map[string]string{"course-a-introduction.md": "intro A", "course-b-introduction.md": "intro B"} {
		got, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || string(got) != want {
			t.Errorf("%s: %q %v, want %q", file, got, err, want)
		}
	}
}

func TestArchivingALessonMovesItsVaultFile(t *testing.T) {
	a := newTestApp(t)
	c := mustImport(t, a, `{"title":"Course","content":"# C"}`)
	l := mustImport(t, a, `{"title":"Tokens","content":"t","parent_id":"`+c.ID+`"}`)
	if rec := a.post(t, "/api/topics/"+l.ID+"/archive", "", testKey); rec.Code != http.StatusSeeOther {
		t.Fatalf("archive: got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(a.vault, "study", "archived", "course-tokens.md")); err != nil {
		t.Fatalf("archived vault file missing: %v", err)
	}
}

func TestRegenerateIsRefusedForImportedDocs(t *testing.T) {
	a := newTestApp(t)
	r := mustImport(t, a, `{"title":"Tokens","content":"hand written"}`)
	if rec := a.post(t, "/api/topics/"+r.ID+"/regenerate", "", testKey); rec.Code != http.StatusConflict {
		t.Fatalf("got %d, want 409", rec.Code)
	}
	doc, _ := a.store.latestDoc(r.ID)
	if doc.Content != "hand written" {
		t.Fatalf("doc changed to %q", doc.Content)
	}
}
