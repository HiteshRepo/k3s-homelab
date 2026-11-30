package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// maxPlaceholder is the longest instant title, in bytes.
const maxPlaceholder = 60

// titleRetryDelays are the waits before each LLM title attempt. The LLM can be
// briefly down (node restarts), so a note keeps its placeholder only if every attempt fails.
var titleRetryDelays = []time.Duration{0, 10 * time.Second, time.Minute, 5 * time.Minute}

// firstSentence is the instant title: the first non-empty line, up to its first . ! or ?,
// cut at a word boundary to at most 60 bytes.
func firstSentence(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = strings.TrimSpace(text[:i])
	}
	if i := strings.IndexAny(text, ".!?"); i >= 0 {
		text = strings.TrimSpace(text[:i])
	}
	if len(text) <= maxPlaceholder {
		return text
	}
	cut := text[:maxPlaceholder]
	if i := strings.LastIndexByte(cut, ' '); i > 0 && text[maxPlaceholder] != ' ' {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut)
}

// llmConfig is a snapshot of the LLM settings, taken when a note is captured,
// so background title jobs never read globals that can change underneath them.
type llmConfig struct {
	url, key, model string
	delays          []time.Duration
}

func currentLLM() llmConfig {
	return llmConfig{url: litellmURL, key: litellmKey, model: llmModel, delays: append([]time.Duration(nil), titleRetryDelays...)}
}

// deriveTitle asks the LLM for a short title. It returns an error when the LLM is
// not configured, unreachable, or answers with no usable title.
func deriveTitle(text string, llm llmConfig) (string, error) {
	if llm.url == "" || llm.key == "" {
		return "", errors.New("LLM not configured")
	}
	prompt := fmt.Sprintf("Give this note a short title of max 6 words. Reply ONLY with valid JSON: {\"title\": \"...\"}.\n\nNote: %s", text)
	payload, _ := json.Marshal(map[string]any{
		"model":    llm.model,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	req, err := http.NewRequest(http.MethodPost, llm.url+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+llm.key)
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return "", fmt.Errorf("LLM returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&completion); err != nil || len(completion.Choices) == 0 {
		return "", errors.New("LLM answer had no choices")
	}
	if title := parseTitle(completion.Choices[0].Message.Content); title != "" {
		return title, nil
	}
	return "", errors.New("LLM answer had no title")
}

// parseTitle pulls {"title": "..."} out of an LLM reply, tolerating fences and extra text.
func parseTitle(content string) string {
	content = strings.ReplaceAll(strings.ReplaceAll(content, "```json", ""), "```", "")
	var result struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(content)), &result); err != nil {
		if start, end := strings.Index(content, "{"), strings.LastIndex(content, "}"); start >= 0 && end > start {
			_ = json.Unmarshal([]byte(content[start:end+1]), &result)
		}
	}
	return strings.TrimSpace(result.Title)
}

// refineTitle replaces a note's placeholder title with the LLM's, retrying on failure.
// It gives up if the note changed since it was written (edited, synced, moved), so it never
// overwrites someone else's change. rename maps a title to the new path and content.
func refineTitle(path, written, text string, llm llmConfig, rename func(title string) (string, string)) {
	for attempt, wait := range llm.delays {
		time.Sleep(wait)
		if current, err := os.ReadFile(path); err != nil || string(current) != written {
			return
		}
		title, err := deriveTitle(text, llm)
		if err != nil {
			log.Printf("title for %s, attempt %d/%d: %v", path, attempt+1, len(llm.delays), err)
			continue
		}
		newPath, content := rename(title)
		if newPath == path {
			return
		}
		if current, err := os.ReadFile(path); err != nil || string(current) != written {
			return
		}
		if err := os.WriteFile(newPath, []byte(content), 0o644); err != nil {
			log.Printf("write retitled note %s: %v", newPath, err)
			return
		}
		if err := os.Remove(path); err != nil {
			log.Printf("remove placeholder note %s: %v", path, err)
		}
		return
	}
	log.Printf("title for %s: LLM unavailable after %d attempts, keeping placeholder", path, len(llm.delays))
}
