// north-star serves the North Star page: each pillar's goal, milestones and current steps,
// read from plan files that /north-star-sync copies into the second-brain vault.
//
// Env: VAULT_PATH (default /vault), PLAN_DIR (default north-star-plan, relative to the vault), PORT (default 8080).
package main

import (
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
)

//go:embed web
var webFiles embed.FS

// pillarOrder fixes the tab order; unknown pillars sort after these, alphabetically.
var pillarOrder = map[string]int{"company": 0, "career": 1, "health": 2, "family": 3}

type envelope struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data"`
	Error   string      `json:"error,omitempty"`
	Skipped []string    `json:"skipped,omitempty"`
}

type server struct {
	planDir string
	now     func() time.Time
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
	sort.SliceStable(plans, func(i, j int) bool { return rank(plans[i].Pillar) < rank(plans[j].Pillar) })
	return plans, skipped, nil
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

// securityHeaders keeps the page self-contained: no third-party scripts, styles or frames.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}

func newMux(s *server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/plans", s.handlePlans)
	mux.HandleFunc("GET /api/plans/{pillar}", s.handlePlan)
	static, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatalf("embedded web files: %v", err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(static)))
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
	if _, err := os.Stat(planDir); err != nil {
		log.Printf("warning: plan folder %s not readable yet: %v", planDir, err)
	}
	addr := ":" + envOr("PORT", "8080")
	srv := &http.Server{
		Addr:              addr,
		Handler:           newMux(&server{planDir: planDir, now: time.Now}),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	log.Printf("north-star listening on %s, plans from %s", addr, planDir)
	log.Fatal(srv.ListenAndServe())
}
