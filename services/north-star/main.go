// north-star serves the North Star page: each pillar's goal, milestones and current steps,
// read from plan files that /north-star-sync copies into the second-brain vault.
//
// Env: VAULT_PATH (default /vault), PLAN_DIR (default north-star-plan, relative to the vault), PORT (default 8080),
// NORTH_STAR_API_KEY (required for /api/*; without it every API request is rejected),
// NOTES_DIR (default north-star, relative to the vault), VISION_DIR (default north-star-vision, relative to the vault), BRAIN_CAPTURE_URL, BRAIN_CAPTURE_API_KEY (Quick log).
package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // TZ works without tzdata in the image
)

//go:embed web
var webFiles embed.FS

// pillarOrder fixes the tab order; unknown pillars sort after these, alphabetically.
var pillarOrder = map[string]int{"company": 0, "career": 1, "health": 2, "family": 3, "youtube": 4}

type envelope struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data"`
	Error   string      `json:"error,omitempty"`
	Skipped []string    `json:"skipped,omitempty"`
}

type server struct {
	planDir   string
	notesDir  string
	visionDir string
	now       func() time.Time
	apiKey    string
	capture   captureClient
}

// loadPlans parses every *.md in the plan folder. Files that fail to parse are reported, not fatal.
func (s *server) loadPlans() ([]Plan, []string, error) {
	paths, err := filepath.Glob(filepath.Join(s.planDir, "*.md"))
	if err != nil {
		return nil, nil, err
	}
	plans, skipped, now := []Plan{}, []string{}, s.now()
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			log.Printf("read %s: %v", path, err)
			skipped = append(skipped, filepath.Base(path))
			continue
		}
		p, err := ParsePlan(string(raw), filepath.Base(path))
		if err != nil {
			log.Printf("parse: %v", err)
			skipped = append(skipped, filepath.Base(path))
			continue
		}
		plans = append(plans, WithStatus(p, now))
	}
	plans = markSides(plans)
	// Pillar order first; within a pillar the main plan comes before side bets.
	sort.SliceStable(plans, func(i, j int) bool {
		if ri, rj := rank(plans[i].Pillar), rank(plans[j].Pillar); ri != rj {
			return ri < rj
		}
		return !plans[i].Side && plans[j].Side
	})
	return plans, skipped, nil
}

// markSides returns a copy of plans with Side set. A plan alone on its pillar is that pillar's main
// plan. When a pillar has several, the main one is the first whose Role starts with "Main", else
// the first with no Role, else the first; the rest are side bets (a slow cook, a mini stride…).
func markSides(plans []Plan) []Plan {
	out := make([]Plan, len(plans))
	copy(out, plans)
	score := func(p Plan) int {
		switch {
		case strings.HasPrefix(strings.ToLower(p.Role), "main"):
			return 2
		case p.Role == "":
			return 1
		}
		return 0
	}
	main := map[string]int{}
	for i, p := range out {
		if j, seen := main[p.Pillar]; !seen || score(p) > score(out[j]) {
			main[p.Pillar] = i
		}
	}
	for i := range out {
		out[i].Side = main[out[i].Pillar] != i
	}
	return out
}

func rank(pillar string) string {
	if n, ok := pillarOrder[pillar]; ok {
		return string(rune('0' + n))
	}
	return "9" + pillar
}

func writeJSON(w http.ResponseWriter, status int, body envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func (s *server) handlePlans(w http.ResponseWriter, _ *http.Request) {
	plans, skipped, err := s.loadPlans()
	if err != nil {
		log.Printf("load plans: %v", err)
		writeJSON(w, http.StatusInternalServerError, envelope{Error: "Couldn't read the plan folder."})
		return
	}
	writeJSON(w, http.StatusOK, envelope{Success: true, Data: plans, Skipped: skipped})
}

func (s *server) handlePlan(w http.ResponseWriter, r *http.Request) {
	pillar := r.PathValue("pillar")
	plans, _, err := s.loadPlans()
	if err != nil {
		log.Printf("load plans: %v", err)
		writeJSON(w, http.StatusInternalServerError, envelope{Error: "Couldn't read the plan folder."})
		return
	}
	for _, p := range plans {
		if p.Pillar == pillar {
			writeJSON(w, http.StatusOK, envelope{Success: true, Data: p})
			return
		}
	}
	writeJSON(w, http.StatusNotFound, envelope{Error: "No plan for that pillar."})
}

// requireKey allows a request only with "Authorization: Bearer <apiKey>". An empty apiKey rejects everything.
func (s *server) requireKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || s.apiKey == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.apiKey)) != 1 {
			writeJSON(w, http.StatusUnauthorized, envelope{Error: "API key missing or wrong."})
			return
		}
		next(w, r)
	}
}

// securityHeaders keeps the page self-contained: no third-party scripts, styles or frames.
// blob: images are the vision photo, fetched with the API key and shown from an object URL.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}

func newMux(s *server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/plans", s.requireKey(s.handlePlans))
	mux.HandleFunc("GET /api/plans/{pillar}", s.requireKey(s.handlePlan))
	mux.HandleFunc("GET /api/notes", s.requireKey(s.handleNotes))
	mux.HandleFunc("POST /api/log", s.requireKey(s.handleLog))
	mux.HandleFunc("GET /api/vision", s.requireKey(s.handleVision))
	mux.HandleFunc("GET /api/vision/photo", s.requireKey(s.handleVisionPhoto))
	static, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatalf("embedded web files: %v", err)
	}
	files := http.FileServer(http.FS(static))
	// no-cache: browsers and Cloudflare must revalidate, so a new deploy shows up right away.
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))
	return securityHeaders(mux)
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	vault := envOr("VAULT_PATH", "/vault")
	planDir := filepath.Join(vault, filepath.Clean("/"+envOr("PLAN_DIR", "north-star-plan")))
	notesDir := filepath.Join(vault, filepath.Clean("/"+envOr("NOTES_DIR", captureFolder)))
	visionDir := filepath.Join(vault, filepath.Clean("/"+envOr("VISION_DIR", "north-star-vision")))
	if _, err := os.Stat(planDir); err != nil {
		log.Printf("warning: plan folder %s not readable yet: %v", planDir, err)
	}
	apiKey := strings.TrimSpace(os.Getenv("NORTH_STAR_API_KEY"))
	if apiKey == "" {
		log.Printf("warning: NORTH_STAR_API_KEY not set — every API request will be rejected")
	}
	capture := newCaptureClient()
	if capture.key == "" {
		log.Printf("warning: BRAIN_CAPTURE_API_KEY not set — Quick log is off")
	}
	addr := ":" + envOr("PORT", "8080")
	srv := &http.Server{
		Addr:              addr,
		Handler:           newMux(&server{planDir: planDir, notesDir: notesDir, visionDir: visionDir, now: time.Now, apiKey: apiKey, capture: capture}),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	log.Printf("north-star listening on %s, plans from %s", addr, planDir)
	log.Fatal(srv.ListenAndServe())
}
