package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // TZ works without tzdata in the image
)

var (
	vaultPath  string
	apiKey     string
	litellmURL string
	litellmKey string
	llmModel   string
)

func main() {
	vaultPath = os.Getenv("VAULT_PATH")
	if vaultPath == "" {
		vaultPath = "/vault"
	}

	apiKey = os.Getenv("CAPTURE_API_KEY")
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "CAPTURE_API_KEY not set — all requests will be rejected")
	}

	litellmURL = os.Getenv("LITELLM_URL")
	litellmKey = os.Getenv("LITELLM_API_KEY")
	llmModel = os.Getenv("LLM_MODEL")
	if llmModel == "" {
		llmModel = "ollama/llama3.2:3b"
	}

	allowedFolders = parseAllowedFolders(os.Getenv("CAPTURE_FOLDERS"))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	http.HandleFunc("/health", handleHealth)
	http.HandleFunc("/capture", withAuth(handleCapture))
	http.HandleFunc("/capture/voice", withAuth(handleVoice))

	fmt.Printf("brain-capture listening on :%s, vault=%s\n", port, vaultPath)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

func toSlug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	prev := '-'
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
			prev = c
		} else if prev != '-' {
			b.WriteRune('-')
			prev = '-'
		}
	}
	return strings.Trim(b.String(), "-")
}

func withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || token != apiKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}

func handleCapture(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Text   string   `json:"text"`
		Title  string   `json:"title"`
		Folder string   `json:"folder"`
		Tags   []string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Text == "" {
		http.Error(w, "body must be JSON with a non-empty text field", http.StatusBadRequest)
		return
	}
	extraTags, err := validateTags(req.Tags)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	folder, err := resolveFolder(req.Folder, allowedFolders)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	now := time.Now()

	// Use provided title or first sentence immediately — no LLM wait
	title := req.Title
	if title == "" {
		title = firstSentence(req.Text)
	}

	draftsDir := filepath.Join(vaultPath, folder)
	if err := os.MkdirAll(draftsDir, 0755); err != nil {
		http.Error(w, "failed to create note folder", http.StatusInternalServerError)
		return
	}

	filename := now.Format("2006-01-02-1504") + "-" + toSlug(title) + ".md"
	filePath := filepath.Join(draftsDir, filename)
	tags := captureTags(folder, extraTags)
	noteContent := func(t string) string {
		return fmt.Sprintf("---\ndate: %s\ntags: %s\n---\n\n# %s\n\n%s\n", now.Format("2006-01-02 15:04"), tags, t, req.Text)
	}

	if err := os.WriteFile(filePath, []byte(noteContent(title)), 0644); err != nil {
		http.Error(w, "failed to write file", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"file": filename})

	// Refine title with LLM in background (retried if the LLM is down) — no blocking
	if req.Title == "" {
		go refineTitle(filePath, noteContent(title), req.Text, currentLLM(), func(t string) (string, string) {
			return filepath.Join(draftsDir, now.Format("2006-01-02-1504")+"-"+toSlug(t)+".md"), noteContent(t)
		})
	}
}

func handleVoice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseMultipartForm(64 << 20); err != nil {
		http.Error(w, "failed to parse form", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("audio")
	if err != nil {
		http.Error(w, "audio field required", http.StatusBadRequest)
		return
	}
	defer file.Close()

	folder, err := resolveFolder(r.FormValue("folder"), allowedFolders)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ext := filepath.Ext(header.Filename)
	if ext == "" {
		ext = ".m4a"
	}

	now := time.Now()
	filename := voiceFilename(now.Format("2006-01-02-1504"), folder, ext)

	attachmentsDir := filepath.Join(vaultPath, "Attachments")
	if err := os.MkdirAll(attachmentsDir, 0755); err != nil {
		http.Error(w, "failed to create attachments dir", http.StatusInternalServerError)
		return
	}

	dst, err := os.Create(filepath.Join(attachmentsDir, filename))
	if err != nil {
		http.Error(w, "failed to create file", http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		http.Error(w, "failed to save file", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"file": filename})
}
