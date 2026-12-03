package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Import lets a finished doc be saved as-is, skipping LLM generation. Used for courses
// written elsewhere (e.g. in Claude Code): a parent topic for the course, one child per lesson.

const (
	maxImportBody    = 1 << 20   // whole request
	maxImportContent = 512 << 10 // markdown content
	maxImportTitle   = 200
	importPrefix     = "import:" // docs.model_used for imported docs, e.g. "import:claude-code"
	defaultSource    = "manual"
)

var reSource = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._()-]{0,39}$`)

// isImported reports whether a doc's model_used marks it as imported rather than generated.
func isImported(modelUsed string) bool { return strings.HasPrefix(modelUsed, importPrefix) }

type importRequest struct {
	Title    string `json:"title"`
	Content  string `json:"content"`
	ParentID string `json:"parent_id"`
	Tier     Tier   `json:"tier"`
	Source   string `json:"source"`
}

var (
	errBadImport = errors.New("bad import")
	errBusy      = errors.New("a topic with this title is queued or being generated; retry once it finishes")
)

// vaultTitle is the name a topic's vault copy is written under. Imported lessons get their
// course's title in front, so "Introduction" in two courses doesn't land on one file.
func vaultTitle(t Topic, parent *Topic) string {
	if parent == nil {
		return t.Title
	}
	return parent.Title + " -- " + t.Title
}

func badImport(msg string) error { return fmt.Errorf("%w: %s", errBadImport, msg) }

// decodeImport parses and validates an import request, applying defaults.
func decodeImport(r *http.Request) (importRequest, error) {
	var req importRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, badImport("invalid JSON body")
	}
	req.Title = strings.TrimSpace(req.Title)
	switch {
	case req.Title == "":
		return req, badImport("title is required")
	case len(req.Title) > maxImportTitle:
		return req, badImport(fmt.Sprintf("title is longer than %d characters", maxImportTitle))
	case strings.ContainsAny(req.Title, "\r\n"):
		return req, badImport("title must be one line")
	case toSlug(req.Title) == "":
		return req, badImport("title needs at least one letter or digit")
	case strings.TrimSpace(req.Content) == "":
		return req, badImport("content is required")
	case len(req.Content) > maxImportContent:
		return req, badImport(fmt.Sprintf("content is larger than %d bytes", maxImportContent))
	}
	if req.Tier == "" {
		req.Tier = TierFree
	}
	if req.Tier != TierFree && req.Tier != TierPaid {
		return req, badImport("tier must be 'free' or 'paid'")
	}
	if req.Source == "" {
		req.Source = defaultSource
	}
	if !reSource.MatchString(req.Source) {
		return req, badImport("source must be 1-40 letters, digits, spaces or ._()-")
	}
	return req, nil
}

// handleImport accepts JSON POST: {"title", "content", "parent_id"?, "tier"?, "source"?}.
// Re-importing the same title under the same parent adds a new version of that topic's doc.
func (h *handler) handleImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody)
	req, err := decodeImport(r)
	if err != nil {
		http.Error(w, strings.TrimPrefix(err.Error(), errBadImport.Error()+": "), http.StatusBadRequest)
		return
	}
	var parentID *string
	var parent *Topic
	if req.ParentID != "" {
		p, err := h.store.getTopic(req.ParentID)
		if err == sql.ErrNoRows {
			http.Error(w, "parent_id not found", http.StatusBadRequest)
			return
		} else if err != nil {
			log.Printf("import: get parent %s: %v", req.ParentID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		parentID, parent = &req.ParentID, &p
	}

	t, created, err := h.store.importTopic(req.Title, req.Tier, parentID, req.Content, importPrefix+req.Source)
	if errors.Is(err, errBusy) {
		http.Error(w, errBusy.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		log.Printf("import %q: %v", req.Title, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h.w.writeVault(vaultTitle(t, parent), req.Content)

	code := http.StatusOK
	if created {
		code = http.StatusCreated
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"id": t.ID, "status": string(t.Status), "created": created}) //nolint:errcheck
}

// importTopic saves a finished doc. It reuses the topic with the same title and parent if one
// exists (making it ready unless archived), else creates a ready topic. One transaction.
// A matching topic the worker still owns (queued, decomposed, generating) returns errBusy, so the
// worker's own write can't land on top of the import.
func (s *store) importTopic(title string, tier Tier, parentID *string, content, modelUsed string) (Topic, bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Topic{}, false, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	now := time.Now().UTC()
	t, err := scanTopic(tx.QueryRow(
		`SELECT id, title, tier, status, fail_count, retry_after, parent_id, source, created_at, archived_at
		 FROM topics WHERE title = ? AND parent_id IS ? ORDER BY created_at ASC LIMIT 1`,
		title, parentID,
	))
	created := err == sql.ErrNoRows
	switch {
	case created:
		t = Topic{ID: newUUID(), Title: title, Tier: tier, Status: StatusReady, ParentID: parentID, CreatedAt: now}
		if _, err := tx.Exec(
			`INSERT INTO topics (id, title, tier, status, fail_count, retry_after, parent_id, source, created_at) VALUES (?, ?, ?, ?, 0, NULL, ?, '', ?)`,
			t.ID, t.Title, t.Tier, t.Status, t.ParentID, t.CreatedAt,
		); err != nil {
			return Topic{}, false, fmt.Errorf("insert topic: %w", err)
		}
	case err != nil:
		return Topic{}, false, fmt.Errorf("find topic: %w", err)
	case t.Status == StatusQueued || t.Status == StatusDecomposed || t.Status == StatusGenerating:
		return Topic{}, false, errBusy
	default:
		if t.Status != StatusArchived {
			t.Status = StatusReady
		}
		t.Tier = tier
		if _, err := tx.Exec(
			`UPDATE topics SET status = ?, tier = ?, fail_count = 0, retry_after = NULL WHERE id = ?`,
			t.Status, t.Tier, t.ID,
		); err != nil {
			return Topic{}, false, fmt.Errorf("update topic: %w", err)
		}
	}
	if _, err := tx.Exec(
		`INSERT INTO docs (id, topic_id, content, model_used, generated_at) VALUES (?, ?, ?, ?, ?)`,
		newUUID(), t.ID, content, modelUsed, now,
	); err != nil {
		return Topic{}, false, fmt.Errorf("insert doc: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Topic{}, false, fmt.Errorf("commit: %w", err)
	}
	return t, created, nil
}
