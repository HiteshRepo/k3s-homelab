package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveFolder(t *testing.T) {
	allowed := parseAllowedFolders("north-star, journal")
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "drafts", false},
		{"north-star", "north-star", false},
		{"  journal ", "journal", false},
		{"startup-ideas", "", true},
		{"../etc", "", true},
		{"north-star/../..", "", true},
	}
	for _, c := range cases {
		got, err := resolveFolder(c.in, allowed)
		if (err != nil) != c.wantErr {
			t.Fatalf("resolveFolder(%q) err=%v, wantErr=%v", c.in, err, c.wantErr)
		}
		if got != c.want {
			t.Fatalf("resolveFolder(%q)=%q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseAllowedFoldersDefault(t *testing.T) {
	allowed := parseAllowedFolders("")
	if !allowed["north-star"] || len(allowed) != 1 {
		t.Fatalf("default allowed folders = %v, want only north-star", allowed)
	}
}

func TestVoiceFilename(t *testing.T) {
	if got := voiceFilename("2026-11-30-2105", "", ".m4a"); got != "2026-11-30-2105-voice.m4a" {
		t.Fatalf("no folder: got %q", got)
	}
	if got := voiceFilename("2026-11-30-2105", "north-star", ".m4a"); got != "2026-11-30-2105-voice@north-star.m4a" {
		t.Fatalf("with folder: got %q", got)
	}
}

func TestHandleCaptureWritesToFolder(t *testing.T) {
	vaultPath = t.TempDir()
	litellmURL = ""
	allowedFolders = parseAllowedFolders("north-star")

	body := `{"text":"Walked 20 minutes after dinner. Sugar 112.","folder":"north-star"}`
	rec := httptest.NewRecorder()
	handleCapture(rec, httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader(body)))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	files, _ := filepath.Glob(filepath.Join(vaultPath, "north-star", "*.md"))
	if len(files) != 1 {
		t.Fatalf("expected 1 note in north-star/, got %v", files)
	}
	content, _ := os.ReadFile(files[0])
	if !strings.Contains(string(content), "tags: [capture, north-star]") {
		t.Fatalf("missing folder tag in note:\n%s", content)
	}
}

func TestHandleCaptureRejectsUnknownFolder(t *testing.T) {
	vaultPath = t.TempDir()
	allowedFolders = parseAllowedFolders("north-star")

	rec := httptest.NewRecorder()
	handleCapture(rec, httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader(`{"text":"hi","folder":"../x"}`)))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", rec.Code)
	}
}

func TestHandleCaptureDefaultsToDrafts(t *testing.T) {
	vaultPath = t.TempDir()
	litellmURL = ""
	allowedFolders = parseAllowedFolders("north-star")

	rec := httptest.NewRecorder()
	handleCapture(rec, httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader(`{"text":"Plain idea."}`)))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d", rec.Code)
	}
	files, _ := filepath.Glob(filepath.Join(vaultPath, "drafts", "*.md"))
	if len(files) != 1 {
		t.Fatalf("expected 1 note in drafts/, got %v", files)
	}
	content, _ := os.ReadFile(files[0])
	if !strings.Contains(string(content), "tags: [capture]\n") {
		t.Fatalf("drafts note should keep plain capture tag:\n%s", content)
	}
}

func TestFirstSentenceStopsAtLineBreak(t *testing.T) {
	cases := map[string]string{
		"testing 1\n\nPillar: company":             "testing 1",
		"Walked 10 min. Sugar 112\nPillar: health": "Walked 10 min",
		"  \n\nBooked the exam\nmore":              "Booked the exam",
		"no punctuation at all":                    "no punctuation at all",
		strings.Repeat("a", 80):                    strings.Repeat("a", 60),
		"I have deployed chroniclog and I shall update the notes regarding this": "I have deployed chroniclog and I shall update the notes",
	}
	for in, want := range cases {
		if got := firstSentence(in); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCaptureTagsAddsExtras(t *testing.T) {
	if got := captureTags("north-star", []string{"company", "north-star"}); got != "[capture, north-star, company]" {
		t.Fatalf("got %q", got)
	}
	if got := captureTags("drafts", nil); got != "[capture]" {
		t.Fatalf("got %q", got)
	}
}

func TestValidateTags(t *testing.T) {
	if got, err := validateTags([]string{" company ", "health"}); err != nil || strings.Join(got, ",") != "company,health" {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range [][]string{{"Company"}, {"a b"}, {"../x"}, {""}, {"x]"}, {strings.Repeat("a", 33)}, {"a", "b", "c", "d", "e", "f"}} {
		if _, err := validateTags(bad); err == nil {
			t.Errorf("validateTags(%q) accepted", bad)
		}
	}
}

func TestHandleCaptureAddsTags(t *testing.T) {
	vaultPath = t.TempDir()
	litellmURL = ""
	allowedFolders = parseAllowedFolders("north-star")
	body := `{"text":"Deployed chroniclog","folder":"north-star","tags":["company"]}`
	rec := httptest.NewRecorder()
	handleCapture(rec, httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	files, _ := filepath.Glob(filepath.Join(vaultPath, "north-star", "*.md"))
	content, _ := os.ReadFile(files[0])
	if !strings.Contains(string(content), "tags: [capture, north-star, company]\n") {
		t.Fatalf("note:\n%s", content)
	}
	rec = httptest.NewRecorder()
	handleCapture(rec, httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader(`{"text":"x","tags":["Bad Tag"]}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad tag status=%d", rec.Code)
	}
}

// fakeLLM fails the first `failures` calls, then answers with title.
func fakeLLM(t *testing.T, failures int32, title string) *int32 {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) <= failures {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":"{\"title\": \"%s\"}"}}]}`, title)
	}))
	t.Cleanup(srv.Close)
	litellmURL, litellmKey = srv.URL, "k"
	t.Cleanup(func() { litellmURL, litellmKey = "", "" })
	return &calls
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestTitleRetriesUntilLLMAnswers(t *testing.T) {
	vaultPath = t.TempDir()
	allowedFolders = parseAllowedFolders("north-star")
	titleRetryDelays = []time.Duration{0, time.Millisecond, time.Millisecond}
	calls := fakeLLM(t, 2, "Deployed ChronicLog")
	rec := httptest.NewRecorder()
	handleCapture(rec, httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader(`{"text":"I have deployed chroniclog today","folder":"north-star","tags":["company"]}`)))
	dir := filepath.Join(vaultPath, "north-star")
	waitFor(t, func() bool {
		files, _ := filepath.Glob(filepath.Join(dir, "*-deployed-chroniclog.md"))
		return len(files) == 1
	})
	files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	if len(files) != 1 || atomic.LoadInt32(calls) != 3 {
		t.Fatalf("files %v, calls %d", files, atomic.LoadInt32(calls))
	}
	content, _ := os.ReadFile(files[0])
	if !strings.Contains(string(content), "# Deployed ChronicLog\n") || !strings.Contains(string(content), "tags: [capture, north-star, company]") {
		t.Fatalf("note:\n%s", content)
	}
}

func TestTitleRetryLeavesEditedNoteAlone(t *testing.T) {
	vaultPath = t.TempDir()
	allowedFolders = parseAllowedFolders("north-star")
	titleRetryDelays = []time.Duration{30 * time.Millisecond}
	calls := fakeLLM(t, 0, "Better Title")
	rec := httptest.NewRecorder()
	handleCapture(rec, httptest.NewRequest(http.MethodPost, "/capture", strings.NewReader(`{"text":"Original note","folder":"north-star"}`)))
	files, _ := filepath.Glob(filepath.Join(vaultPath, "north-star", "*.md"))
	edited := "---\ndate: x\nsynced: 2026-11-30\n---\n\n# Original note\n\nOriginal note\n"
	if err := os.WriteFile(files[0], []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := atomic.LoadInt32(calls); n != 0 {
		t.Errorf("LLM called %d times for an edited note", n)
	}
	after, _ := filepath.Glob(filepath.Join(vaultPath, "north-star", "*.md"))
	got, _ := os.ReadFile(after[0])
	if len(after) != 1 || after[0] != files[0] || string(got) != edited {
		t.Fatalf("edited note was replaced: %v\n%s", after, got)
	}
}
