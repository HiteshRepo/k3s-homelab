package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	}
	for in, want := range cases {
		if got := firstSentence(in); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", in, got, want)
		}
	}
}
