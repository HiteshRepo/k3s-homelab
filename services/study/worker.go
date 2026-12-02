package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	modelFree = "ollama/phi3.5"
	modelPaid = "claude-sonnet-4-5"

	promptShared = `You are a technical educator. Write a primer on the given topic.

Follow ASD-STE100 Simplified Technical English:
- Use active voice.
- Write short sentences (maximum 20 words).
- Use approved, controlled vocabulary.
- Write one instruction or idea per sentence.

Structure the explanation in 3Blue1Brown style:
- Start with intuition and "why this exists" before mechanics.
- Use concrete analogies before abstractions.
- Build understanding layer by layer.

Include at least one Mermaid diagram where the concept has structure, flow, or relationships.
Wrap diagrams in fenced code blocks with the label mermaid.

Format: Markdown only. No preamble. Start directly with an H1 heading.
Use ## for section headings. Use ### for subsections.`

	promptPaidExtra = `
Also include one interactive HTML demo that illustrates the core concept.
The demo must be self-contained: a single <div> with inline <style> and <script>, no external dependencies.
Wrap it in a fenced code block with the label html.`

	decomposePrompt = `Given the topic "%s", identify 2-4 fundamental prerequisite concepts a beginner must understand first to follow a primer on that topic.
Return ONLY a JSON array of short concept names. Use title case. If this topic needs no prerequisites, return [].
Example: ["Concept A","Concept B"]`

	commentPrompt = `You are a technical tutor. The student has read the following primer and has a question.

Primer:
---
%s
---

Answer the student's question directly and concisely in Markdown.
If the question goes beyond the primer, still answer it accurately.
Use ## for section headings if the answer is long.`
)

type worker struct {
	store      *store
	litellmURL string
	litellmKey string
	vaultPath  string
	http       *http.Client
}

func newWorker(store *store, url, key, vaultPath string) *worker {
	return &worker{
		store:      store,
		litellmURL: url,
		litellmKey: key,
		vaultPath:  vaultPath,
		http:       &http.Client{Timeout: 10 * time.Minute},
	}
}

var reSlug = regexp.MustCompile(`[^a-z0-9]+`)

func toSlug(title string) string {
	s := reSlug.ReplaceAllString(strings.ToLower(title), "-")
	return strings.Trim(s, "-")
}

func (w *worker) run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.processNext(ctx); err != nil {
				log.Printf("worker: %v", err)
			}
		}
	}
}

func (w *worker) processNext(ctx context.Context) error {
	// Priority 1: queued topics (also handles re-queued decomposed ones)
	t, ok, err := w.store.nextQueued()
	if err != nil {
		return err
	}
	if ok {
		return w.processQueuedTopic(ctx, t)
	}

	// Priority 2: decomposed topics whose children are all done
	t, ok, err = w.store.nextDecomposed()
	if err != nil {
		return err
	}
	if ok {
		return w.processDecomposedTopic(ctx, t)
	}

	// Priority 3: pending comment questions
	c, ok, err := w.store.nextPendingComment()
	if err != nil {
		return err
	}
	if ok {
		return w.processComment(ctx, c)
	}

	return nil
}

// processQueuedTopic handles a topic in queued state.
// For root topics with no children: attempts decomposition first.
// For root topics with children (re-queued): generates with children's context.
// For child topics: generates directly.
func (w *worker) processQueuedTopic(ctx context.Context, t Topic) error {
	if err := w.store.updateStatus(t.ID, StatusGenerating); err != nil {
		return fmt.Errorf("set generating %s: %w", t.ID, err)
	}

	// Child topics: generate directly with no context
	if t.ParentID != nil {
		return w.generateAndSave(ctx, t, nil)
	}

	// Root topics: check if children already exist (re-queued after a failed generation)
	children, _ := w.store.listChildren(t.ID)
	if len(children) > 0 {
		// All children are done (re-queued case) — generate with their context
		return w.generateAndSave(ctx, t, children)
	}

	// No children yet: try to decompose into prerequisite concepts
	prereqs, err := w.decompose(ctx, t.Title, t.Tier)
	if err != nil {
		log.Printf("worker: decompose %s: %v — generating directly", t.ID, err)
	} else if len(prereqs) > 0 {
		log.Printf("worker: decomposing %q into %v", t.Title, prereqs)
		for _, p := range prereqs {
			if _, cerr := w.store.createChildTopic(p, t.Tier, t.ID); cerr != nil {
				log.Printf("worker: create child %q: %v", p, cerr)
			}
		}
		return w.store.updateStatus(t.ID, StatusDecomposed)
	}

	// No prerequisites needed: generate directly
	return w.generateAndSave(ctx, t, nil)
}

// processDecomposedTopic is called when all children of a decomposed topic are ready.
func (w *worker) processDecomposedTopic(ctx context.Context, t Topic) error {
	if err := w.store.updateStatus(t.ID, StatusGenerating); err != nil {
		return fmt.Errorf("set generating decomposed %s: %w", t.ID, err)
	}
	children, _ := w.store.listChildren(t.ID)
	return w.generateAndSave(ctx, t, children)
}

func (w *worker) generateAndSave(ctx context.Context, t Topic, children []Topic) error {
	content, model, err := w.generate(ctx, t, children)
	if err != nil {
		log.Printf("worker: generate %s failed: %v — requeueing", t.ID, err)
		return w.store.recordFailure(t.ID)
	}

	if err := w.store.createDoc(t.ID, content, model); err != nil {
		return fmt.Errorf("save doc %s: %w", t.ID, err)
	}
	if err := w.store.updateStatus(t.ID, StatusReady); err != nil {
		return err
	}
	w.writeVault(t.Title, content)
	return nil
}

// decompose calls LiteLLM to identify 2-4 prerequisite concepts for the topic.
// Returns nil slice if no prerequisites are needed or the call fails.
func (w *worker) decompose(ctx context.Context, title string, tier Tier) ([]string, error) {
	model := modelFree
	if tier == TierPaid {
		model = modelPaid
	}
	prompt := fmt.Sprintf(decomposePrompt, title)
	resp, err := w.callLiteLLM(ctx, model, "", prompt, 300)
	if err != nil {
		return nil, err
	}

	// Extract JSON array from response (LLM may wrap it in prose)
	start := strings.Index(resp, "[")
	end := strings.LastIndex(resp, "]")
	if start < 0 || end <= start {
		return nil, nil
	}
	var prereqs []string
	if err := json.Unmarshal([]byte(resp[start:end+1]), &prereqs); err != nil {
		return nil, nil
	}

	var out []string
	titleLower := strings.ToLower(title)
	for _, p := range prereqs {
		p = strings.TrimSpace(p)
		if p == "" || strings.ToLower(p) == titleLower {
			continue
		}
		out = append(out, p)
		if len(out) >= 4 {
			break
		}
	}
	return out, nil
}

func (w *worker) generate(ctx context.Context, t Topic, children []Topic) (content, model string, err error) {
	systemPrompt := promptShared
	model = modelFree
	if t.Tier == TierPaid {
		systemPrompt += promptPaidExtra
		model = modelPaid
	}

	userMsg := "Write a primer on: " + t.Title
	if len(children) > 0 {
		userMsg += "\n\nThe reader has already studied these prerequisite concepts. Build on them and explain how they connect to " + t.Title + ":\n\n"
		for _, c := range children {
			if c.Status != StatusReady && c.Status != StatusArchived {
				continue
			}
			doc, derr := w.store.latestDoc(c.ID)
			if derr != nil {
				continue
			}
			userMsg += "### " + c.Title + "\n\n" + doc.Content + "\n\n---\n\n"
		}
	}

	content, err = w.callLiteLLM(ctx, model, systemPrompt, userMsg, 4096)
	return content, model, err
}

// regenerate re-generates using the paid model regardless of tier.
func (w *worker) regenerate(ctx context.Context, topicID string) error {
	t, err := w.store.getTopic(topicID)
	if err != nil {
		return fmt.Errorf("get topic: %w", err)
	}

	systemPrompt := promptShared + promptPaidExtra
	content, err := w.callLiteLLM(ctx, modelPaid, systemPrompt, "Write a primer on: "+t.Title, 4096)
	if err != nil {
		return fmt.Errorf("regenerate: %w", err)
	}

	if err := w.store.createDoc(topicID, content, modelPaid); err != nil {
		return fmt.Errorf("save regenerated doc: %w", err)
	}
	w.writeVault(t.Title, content)
	return nil
}

// processComment answers a pending question using the topic's primer as context.
func (w *worker) processComment(ctx context.Context, c Comment) error {
	if err := w.store.updateCommentStatus(c.ID, CommentAnswering); err != nil {
		return err
	}

	doc, err := w.store.latestDoc(c.TopicID)
	if err != nil {
		log.Printf("worker: comment %s: no doc for topic %s", c.ID, c.TopicID)
		return w.store.recordCommentFailure(c.ID)
	}

	t, err := w.store.getTopic(c.TopicID)
	if err != nil {
		return w.store.recordCommentFailure(c.ID)
	}

	model := modelFree
	if t.Tier == TierPaid {
		model = modelPaid
	}

	system := fmt.Sprintf(commentPrompt, doc.Content)
	answer, err := w.callLiteLLM(ctx, model, system, c.Question, 2048)
	if err != nil {
		log.Printf("worker: answer comment %s failed: %v", c.ID, err)
		return w.store.recordCommentFailure(c.ID)
	}

	return w.store.answerComment(c.ID, answer, model)
}

// writeVault writes the generated doc to vault/study/topics/<slug>.md.
func (w *worker) writeVault(title, content string) {
	if w.vaultPath == "" {
		return
	}
	dir := filepath.Join(w.vaultPath, "study", "topics")
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Printf("vault mkdir: %v", err)
		return
	}
	dest := filepath.Join(dir, toSlug(title)+".md")
	if err := os.WriteFile(dest, []byte(content), 0644); err != nil {
		log.Printf("vault write %s: %v", dest, err)
		return
	}
	log.Printf("vault: wrote %s", dest)
}

// archiveVault moves vault/study/topics/<slug>.md → vault/study/archived/<slug>.md.
func (w *worker) archiveVault(title string) {
	if w.vaultPath == "" {
		return
	}
	src := filepath.Join(w.vaultPath, "study", "topics", toSlug(title)+".md")
	dstDir := filepath.Join(w.vaultPath, "study", "archived")
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		log.Printf("vault mkdir archived: %v", err)
		return
	}
	dst := filepath.Join(dstDir, toSlug(title)+".md")
	if err := os.Rename(src, dst); err != nil && !os.IsNotExist(err) {
		log.Printf("vault archive %s→%s: %v", src, dst, err)
	}
}

func (w *worker) callLiteLLM(ctx context.Context, model, system, user string, maxTokens int) (string, error) {
	messages := []map[string]string{{"role": "user", "content": user}}
	if system != "" {
		messages = []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		}
	}

	body, err := json.Marshal(map[string]any{
		"model":      model,
		"messages":   messages,
		"max_tokens": maxTokens,
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		w.litellmURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+w.litellmKey)

	resp, err := w.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("litellm returned %d", resp.StatusCode)
	}

	var out struct {
		Choices []struct {
			Message struct{ Content string `json:"content"` } `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("no choices in response")
	}
	return out.Choices[0].Message.Content, nil
}
