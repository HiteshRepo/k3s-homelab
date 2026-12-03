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
	StatusDecomposed Status = "decomposed" // has children, waiting for them to complete
	StatusGenerating Status = "generating"
	StatusReady      Status = "ready"
	StatusArchived   Status = "archived"
	StatusFailed     Status = "failed"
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
	FailCount  int
	RetryAfter *time.Time
	ParentID   *string
	Source     string // non-empty for imported topics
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

type CommentStatus string

const (
	CommentPending   CommentStatus = "pending"
	CommentAnswering CommentStatus = "answering"
	CommentAnswered  CommentStatus = "answered"
	CommentFailed    CommentStatus = "failed"
)

type Comment struct {
	ID         string
	TopicID    string
	Question   string
	Answer     string
	ModelUsed  string
	Status     CommentStatus
	FailCount  int
	AskedAt    time.Time
	AnsweredAt *time.Time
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
	// Wait for a lock instead of failing at once when the worker and a request write together.
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		return nil, fmt.Errorf("set busy timeout: %w", err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	return db, nil
}

func (s *store) migrate() error {
	// v2: add fail_count, retry_after, parent_id columns (full table recreation)
	var colCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('topics') WHERE name='fail_count'`).Scan(&colCount)
	if colCount == 0 {
		if err := s.migrateTopicsSchema(); err != nil {
			return fmt.Errorf("migrate topics schema: %w", err)
		}
	}

	// v3: add source column (simple ALTER TABLE — nullable with default)
	var srcCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('topics') WHERE name='source'`).Scan(&srcCount)
	if srcCount == 0 {
		if _, err := s.db.Exec(`ALTER TABLE topics ADD COLUMN source TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add source column: %w", err)
		}
	}

	// docs and comments tables are idempotent
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS docs (
			id           TEXT PRIMARY KEY,
			topic_id     TEXT NOT NULL REFERENCES topics(id),
			content      TEXT NOT NULL,
			model_used   TEXT NOT NULL,
			generated_at DATETIME NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_docs_topic ON docs(topic_id, generated_at DESC);

		CREATE TABLE IF NOT EXISTS comments (
			id          TEXT PRIMARY KEY,
			topic_id    TEXT NOT NULL REFERENCES topics(id),
			question    TEXT NOT NULL,
			answer      TEXT NOT NULL DEFAULT '',
			model_used  TEXT NOT NULL DEFAULT '',
			status      TEXT NOT NULL CHECK (status IN ('pending','answering','answered','failed')),
			fail_count  INT NOT NULL DEFAULT 0,
			asked_at    DATETIME NOT NULL,
			answered_at DATETIME
		);
		CREATE INDEX IF NOT EXISTS idx_comments_topic ON comments(topic_id, asked_at);
		CREATE INDEX IF NOT EXISTS idx_comments_status ON comments(status);
	`)
	return err
}

func (s *store) migrateTopicsSchema() error {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='topics'`).Scan(&n)

	if n == 0 {
		_, err := s.db.Exec(`
			CREATE TABLE topics (
				id          TEXT PRIMARY KEY,
				title       TEXT NOT NULL,
				tier        TEXT NOT NULL CHECK (tier IN ('free','paid')),
				status      TEXT NOT NULL CHECK (status IN ('queued','decomposed','generating','ready','archived','failed')),
				fail_count  INT NOT NULL DEFAULT 0,
				retry_after DATETIME,
				parent_id   TEXT REFERENCES topics(id),
				created_at  DATETIME NOT NULL,
				archived_at DATETIME
			);
			CREATE INDEX IF NOT EXISTS idx_topics_status ON topics(status);
		`)
		return err
	}

	// Existing install: recreate preserving data.
	// FK enforcement must be disabled outside the transaction (SQLite ignores
	// PRAGMA foreign_keys changes made inside a transaction).
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("disable fk: %w", err)
	}
	defer s.db.Exec(`PRAGMA foreign_keys = ON`) //nolint:errcheck

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	stmts := []string{
		`DROP TABLE IF EXISTS topics_new`,
		`CREATE TABLE topics_new (
			id          TEXT PRIMARY KEY,
			title       TEXT NOT NULL,
			tier        TEXT NOT NULL CHECK (tier IN ('free','paid')),
			status      TEXT NOT NULL CHECK (status IN ('queued','decomposed','generating','ready','archived','failed')),
			fail_count  INT NOT NULL DEFAULT 0,
			retry_after DATETIME,
			parent_id   TEXT REFERENCES topics_new(id),
			created_at  DATETIME NOT NULL,
			archived_at DATETIME
		)`,
		`INSERT INTO topics_new(id,title,tier,status,fail_count,retry_after,parent_id,created_at,archived_at)
		 SELECT id,title,tier,
		   CASE WHEN status IN ('queued','generating','ready','archived') THEN status ELSE 'queued' END,
		   0,NULL,NULL,created_at,archived_at FROM topics`,
		`DROP TABLE topics`,
		`ALTER TABLE topics_new RENAME TO topics`,
		`CREATE INDEX IF NOT EXISTS idx_topics_status ON topics(status)`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migration step: %w", err)
		}
	}
	return tx.Commit()
}

// ─── Topic ───────────────────────────────────────────────────────────────────

func (s *store) createTopic(title string, tier Tier) (Topic, error) {
	return s.insertTopic(title, tier, nil)
}

func (s *store) createChildTopic(title string, tier Tier, parentID string) (Topic, error) {
	return s.insertTopic(title, tier, &parentID)
}

func (s *store) insertTopic(title string, tier Tier, parentID *string) (Topic, error) {
	t := Topic{
		ID:        newUUID(),
		Title:     title,
		Tier:      tier,
		Status:    StatusQueued,
		ParentID:  parentID,
		CreatedAt: time.Now().UTC(),
	}
	_, err := s.db.Exec(
		`INSERT INTO topics (id, title, tier, status, fail_count, retry_after, parent_id, source, created_at) VALUES (?, ?, ?, ?, 0, NULL, ?, '', ?)`,
		t.ID, t.Title, t.Tier, t.Status, t.ParentID, t.CreatedAt,
	)
	if err != nil {
		return Topic{}, fmt.Errorf("create topic: %w", err)
	}
	return t, nil
}

func (s *store) getTopic(id string) (Topic, error) {
	row := s.db.QueryRow(
		`SELECT id, title, tier, status, fail_count, retry_after, parent_id, source, created_at, archived_at FROM topics WHERE id = ?`, id,
	)
	return scanTopic(row)
}

func (s *store) listByStatus(status Status) ([]Topic, error) {
	rows, err := s.db.Query(
		`SELECT id, title, tier, status, fail_count, retry_after, parent_id, source, created_at, archived_at FROM topics WHERE status = ? ORDER BY created_at DESC`,
		status,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTopics(rows)
}

func (s *store) listChildren(parentID string) ([]Topic, error) {
	rows, err := s.db.Query(
		`SELECT id, title, tier, status, fail_count, retry_after, parent_id, source, created_at, archived_at FROM topics WHERE parent_id = ? ORDER BY created_at ASC`,
		parentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTopics(rows)
}

func (s *store) countChildren(parentID string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM topics WHERE parent_id = ?`, parentID).Scan(&n)
	return n, err
}

func (s *store) updateStatus(id string, status Status) error {
	_, err := s.db.Exec(`UPDATE topics SET status = ? WHERE id = ?`, status, id)
	return err
}

// recordFailure increments fail_count and sets an exponential retry_after.
// After 5 failures the topic is permanently failed.
func (s *store) recordFailure(id string) error {
	var failCount int
	_ = s.db.QueryRow(`SELECT fail_count FROM topics WHERE id = ?`, id).Scan(&failCount)
	failCount++
	if failCount >= 5 {
		_, err := s.db.Exec(`UPDATE topics SET status = 'failed', fail_count = ? WHERE id = ?`, failCount, id)
		return err
	}
	backoff := time.Duration(10*(1<<failCount)) * time.Second // 20s, 40s, 80s, 160s
	if backoff > time.Hour {
		backoff = time.Hour
	}
	retryAfter := time.Now().Add(backoff)
	_, err := s.db.Exec(
		`UPDATE topics SET fail_count = ?, retry_after = ?, status = 'queued' WHERE id = ?`,
		failCount, retryAfter, id,
	)
	return err
}

// retryTopic resets a failed topic so it will be processed again.
func (s *store) retryTopic(id string) error {
	_, err := s.db.Exec(`UPDATE topics SET status = 'queued', fail_count = 0, retry_after = NULL WHERE id = ? AND status = 'failed'`, id)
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

func (s *store) deleteTopic(id string) error {
	if _, err := s.db.Exec(`DELETE FROM comments WHERE topic_id = ?`, id); err != nil {
		return fmt.Errorf("delete comments: %w", err)
	}
	if _, err := s.db.Exec(`DELETE FROM docs WHERE topic_id = ?`, id); err != nil {
		return fmt.Errorf("delete docs: %w", err)
	}
	// Detach children before deleting parent
	if _, err := s.db.Exec(`UPDATE topics SET parent_id = NULL WHERE parent_id = ?`, id); err != nil {
		return fmt.Errorf("detach children: %w", err)
	}
	_, err := s.db.Exec(`DELETE FROM topics WHERE id = ?`, id)
	return err
}

func (s *store) nextQueued() (Topic, bool, error) {
	row := s.db.QueryRow(
		`SELECT id, title, tier, status, fail_count, retry_after, parent_id, source, created_at, archived_at
		 FROM topics WHERE status = 'queued'
		 AND (retry_after IS NULL OR retry_after <= datetime('now'))
		 ORDER BY created_at ASC LIMIT 1`,
	)
	t, err := scanTopic(row)
	if err == sql.ErrNoRows {
		return Topic{}, false, nil
	}
	return t, err == nil, err
}

// nextDecomposed returns a decomposed topic whose children are all done (ready/archived/failed).
func (s *store) nextDecomposed() (Topic, bool, error) {
	row := s.db.QueryRow(
		`SELECT id, title, tier, status, fail_count, retry_after, parent_id, source, created_at, archived_at
		 FROM topics t WHERE t.status = 'decomposed'
		 AND (t.retry_after IS NULL OR t.retry_after <= datetime('now'))
		 AND NOT EXISTS (
		   SELECT 1 FROM topics c WHERE c.parent_id = t.id
		   AND c.status NOT IN ('ready','archived','failed')
		 )
		 ORDER BY t.created_at ASC LIMIT 1`,
	)
	t, err := scanTopic(row)
	if err == sql.ErrNoRows {
		return Topic{}, false, nil
	}
	return t, err == nil, err
}

// ─── Doc ─────────────────────────────────────────────────────────────────────

func (s *store) createDoc(topicID, content, model string) error {
	_, err := s.db.Exec(
		`INSERT INTO docs (id, topic_id, content, model_used, generated_at) VALUES (?, ?, ?, ?, ?)`,
		newUUID(), topicID, content, model, time.Now().UTC(),
	)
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

// ─── Comment ─────────────────────────────────────────────────────────────────

func (s *store) createComment(topicID, question string) (Comment, error) {
	c := Comment{
		ID:       newUUID(),
		TopicID:  topicID,
		Question: question,
		Status:   CommentPending,
		AskedAt:  time.Now().UTC(),
	}
	_, err := s.db.Exec(
		`INSERT INTO comments (id, topic_id, question, status, asked_at) VALUES (?, ?, ?, 'pending', ?)`,
		c.ID, c.TopicID, c.Question, c.AskedAt,
	)
	if err != nil {
		return Comment{}, fmt.Errorf("create comment: %w", err)
	}
	return c, nil
}

func (s *store) listComments(topicID string) ([]Comment, error) {
	rows, err := s.db.Query(
		`SELECT id, topic_id, question, answer, model_used, status, fail_count, asked_at, answered_at
		 FROM comments WHERE topic_id = ? ORDER BY asked_at ASC`,
		topicID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanComments(rows)
}

func (s *store) nextPendingComment() (Comment, bool, error) {
	row := s.db.QueryRow(
		`SELECT id, topic_id, question, answer, model_used, status, fail_count, asked_at, answered_at
		 FROM comments WHERE status = 'pending' ORDER BY asked_at ASC LIMIT 1`,
	)
	c, err := scanComment(row)
	if err == sql.ErrNoRows {
		return Comment{}, false, nil
	}
	return c, err == nil, err
}

func (s *store) updateCommentStatus(id string, status CommentStatus) error {
	_, err := s.db.Exec(`UPDATE comments SET status = ? WHERE id = ?`, status, id)
	return err
}

func (s *store) answerComment(id, answer, model string) error {
	_, err := s.db.Exec(
		`UPDATE comments SET answer = ?, model_used = ?, status = 'answered', answered_at = ? WHERE id = ?`,
		answer, model, time.Now().UTC(), id,
	)
	return err
}

func (s *store) recordCommentFailure(id string) error {
	var failCount int
	_ = s.db.QueryRow(`SELECT fail_count FROM comments WHERE id = ?`, id).Scan(&failCount)
	failCount++
	if failCount >= 3 {
		_, err := s.db.Exec(`UPDATE comments SET status = 'failed', fail_count = ? WHERE id = ?`, failCount, id)
		return err
	}
	_, err := s.db.Exec(`UPDATE comments SET fail_count = ?, status = 'pending' WHERE id = ?`, failCount, id)
	return err
}

// ─── Scan helpers ────────────────────────────────────────────────────────────

func scanTopic(row *sql.Row) (Topic, error) {
	var t Topic
	var retryAfter sql.NullTime
	var parentID sql.NullString
	var archivedAt sql.NullTime
	err := row.Scan(&t.ID, &t.Title, &t.Tier, &t.Status, &t.FailCount, &retryAfter, &parentID, &t.Source, &t.CreatedAt, &archivedAt)
	if err != nil {
		return Topic{}, err
	}
	if retryAfter.Valid {
		t.RetryAfter = &retryAfter.Time
	}
	if parentID.Valid {
		t.ParentID = &parentID.String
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
		var retryAfter sql.NullTime
		var parentID sql.NullString
		var archivedAt sql.NullTime
		if err := rows.Scan(&t.ID, &t.Title, &t.Tier, &t.Status, &t.FailCount, &retryAfter, &parentID, &t.Source, &t.CreatedAt, &archivedAt); err != nil {
			return nil, err
		}
		if retryAfter.Valid {
			t.RetryAfter = &retryAfter.Time
		}
		if parentID.Valid {
			t.ParentID = &parentID.String
		}
		if archivedAt.Valid {
			t.ArchivedAt = &archivedAt.Time
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func scanComment(row *sql.Row) (Comment, error) {
	var c Comment
	var answeredAt sql.NullTime
	err := row.Scan(&c.ID, &c.TopicID, &c.Question, &c.Answer, &c.ModelUsed, &c.Status, &c.FailCount, &c.AskedAt, &answeredAt)
	if err != nil {
		return Comment{}, err
	}
	if answeredAt.Valid {
		c.AnsweredAt = &answeredAt.Time
	}
	return c, nil
}

func scanComments(rows *sql.Rows) ([]Comment, error) {
	var out []Comment
	for rows.Next() {
		var c Comment
		var answeredAt sql.NullTime
		if err := rows.Scan(&c.ID, &c.TopicID, &c.Question, &c.Answer, &c.ModelUsed, &c.Status, &c.FailCount, &c.AskedAt, &answeredAt); err != nil {
			return nil, err
		}
		if answeredAt.Valid {
			c.AnsweredAt = &answeredAt.Time
		}
		out = append(out, c)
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
