package main

import (
	"fmt"
	"regexp"
	"strings"
)

// defaultFolder is where captures land when no folder is requested (the inbox).
const defaultFolder = "drafts"

// defaultAllowedFolders is used when CAPTURE_FOLDERS is unset.
const defaultAllowedFolders = "north-star"

// allowedFolders is the whitelist of vault folders a capture may target.
var allowedFolders = parseAllowedFolders("")

// parseAllowedFolders turns a comma-separated list into a whitelist set.
func parseAllowedFolders(csv string) map[string]bool {
	if strings.TrimSpace(csv) == "" {
		csv = defaultAllowedFolders
	}
	set := map[string]bool{}
	for _, f := range strings.Split(csv, ",") {
		if f = strings.TrimSpace(f); f != "" {
			set[f] = true
		}
	}
	return set
}

// resolveFolder validates a requested folder against the whitelist.
// An empty request resolves to the drafts inbox.
func resolveFolder(requested string, allowed map[string]bool) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return defaultFolder, nil
	}
	if !allowed[requested] {
		return "", fmt.Errorf("folder %q is not allowed", requested)
	}
	return requested, nil
}

// voiceFilename encodes the target folder into the audio filename so the
// brain-watcher knows where to write the transcript: <ts>-voice@<folder><ext>.
func voiceFilename(timestamp, folder, ext string) string {
	name := timestamp + "-voice"
	if folder != "" && folder != defaultFolder {
		name += "@" + folder
	}
	return name + ext
}

// maxExtraTags caps the extra tags one capture may add.
const maxExtraTags = 5

var reTag = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// validateTags checks extra tags from a request: lowercase letters, digits and dashes, at most 5.
func validateTags(tags []string) ([]string, error) {
	if len(tags) > maxExtraTags {
		return nil, fmt.Errorf("at most %d tags", maxExtraTags)
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if !reTag.MatchString(t) {
			return nil, fmt.Errorf("tag %q must be lowercase letters, digits and dashes (max 32)", t)
		}
		out = append(out, t)
	}
	return out, nil
}

// captureTags returns the frontmatter tag list: capture, the folder (unless drafts), then extras without repeats.
func captureTags(folder string, extra []string) string {
	tags := []string{"capture"}
	if folder != defaultFolder {
		tags = append(tags, folder)
	}
	seen := map[string]bool{}
	for _, t := range tags {
		seen[t] = true
	}
	for _, t := range extra {
		if !seen[t] {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	return "[" + strings.Join(tags, ", ") + "]"
}
