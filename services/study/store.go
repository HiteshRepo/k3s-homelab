package main

import (
	"crypto/rand"
	"database/sql"
	"fmt"
	"time"
)

type Status string

const (
	StatusQueued     Status = "queued"
	StatusGenerating Status = "generating"
	StatusReady      Status = "ready"
	StatusArchived   Status = "archived"
)

type Tier string

const (
	TierFree Tier = "free"
	TierPaid Tier = "paid"
)

type Topic struct {
	ID         string
	Title      string
	Tier       Tier
	Status     Status
	CreatedAt  time.Time
	ArchivedAt *time.Time
}

type Doc struct {
	ID          string
	TopicID     string
	Content     string
	ModelUsed   string
	GeneratedAt time.Time
}

type store struct{ db *sql.DB }

func newStore(db *sql.DB) *store { return &store{db: db} }

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return nil, fmt.Errorf("set WAL mode: %w", err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	return db, nil
}

func (s *store) migrate() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS topics (
			id          TEXT PRIMARY KEY,
			title       TEXT NOT NULL,
			tier        TEXT NOT NULL CHECK (tier IN ('free','paid')),
			status      TEXT NOT NULL CHECK (status IN ('queued','generating','ready','archived')),
			created_at  DATETIME NOT NULL,
			archived_at DATETIME
		);
		CREATE TABLE IF NOT EXISTS docs (
			id           TEXT PRIMARY KEY,
			topic_id     TEXT NOT NULL REFERENCES topics(id),
			content      TEXT NOT NULL,
			model_used   TEXT NOT NULL,
			generated_at DATETIME NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_topics_status ON topics(status);
		CREATE INDEX IF NOT EXISTS idx_docs_topic ON docs(topic_id, generated_at DESC);
	`)
	return err
}

func (s *store) createTopic(title string, tier Tier) (Topic, error) {
	t := Topic{
		ID:        newUUID(),
		Title:     title,
		Tier:      tier,
		Status:    StatusQueued,
		CreatedAt: time.Now().UTC(),
	}
	_, err := s.db.Exec(
		`INSERT INTO topics (id, title, tier, status, created_at) VALUES (?, ?, ?, ?, ?)`,
		t.ID, t.Title, t.Tier, t.Status, t.CreatedAt,
	)
	if err != nil {
		return Topic{}, fmt.Errorf("create topic: %w", err)
	}
	return t, nil
}

func (s *store) getTopic(id string) (Topic, error) {
	row := s.db.QueryRow(
		`SELECT id, title, tier, status, created_at, archived_at FROM topics WHERE id = ?`, id,
	)
	return scanTopic(row)
}

func (s *store) listByStatus(status Status) ([]Topic, error) {
	rows, err := s.db.Query(
		`SELECT id, title, tier, status, created_at, archived_at FROM topics WHERE status = ? ORDER BY created_at DESC`,
		status,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTopics(rows)
}

func (s *store) updateStatus(id string, status Status) error {
	_, err := s.db.Exec(`UPDATE topics SET status = ? WHERE id = ?`, status, id)
	return err
}

func (s *store) archiveTopic(id string) error {
	res, err := s.db.Exec(
		`UPDATE topics SET status = 'archived', archived_at = ? WHERE id = ? AND status = 'ready'`,
		time.Now().UTC(), id,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errNotReady
	}
	return nil
}

var errNotReady = fmt.Errorf("topic is not in ready state")

func (s *store) nextQueued() (Topic, bool, error) {
	row := s.db.QueryRow(
		`SELECT id, title, tier, status, created_at, archived_at FROM topics WHERE status = 'queued' ORDER BY created_at ASC LIMIT 1`,
	)
	t, err := scanTopic(row)
	if err == sql.ErrNoRows {
		return Topic{}, false, nil
	}
	return t, err == nil, err
}

func (s *store) createDoc(topicID, content, model string) error {
	_, err := s.db.Exec(
		`INSERT INTO docs (id, topic_id, content, model_used, generated_at) VALUES (?, ?, ?, ?, ?)`,
		newUUID(), topicID, content, model, time.Now().UTC(),
	)
	return err
}

func (s *store) deleteTopic(id string) error {
	_, err := s.db.Exec(`DELETE FROM docs WHERE topic_id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete docs: %w", err)
	}
	_, err = s.db.Exec(`DELETE FROM topics WHERE id = ?`, id)
	return err
}

func (s *store) latestDoc(topicID string) (Doc, error) {
	row := s.db.QueryRow(
		`SELECT id, topic_id, content, model_used, generated_at FROM docs WHERE topic_id = ? ORDER BY generated_at DESC LIMIT 1`,
		topicID,
	)
	var d Doc
	err := row.Scan(&d.ID, &d.TopicID, &d.Content, &d.ModelUsed, &d.GeneratedAt)
	if err != nil {
		return Doc{}, err
	}
	return d, nil
}

func scanTopic(row *sql.Row) (Topic, error) {
	var t Topic
	var archivedAt sql.NullTime
	err := row.Scan(&t.ID, &t.Title, &t.Tier, &t.Status, &t.CreatedAt, &archivedAt)
	if err != nil {
		return Topic{}, err
	}
	if archivedAt.Valid {
		t.ArchivedAt = &archivedAt.Time
	}
	return t, nil
}

func scanTopics(rows *sql.Rows) ([]Topic, error) {
	var out []Topic
	for rows.Next() {
		var t Topic
		var archivedAt sql.NullTime
		if err := rows.Scan(&t.ID, &t.Title, &t.Tier, &t.Status, &t.CreatedAt, &archivedAt); err != nil {
			return nil, err
		}
		if archivedAt.Valid {
			t.ArchivedAt = &archivedAt.Time
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func newUUID() string {
	b := make([]byte, 16)
	rand.Read(b) //nolint:errcheck
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
