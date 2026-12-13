package main

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

// The Vision tab reads VISION_DIR (default north-star-vision, relative to the vault):
// vision.md, written in your own words, and an optional photo.{jpg,jpeg,png,webp}.
// The page parses the markdown itself (web/vision.js); the server only hands it over.

const visionFile = "vision.md"

// photoTypes is the lookup order for the vision photo, with each file's content type.
var photoTypes = []struct{ name, contentType string }{
	{"photo.jpg", "image/jpeg"},
	{"photo.jpeg", "image/jpeg"},
	{"photo.png", "image/png"},
	{"photo.webp", "image/webp"},
}

type vision struct {
	Markdown string `json:"markdown"`
	Photo    bool   `json:"photo"`
}

// findPhoto returns the first vision photo that exists, or ok=false.
func (s *server) findPhoto() (path, contentType string, ok bool) {
	for _, p := range photoTypes {
		full := filepath.Join(s.visionDir, p.name)
		if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
			return full, p.contentType, true
		}
	}
	return "", "", false
}

func (s *server) handleVision(w http.ResponseWriter, _ *http.Request) {
	raw, err := os.ReadFile(filepath.Join(s.visionDir, visionFile))
	if errors.Is(err, fs.ErrNotExist) {
		writeJSON(w, http.StatusNotFound, envelope{Error: "No vision yet. Add vision.md to the vault's north-star-vision folder."})
		return
	}
	if err != nil {
		log.Printf("read vision: %v", err)
		writeJSON(w, http.StatusInternalServerError, envelope{Error: "Couldn't read the vision file."})
		return
	}
	_, _, hasPhoto := s.findPhoto()
	writeJSON(w, http.StatusOK, envelope{Success: true, Data: vision{Markdown: string(raw), Photo: hasPhoto}})
}

func (s *server) handleVisionPhoto(w http.ResponseWriter, r *http.Request) {
	path, contentType, ok := s.findPhoto()
	if !ok {
		writeJSON(w, http.StatusNotFound, envelope{Error: "No vision photo."})
		return
	}
	f, err := os.Open(path)
	if err != nil {
		log.Printf("open vision photo: %v", err)
		writeJSON(w, http.StatusInternalServerError, envelope{Error: "Couldn't read the vision photo."})
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		log.Printf("stat vision photo: %v", err)
		writeJSON(w, http.StatusInternalServerError, envelope{Error: "Couldn't read the vision photo."})
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", info.ModTime(), f)
}
