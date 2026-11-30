package main

// Quick log: notes typed on the page go to brain-capture (folder north-star), where
// /north-star-sync imports them as evidence. Recent notes are read back from the vault.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	maxLogChars   = 2000
	maxLogBody    = 16 << 10
	captureFolder = "north-star"
	pillarPrefix  = "Pillar: " // older notes carried the pillar as a body line
	notesShown    = 10
	excerptChars  = 160
)

// captureClient posts notes to brain-capture's /capture endpoint.
type captureClient struct {
	url  string
	key  string
	http *http.Client
}

// Note is one recent note from the vault's north-star folder.
type Note struct {
	File    string `json:"file"`
	Date    string `json:"date"`
	Title   string `json:"title"`
	Pillar  string `json:"pillar,omitempty"`
	Excerpt string `json:"excerpt"`
	Synced  bool   `json:"synced"`
}

type logRequest struct {
	Text   string `json:"text"`
	Pillar string `json:"pillar"`
}

func decodeLog(r *http.Request) (logRequest, error) {
	var req logRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxLogBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, errors.New("Send JSON like {\"text\": \"…\", \"pillar\": \"health\"}.")
	}
	req.Text, req.Pillar = strings.TrimSpace(req.Text), strings.TrimSpace(req.Pillar)
	switch {
	case req.Text == "":
		return req, errors.New("Write something to log first.")
	case len([]rune(req.Text)) > maxLogChars:
		return req, errors.New("That note is too long. Keep it under 2000 characters.")
	case req.Pillar != "":
		if _, ok := pillarOrder[req.Pillar]; !ok {
			return req, errors.New("Unknown pillar.")
		}
	}
	return req, nil
}

func (s *server) handleLog(w http.ResponseWriter, r *http.Request) {
	req, err := decodeLog(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, envelope{Error: err.Error()})
		return
	}
	if s.capture.key == "" || s.capture.url == "" {
		log.Printf("log: BRAIN_CAPTURE_API_KEY or BRAIN_CAPTURE_URL not set")
		writeJSON(w, http.StatusServiceUnavailable, envelope{Error: "Quick log isn't set up yet: the service has no brain-capture key."})
		return
	}
	file, err := s.capture.send(req.Text, req.Pillar)
	if err != nil {
		log.Printf("log: %v", err)
		writeJSON(w, http.StatusBadGateway, envelope{Error: "Couldn't save the note. brain-capture didn't accept it; try again in a minute."})
		return
	}
	writeJSON(w, http.StatusCreated, envelope{Success: true, Data: map[string]string{"file": file}})
}

// send posts a note; the pillar becomes a frontmatter tag (tags: [capture, north-star, <pillar>]).
func (c captureClient) send(text, pillar string) (string, error) {
	payload := map[string]interface{}{"text": text, "folder": captureFolder}
	if pillar != "" {
		payload["tags"] = []string{pillar}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	if res.StatusCode != http.StatusCreated && res.StatusCode != http.StatusOK {
		return "", errors.New("brain-capture returned " + res.Status + ": " + strings.TrimSpace(string(raw)))
	}
	var out struct {
		File string `json:"file"`
	}
	_ = json.Unmarshal(raw, &out)
	return out.File, nil
}

func (s *server) handleNotes(w http.ResponseWriter, _ *http.Request) {
	notes, err := readNotes(s.notesDir, notesShown)
	if err != nil {
		log.Printf("notes: %v", err)
		writeJSON(w, http.StatusInternalServerError, envelope{Error: "Couldn't read your notes folder."})
		return
	}
	writeJSON(w, http.StatusOK, envelope{Success: true, Data: notes})
}

// readNotes returns the newest notes (filenames start with the capture timestamp, so name order is time order).
func readNotes(dir string, limit int) ([]Note, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	notes := []Note{}
	for _, p := range paths {
		if len(notes) == limit {
			break
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			log.Printf("read %s: %v", p, err)
			continue
		}
		notes = append(notes, parseNote(filepath.Base(p), string(raw)))
	}
	return notes, nil
}

func parseNote(file, md string) Note {
	n := Note{File: file}
	body := md
	if strings.HasPrefix(md, "---\n") {
		if end := strings.Index(md[4:], "\n---"); end >= 0 {
			for _, line := range strings.Split(md[4:4+end], "\n") {
				k, v, _ := strings.Cut(line, ":")
				switch strings.TrimSpace(k) {
				case "date":
					n.Date = strings.TrimSpace(v)
				case "synced":
					n.Synced = strings.TrimSpace(v) != ""
				case "tags":
					n.Pillar = pillarFromTags(v)
				}
			}
			body = md[4+end+4:]
		}
	}
	var rest []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case n.Title == "" && strings.HasPrefix(line, "# "):
			n.Title = strings.TrimPrefix(line, "# ")
		case strings.HasPrefix(line, pillarPrefix): // notes saved before pillars became tags
			if n.Pillar == "" {
				n.Pillar = strings.TrimSpace(strings.TrimPrefix(line, pillarPrefix))
			}
		default:
			rest = append(rest, line)
		}
	}
	// The body usually repeats the title (brain-capture titles from the first sentence); don't show it twice.
	excerpt := strings.Join(rest, " ")
	if t := strings.TrimRight(n.Title, ".!?"); t != "" && strings.HasPrefix(excerpt, t) {
		excerpt = strings.TrimLeft(strings.TrimPrefix(excerpt, t), ".!? ")
	}
	n.Excerpt = truncate(excerpt, excerptChars)
	if n.Title == "" {
		n.Title = strings.TrimSuffix(file, ".md")
	}
	return n
}

// pillarFromTags finds a known pillar in a frontmatter tag list like "[capture, north-star, health]".
func pillarFromTags(list string) string {
	for _, t := range strings.Split(strings.Trim(strings.TrimSpace(list), "[]"), ",") {
		if _, ok := pillarOrder[strings.TrimSpace(t)]; ok {
			return strings.TrimSpace(t)
		}
	}
	return ""
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func newCaptureClient() captureClient {
	return captureClient{
		url:  envOr("BRAIN_CAPTURE_URL", "http://brain-capture.brain-capture.svc.cluster.local:8080/capture"),
		key:  strings.TrimSpace(os.Getenv("BRAIN_CAPTURE_API_KEY")),
		http: &http.Client{Timeout: 10 * time.Second},
	}
}
