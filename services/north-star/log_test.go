package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type captured struct {
	auth string
	body map[string]interface{}
}

// fakeCapture stands in for brain-capture and records what it was sent.
func fakeCapture(t *testing.T, status int) (*httptest.Server, *captured) {
	t.Helper()
	got := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.auth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got.body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"file":"2026-11-30-0900-walked.md"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func logServer(t *testing.T, captureURL, captureKey string) (http.Handler, string) {
	t.Helper()
	notes := t.TempDir()
	now := func() time.Time { return time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local) }
	return newMux(&server{planDir: t.TempDir(), notesDir: notes, now: now, apiKey: testKey,
		capture: captureClient{url: captureURL, key: captureKey, http: &http.Client{Timeout: time.Second}}}), notes
}

func post(t *testing.T, h http.Handler, path, body, auth string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	h.ServeHTTP(rec, req)
	var env envelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return rec, env
}

func TestLogForwardsToBrainCapture(t *testing.T) {
	fake, got := fakeCapture(t, http.StatusCreated)
	h, _ := logServer(t, fake.URL, "capture-key")
	rec, env := post(t, h, "/api/log", `{"text":"  Walked 10 min after dinner  ","pillar":"health"}`, "Bearer "+testKey)
	if rec.Code != http.StatusCreated || !env.Success {
		t.Fatalf("status %d env %+v", rec.Code, env)
	}
	if got.auth != "Bearer capture-key" {
		t.Errorf("auth sent to brain-capture = %q", got.auth)
	}
	if got.body["folder"] != "north-star" {
		t.Errorf("folder = %q", got.body["folder"])
	}
	if got.body["text"] != "Walked 10 min after dinner" {
		t.Errorf("text = %q", got.body["text"])
	}
	if tags, _ := got.body["tags"].([]interface{}); len(tags) != 1 || tags[0] != "health" {
		t.Errorf("tags = %v", got.body["tags"])
	}
}

func TestLogWithoutPillarSendsTextAsIs(t *testing.T) {
	fake, got := fakeCapture(t, http.StatusCreated)
	h, _ := logServer(t, fake.URL, "capture-key")
	if rec, _ := post(t, h, "/api/log", `{"text":"Booked the cert exam"}`, "Bearer "+testKey); rec.Code != http.StatusCreated {
		t.Fatalf("status %d", rec.Code)
	}
	if got.body["text"] != "Booked the cert exam" {
		t.Errorf("text = %q", got.body["text"])
	}
	if _, ok := got.body["tags"]; ok {
		t.Errorf("tags sent without a pillar: %v", got.body["tags"])
	}
}

func TestLogRejectsBadInput(t *testing.T) {
	fake, got := fakeCapture(t, http.StatusCreated)
	h, _ := logServer(t, fake.URL, "capture-key")
	cases := map[string]string{
		"empty text":    `{"text":"   "}`,
		"not json":      `text=hi`,
		"unknown field": `{"text":"hi","folder":"../etc"}`,
		"bad pillar":    `{"text":"hi","pillar":"space"}`,
		"too long":      `{"text":"` + strings.Repeat("a", maxLogChars+1) + `"}`,
	}
	for name, body := range cases {
		if rec, env := post(t, h, "/api/log", body, "Bearer "+testKey); rec.Code != http.StatusBadRequest || env.Error == "" {
			t.Errorf("%s: status %d env %+v", name, rec.Code, env)
		}
	}
	if got.body != nil {
		t.Errorf("bad input reached brain-capture: %v", got.body)
	}
}

func TestLogNeedsKey(t *testing.T) {
	fake, got := fakeCapture(t, http.StatusCreated)
	h, _ := logServer(t, fake.URL, "capture-key")
	if rec, _ := post(t, h, "/api/log", `{"text":"hi"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("status %d", rec.Code)
	}
	if got.body != nil {
		t.Errorf("unauthorised request reached brain-capture")
	}
}

func TestLogReportsBrainCaptureFailure(t *testing.T) {
	fake, _ := fakeCapture(t, http.StatusInternalServerError)
	h, _ := logServer(t, fake.URL, "capture-key")
	if rec, env := post(t, h, "/api/log", `{"text":"hi"}`, "Bearer "+testKey); rec.Code != http.StatusBadGateway || env.Error == "" {
		t.Errorf("status %d env %+v", rec.Code, env)
	}
	h, _ = logServer(t, "http://127.0.0.1:1", "capture-key")
	if rec, _ := post(t, h, "/api/log", `{"text":"hi"}`, "Bearer "+testKey); rec.Code != http.StatusBadGateway {
		t.Errorf("unreachable: status %d", rec.Code)
	}
}

func TestLogUnavailableWithoutCaptureKey(t *testing.T) {
	fake, got := fakeCapture(t, http.StatusCreated)
	h, _ := logServer(t, fake.URL, "")
	if rec, env := post(t, h, "/api/log", `{"text":"hi"}`, "Bearer "+testKey); rec.Code != http.StatusServiceUnavailable || env.Error == "" {
		t.Errorf("status %d env %+v", rec.Code, env)
	}
	if got.body != nil {
		t.Errorf("request sent without a capture key")
	}
}

func TestNotesListsNewestFirst(t *testing.T) {
	h, notes := logServer(t, "http://unused", "k")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(notes, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("2026-11-29-2100-walked.md", "---\ndate: 2026-11-29 21:00\nsynced: 2026-11-30\ntags: [capture, north-star]\n---\n\n# Walked after dinner\n\nWalked after dinner. 10 min.\n\nPillar: health\n")
	write("2026-11-30-0815-cert.md", "---\ndate: 2026-11-30 08:15\ntags: [capture, north-star, career]\n---\n\n# Looked up the cert\n\nFound the Claude cert page.\n")
	write("README.txt", "ignored")
	rec, env := getWithAuth(t, h, "/api/notes", "Bearer "+testKey)
	if rec.Code != http.StatusOK || !env.Success {
		t.Fatalf("status %d env %+v", rec.Code, env)
	}
	list := env.Data.([]interface{})
	if len(list) != 2 {
		t.Fatalf("notes = %v", list)
	}
	first, second := list[0].(map[string]interface{}), list[1].(map[string]interface{})
	if first["title"] != "Looked up the cert" || first["synced"] != false || first["date"] != "2026-11-30 08:15" || first["pillar"] != "career" {
		t.Errorf("first = %v", first)
	}
	if second["synced"] != true || second["excerpt"] != "10 min." || second["pillar"] != "health" {
		t.Errorf("second = %v", second)
	}
	if rec, _ := getWithAuth(t, h, "/api/notes", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("notes without key: status %d", rec.Code)
	}
}

func TestNotesEmptyWhenFolderMissing(t *testing.T) {
	h := newMux(&server{planDir: t.TempDir(), notesDir: filepath.Join(t.TempDir(), "missing"), now: time.Now, apiKey: testKey})
	rec, env := getWithAuth(t, h, "/api/notes", "Bearer "+testKey)
	if rec.Code != http.StatusOK || len(env.Data.([]interface{})) != 0 {
		t.Errorf("status %d data %v", rec.Code, env.Data)
	}
}
