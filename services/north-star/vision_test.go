package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func visionServer(t *testing.T, files map[string]string) http.Handler {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	now := func() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.Local) }
	return newMux(&server{planDir: t.TempDir(), visionDir: dir, now: now, apiKey: testKey})
}

func TestVisionNeedsKey(t *testing.T) {
	h := visionServer(t, map[string]string{"vision.md": "# Hi"})
	for _, path := range []string{"/api/vision", "/api/vision/photo"} {
		rec, _ := getWithAuth(t, h, path, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s without key: status %d", path, rec.Code)
		}
	}
}

func TestVisionMissingIs404(t *testing.T) {
	h := visionServer(t, nil)
	rec, env := get(t, h, "/api/vision")
	if rec.Code != http.StatusNotFound || env.Success || env.Error == "" {
		t.Fatalf("status %d env %+v", rec.Code, env)
	}
}

func TestVisionReturnsMarkdownAndPhotoFlag(t *testing.T) {
	h := visionServer(t, map[string]string{"vision.md": "# Quietly\n\nLead"})
	rec, env := get(t, h, "/api/vision")
	if rec.Code != http.StatusOK || !env.Success {
		t.Fatalf("status %d env %+v", rec.Code, env)
	}
	data := env.Data.(map[string]interface{})
	if data["markdown"] != "# Quietly\n\nLead" || data["photo"] != false {
		t.Fatalf("data = %v", data)
	}

	h = visionServer(t, map[string]string{"vision.md": "# Q", "photo.png": "png-bytes"})
	_, env = get(t, h, "/api/vision")
	if env.Data.(map[string]interface{})["photo"] != true {
		t.Fatalf("photo flag not set: %v", env.Data)
	}
}

func TestVisionPhotoServedWithType(t *testing.T) {
	h := visionServer(t, map[string]string{"vision.md": "# Q", "photo.jpg": "jpeg-bytes"})
	rec, _ := get(t, h, "/api/vision/photo")
	if rec.Code != http.StatusOK || rec.Body.String() != "jpeg-bytes" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("content type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache control %q", cc)
	}
}

func TestVisionPhotoMissingIs404(t *testing.T) {
	h := visionServer(t, map[string]string{"vision.md": "# Q"})
	rec, _ := get(t, h, "/api/vision/photo")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestPageAllowsBlobImages(t *testing.T) {
	h := visionServer(t, nil)
	rec, _ := getWithAuth(t, h, "/healthz", "")
	if csp := rec.Header().Get("Content-Security-Policy"); csp != "default-src 'self'; img-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'" {
		t.Fatalf("csp %q", csp)
	}
}
