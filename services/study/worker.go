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
	modelFree = "ollama/qwen2.5:3b"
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

Format: Markdown only. No preamble. Start directly with a heading.`

	promptPaidExtra = `
Also include one interactive HTML demo that illustrates the core concept.
The demo must be self-contained: a single <div> with inline <style> and <script>, no external dependencies.
Wrap it in a fenced code block with the label html.`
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
		http:       &http.Client{Timeout: 5 * time.Minute},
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
	t, ok, err := w.store.nextQueued()
	if err != nil || !ok {
		return err
	}

	if err := w.store.updateStatus(t.ID, StatusGenerating); err != nil {
		return fmt.Errorf("set generating %s: %w", t.ID, err)
	}

	content, model, err := w.generate(ctx, t)
	if err != nil {
		log.Printf("worker: generate %s failed: %v — requeueing", t.ID, err)
		return w.store.updateStatus(t.ID, StatusQueued)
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

// writeVault saves the generated doc to vault/study/topics/<slug>.md.
// Errors are logged but do not affect the topic's ready status.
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

func (w *worker) generate(ctx context.Context, t Topic) (content, model string, err error) {
	systemPrompt := promptShared
	model = modelFree
	if t.Tier == TierPaid {
		systemPrompt += promptPaidExtra
		model = modelPaid
	}

	content, err = w.callLiteLLM(ctx, model, systemPrompt, "Write a primer on: "+t.Title)
	return content, model, err
}

// regenerate generates a new doc for topicID using the paid model regardless of its current tier.
func (w *worker) regenerate(ctx context.Context, topicID string) error {
	t, err := w.store.getTopic(topicID)
	if err != nil {
		return fmt.Errorf("get topic: %w", err)
	}

	systemPrompt := promptShared + promptPaidExtra
	content, err := w.callLiteLLM(ctx, modelPaid, systemPrompt, "Write a primer on: "+t.Title)
	if err != nil {
		return fmt.Errorf("regenerate: %w", err)
	}

	if err := w.store.createDoc(topicID, content, modelPaid); err != nil {
		return fmt.Errorf("save regenerated doc: %w", err)
	}
	return nil
}

func (w *worker) callLiteLLM(ctx context.Context, model, system, user string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"max_tokens": 4096,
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
