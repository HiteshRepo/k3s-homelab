package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	ghtml "github.com/yuin/goldmark/renderer/html"
)

var (
	reMermaid   = regexp.MustCompile("(?s)```mermaid\n(.*?)```")
	reHTMLBlock = regexp.MustCompile("(?s)```html\n(.*?)```")
)

var gm = goldmark.New(
	goldmark.WithRendererOptions(ghtml.WithUnsafe()),
)

type handler struct {
	store  *store
	w      *worker
	tmpl   *template.Template
	apiKey string
}

func newHandler(s *store, w *worker, apiKey string) *handler {
	funcs := template.FuncMap{
		"timeAgo": timeAgo,
		"upper":   strings.ToUpper,
	}
	tmpl := template.Must(template.New("").Funcs(funcs).Parse(indexTmpl + topicTmpl))
	return &handler{store: s, w: w, tmpl: tmpl, apiKey: apiKey}
}

// requireKey returns 401 if STUDY_API_KEY is set and the request does not supply it.
// Accepts the key via X-Api-Key header, Authorization: Bearer <key>, or api_key form field.
func (h *handler) requireKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.apiKey == "" {
			next(w, r)
			return
		}
		key := r.Header.Get("X-Api-Key")
		if key == "" {
			if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				key = strings.TrimPrefix(auth, "Bearer ")
			}
		}
		if key == "" {
			key = r.FormValue("api_key")
		}
		if key != h.apiKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (h *handler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("GET /{$}", h.handleIndex)
	mux.HandleFunc("POST /api/topics", h.requireKey(h.handleCreateTopic))
	mux.HandleFunc("POST /topics/new", h.requireKey(h.handleTopicForm))
	mux.HandleFunc("GET /topics/{id}", h.handleTopicView)
	mux.HandleFunc("GET /api/topics/{id}", h.handleTopicGet)
	mux.HandleFunc("POST /api/topics/{id}/regenerate", h.requireKey(h.handleRegenerate))
	mux.HandleFunc("POST /api/topics/{id}/archive", h.requireKey(h.handleArchive))
	mux.HandleFunc("DELETE /api/topics/{id}", h.requireKey(h.handleDelete))
	mux.HandleFunc("POST /topics/{id}/delete", h.requireKey(h.handleDeleteForm))
}

// handleIndex renders the main topic list page.
func (h *handler) handleIndex(w http.ResponseWriter, r *http.Request) {
	ready, _ := h.store.listByStatus(StatusReady)
	generating, _ := h.store.listByStatus(StatusGenerating)
	queued, _ := h.store.listByStatus(StatusQueued)
	archived, _ := h.store.listByStatus(StatusArchived)

	type data struct {
		Ready      []Topic
		Generating []Topic
		Queued     []Topic
		Archived   []Topic
	}
	h.render(w, "index", data{ready, generating, queued, archived})
}

// handleCreateTopic accepts JSON POST: {"title":"...", "tier":"free|paid"}.
func (h *handler) handleCreateTopic(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title string `json:"title"`
		Tier  Tier   `json:"tier"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		http.Error(w, "title is required", http.StatusBadRequest)
		return
	}
	if req.Tier != TierFree && req.Tier != TierPaid {
		http.Error(w, "tier must be 'free' or 'paid'", http.StatusBadRequest)
		return
	}

	t, err := h.store.createTopic(strings.TrimSpace(req.Title), req.Tier)
	if err != nil {
		log.Printf("createTopic: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"id": t.ID, "status": string(t.Status)}) //nolint:errcheck
}

// handleTopicForm handles the web form submission and redirects to the main page.
func (h *handler) handleTopicForm(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.FormValue("title"))
	tier := Tier(r.FormValue("tier"))
	if title == "" || (tier != TierFree && tier != TierPaid) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if _, err := h.store.createTopic(title, tier); err != nil {
		log.Printf("createTopic via form: %v", err)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleTopicView renders the doc page for a topic.
func (h *handler) handleTopicView(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, err := h.store.getTopic(id)
	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	type data struct {
		Topic Topic
		HTML  template.HTML
		Model string
	}
	d := data{Topic: t}

	if t.Status == StatusReady || t.Status == StatusArchived {
		doc, err := h.store.latestDoc(id)
		if err == nil {
			d.HTML = renderMarkdown(doc.Content)
			d.Model = doc.ModelUsed
		}
	}
	h.render(w, "topic", d)
}

// handleTopicGet returns JSON for a topic (used by iOS Shortcut polling).
func (h *handler) handleTopicGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, err := h.store.getTopic(id)
	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(t) //nolint:errcheck
}

// handleRegenerate re-generates the doc for a topic using the paid model.
func (h *handler) handleRegenerate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.w.regenerate(r.Context(), id); err != nil {
		log.Printf("regenerate %s: %v", id, err)
		http.Error(w, "generation failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/topics/"+id, http.StatusSeeOther)
}

// handleArchive marks a topic as done.
func (h *handler) handleArchive(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.store.archiveTopic(id); err == errNotReady {
		http.Error(w, "topic must be in ready state to archive", http.StatusConflict)
		return
	} else if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.store.deleteTopic(id); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) handleDeleteForm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.store.deleteTopic(id); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *handler) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// renderMarkdown pre-processes Mermaid and HTML fenced blocks, then renders Markdown.
func renderMarkdown(md string) template.HTML {
	md = reMermaid.ReplaceAllStringFunc(md, func(m string) string {
		sub := reMermaid.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		return `<pre class="mermaid">` + sub[1] + `</pre>`
	})
	md = reHTMLBlock.ReplaceAllStringFunc(md, func(m string) string {
		sub := reHTMLBlock.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		escaped := html.EscapeString(sub[1])
		return `<iframe sandbox="allow-scripts allow-same-origin" ` +
			`style="width:100%;border:none;min-height:300px;border-radius:8px" ` +
			`srcdoc="` + escaped + `"></iframe>`
	})

	var buf bytes.Buffer
	if err := gm.Convert([]byte(md), &buf); err != nil {
		return template.HTML(html.EscapeString(md))
	}
	return template.HTML(buf.String()) //nolint:gosec
}

func timeAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// ─── Templates ───────────────────────────────────────────────────────────────

const indexTmpl = `{{define "index"}}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Study Queue</title>
<style>
*{box-sizing:border-box;margin:0;padding:0}
body{font-family:system-ui,sans-serif;background:#0f0f0f;color:#e0e0e0;min-height:100vh;padding:1rem}
header{max-width:720px;margin:0 auto 2rem;padding-top:1.5rem}
h1{font-size:1.5rem;font-weight:700;color:#fff;margin-bottom:1.25rem}
.form{display:flex;gap:.5rem;flex-wrap:wrap;align-items:center}
.form input[type=text]{flex:1;min-width:200px;padding:.5rem .75rem;background:#1a1a1a;border:1px solid #333;border-radius:6px;color:#e0e0e0;font-size:.95rem}
.form input[type=text]:focus{outline:none;border-color:#555}
.radios{display:flex;gap:.75rem;align-items:center;color:#aaa;font-size:.9rem}
.radios label{cursor:pointer;display:flex;align-items:center;gap:.3rem}
.btn{padding:.5rem 1rem;border:none;border-radius:6px;cursor:pointer;font-size:.9rem;font-weight:600}
.btn-primary{background:#3b82f6;color:#fff}.btn-primary:hover{background:#2563eb}
.btn-sm{padding:.3rem .7rem;font-size:.8rem}
.btn-ghost{background:#1f1f1f;color:#ccc;border:1px solid #333}.btn-ghost:hover{background:#2a2a2a}
main{max-width:720px;margin:0 auto}
.section{margin-bottom:1.5rem}
.section-title{font-size:.7rem;font-weight:700;letter-spacing:.1em;color:#666;text-transform:uppercase;padding:.5rem 0;border-bottom:1px solid #1f1f1f;margin-bottom:.5rem}
.section-title span{color:#888;font-weight:400}
.topic-row{display:flex;align-items:center;gap:.75rem;padding:.6rem .75rem;border-radius:6px;text-decoration:none;color:inherit;transition:background .15s}
.topic-row:hover{background:#1a1a1a}
.topic-title{flex:1;font-size:.95rem;color:#e0e0e0}
.badge{font-size:.7rem;padding:.2rem .5rem;border-radius:4px;font-weight:600;text-transform:uppercase}
.badge.free{background:#14532d;color:#4ade80}.badge.paid{background:#1e1b4b;color:#a5b4fc}
.badge.ready{background:#14532d;color:#4ade80}.badge.generating{background:#78350f;color:#fcd34d}
.badge.queued{background:#1f2937;color:#9ca3af}.badge.archived{background:#1f1f1f;color:#6b7280}
.time{font-size:.8rem;color:#555}
details>summary{list-style:none;cursor:pointer}.details>summary::-webkit-details-marker{display:none}
.spinner{display:inline-block;width:.8rem;height:.8rem;border:2px solid #555;border-top-color:#fcd34d;border-radius:50%;animation:spin 1s linear infinite;margin-right:.4rem}
@keyframes spin{to{transform:rotate(360deg)}}
@media(max-width:480px){.form{flex-direction:column;align-items:stretch}.form input[type=text]{min-width:unset}}
</style>
</head>
<body>
<header>
  <h1>Study Queue</h1>
  <form class="form" id="add-form" method="POST" action="/topics/new">
    <input type="hidden" name="api_key" id="form-api-key">
    <input type="text" name="title" placeholder="Add a topic…" required autocomplete="off">
    <div class="radios">
      <label><input type="radio" name="tier" value="free" checked> Free</label>
      <label><input type="radio" name="tier" value="paid"> Paid</label>
    </div>
    <button class="btn btn-primary" type="submit">Add</button>
  </form>
  <div id="key-row" style="margin-top:.6rem;display:none">
    <input type="text" id="key-input" placeholder="API key" style="font-size:.8rem;padding:.3rem .5rem;background:#1a1a1a;border:1px solid #333;border-radius:4px;color:#aaa;width:22rem" autocomplete="off">
    <button onclick="saveKey()" style="margin-left:.4rem;font-size:.8rem;padding:.3rem .6rem;background:#1f1f1f;border:1px solid #333;border-radius:4px;color:#ccc;cursor:pointer">Save</button>
  </div>
<script>
(function(){
  var k = '';
  try { k = localStorage.getItem('study_api_key') || ''; } catch(e){}
  document.getElementById('form-api-key').value = k;
  if (!k) document.getElementById('key-row').style.display = 'block';
})();
function saveKey(){
  var v = document.getElementById('key-input').value.trim();
  if (!v) return;
  try { localStorage.setItem('study_api_key', v); } catch(e){}
  document.getElementById('form-api-key').value = v;
  document.getElementById('key-row').style.display = 'none';
}
</script>
</header>
<main>
  {{if .Ready}}
  <div class="section">
    <div class="section-title">Ready <span>({{len .Ready}})</span></div>
    {{range .Ready}}
    <a class="topic-row" href="/topics/{{.ID}}">
      <span class="topic-title">{{.Title}}</span>
      <span class="badge {{.Tier}}">{{.Tier}}</span>
      <span class="time">{{timeAgo .CreatedAt}}</span>
    </a>
    {{end}}
  </div>
  {{end}}

  {{if .Generating}}
  <div class="section">
    <div class="section-title">Generating <span>({{len .Generating}})</span></div>
    {{range .Generating}}
    <div class="topic-row">
      <span class="spinner"></span>
      <span class="topic-title">{{.Title}}</span>
      <span class="badge {{.Tier}}">{{.Tier}}</span>
    </div>
    {{end}}
  </div>
  {{end}}

  {{if .Queued}}
  <div class="section">
    <div class="section-title">Queued <span>({{len .Queued}})</span></div>
    {{range .Queued}}
    <div class="topic-row">
      <span class="topic-title">{{.Title}}</span>
      <span class="badge {{.Tier}}">{{.Tier}}</span>
      <span class="time">{{timeAgo .CreatedAt}}</span>
    </div>
    {{end}}
  </div>
  {{end}}

  {{if .Archived}}
  <details class="section">
    <summary class="section-title" style="cursor:pointer">Archived <span>({{len .Archived}})</span></summary>
    {{range .Archived}}
    <a class="topic-row" href="/topics/{{.ID}}">
      <span class="topic-title" style="color:#6b7280">{{.Title}}</span>
      <span class="badge archived">archived</span>
      <span class="time">{{timeAgo .CreatedAt}}</span>
    </a>
    {{end}}
  </details>
  {{end}}

  {{if and (not .Ready) (not .Generating) (not .Queued) (not .Archived)}}
  <p style="color:#555;text-align:center;padding:3rem 0">No topics yet. Add your first one above.</p>
  {{end}}
</main>

{{if .Generating}}
<script>setTimeout(()=>location.reload(),8000)</script>
{{end}}
</body>
</html>{{end}}`

const topicTmpl = `{{define "topic"}}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Topic.Title}}</title>
<script src="https://cdn.jsdelivr.net/npm/mermaid@11.4.1/dist/mermaid.min.js"></script>
<script>mermaid.initialize({startOnLoad:true,theme:'dark'});</script>
<style>
*{box-sizing:border-box;margin:0;padding:0}
body{font-family:system-ui,sans-serif;background:#0f0f0f;color:#e0e0e0;min-height:100vh;padding:1rem}
.container{max-width:760px;margin:0 auto;padding-top:1rem}
nav{margin-bottom:1.5rem}
nav a{color:#3b82f6;text-decoration:none;font-size:.9rem}.nav a:hover{text-decoration:underline}
.meta{display:flex;gap:.5rem;align-items:center;flex-wrap:wrap;margin-bottom:1.5rem}
h1{font-size:1.6rem;font-weight:700;color:#fff;margin-bottom:.75rem;line-height:1.3}
.badge{font-size:.7rem;padding:.2rem .5rem;border-radius:4px;font-weight:600;text-transform:uppercase}
.badge.free{background:#14532d;color:#4ade80}.badge.paid{background:#1e1b4b;color:#a5b4fc}
.badge.ready{background:#14532d;color:#4ade80}.badge.generating{background:#78350f;color:#fcd34d}
.badge.queued{background:#1f2937;color:#9ca3af}.badge.archived{background:#1f1f1f;color:#6b7280}
.model{font-size:.75rem;color:#555}
.doc{line-height:1.7;font-size:.97rem}
.doc h1,.doc h2,.doc h3{color:#fff;margin:1.5rem 0 .5rem}
.doc h1{font-size:1.4rem}.doc h2{font-size:1.2rem}.doc h3{font-size:1.05rem}
.doc p{margin:.6rem 0;color:#ccc}
.doc ul,.doc ol{margin:.6rem 0 .6rem 1.5rem;color:#ccc}
.doc li{margin:.25rem 0}
.doc code{background:#1a1a1a;padding:.1rem .35rem;border-radius:4px;font-size:.88em;color:#a5f3fc}
.doc pre:not(.mermaid){background:#1a1a1a;border:1px solid #2a2a2a;border-radius:8px;padding:1rem;overflow-x:auto;margin:1rem 0}
.doc pre code{background:none;padding:0;color:#e0e0e0}
.doc pre.mermaid{background:transparent;border:none;padding:0;text-align:center;margin:1.5rem 0}
.doc iframe{margin:1.5rem 0;border-radius:8px;background:#1a1a1a}
.doc blockquote{border-left:3px solid #333;padding-left:1rem;color:#888;margin:1rem 0}
.doc table{border-collapse:collapse;width:100%;margin:1rem 0}
.doc th,.doc td{border:1px solid #2a2a2a;padding:.5rem .75rem;text-align:left;color:#ccc}
.doc th{background:#1a1a1a;color:#e0e0e0}
.doc a{color:#3b82f6}
.actions{display:flex;gap:.75rem;flex-wrap:wrap;margin-top:2rem;padding-top:1.5rem;border-top:1px solid #1f1f1f}
.btn{padding:.5rem 1rem;border:none;border-radius:6px;cursor:pointer;font-size:.9rem;font-weight:600}
.btn-primary{background:#3b82f6;color:#fff}.btn-primary:hover{background:#2563eb}
.btn-ghost{background:#1f1f1f;color:#ccc;border:1px solid #333}.btn-ghost:hover{background:#2a2a2a}
.status-box{text-align:center;padding:3rem 1rem;color:#666}
.status-box .label{font-size:1.1rem;margin-bottom:.5rem;color:#ccc}
.spinner{display:inline-block;width:1.5rem;height:1.5rem;border:3px solid #333;border-top-color:#fcd34d;border-radius:50%;animation:spin 1s linear infinite;margin-bottom:1rem}
@keyframes spin{to{transform:rotate(360deg)}}
@media(max-width:480px){.actions{flex-direction:column}}
</style>
</head>
<body>
<div class="container">
  <nav><a href="/">← Back</a></nav>
  <h1>{{.Topic.Title}}</h1>
  <div class="meta">
    <span class="badge {{.Topic.Tier}}">{{.Topic.Tier}}</span>
    <span class="badge {{.Topic.Status}}">{{.Topic.Status}}</span>
    {{if .Model}}<span class="model">via {{.Model}}</span>{{end}}
  </div>

  {{if eq .Topic.Status "ready"}}
  <div class="doc">{{.HTML}}</div>
  <div class="actions">
    <form method="POST" action="/api/topics/{{.Topic.ID}}/regenerate">
      <input type="hidden" name="api_key" class="page-api-key">
      <button class="btn btn-ghost" type="submit">Regenerate with Claude</button>
    </form>
    <form method="POST" action="/api/topics/{{.Topic.ID}}/archive">
      <input type="hidden" name="api_key" class="page-api-key">
      <button class="btn btn-ghost" type="submit">Archive</button>
    </form>
    <form method="POST" action="/topics/{{.Topic.ID}}/delete" onsubmit="return confirm('Delete this topic and its docs?')">
      <input type="hidden" name="api_key" class="page-api-key">
      <button class="btn btn-ghost" type="submit" style="color:#ef4444">Delete</button>
    </form>
  </div>
<script>
(function(){
  var k=''; try{k=localStorage.getItem('study_api_key')||'';}catch(e){}
  document.querySelectorAll('.page-api-key').forEach(function(el){el.value=k;});
})();
</script>

  {{else if eq .Topic.Status "archived"}}
  <div class="doc">{{.HTML}}</div>
  <div class="actions">
    <span class="badge archived" style="padding:.4rem .75rem">Archived</span>
    <form method="POST" action="/topics/{{.Topic.ID}}/delete" onsubmit="return confirm('Delete this topic and its docs?')">
      <input type="hidden" name="api_key" class="page-api-key">
      <button class="btn btn-ghost" type="submit" style="color:#ef4444">Delete</button>
    </form>
  </div>

  {{else}}
  <div class="status-box">
    <div class="spinner"></div>
    <div class="label">{{if eq .Topic.Status "generating"}}Generating your doc…{{else}}Queued for generation…{{end}}</div>
    <p style="font-size:.85rem;color:#555">This page refreshes automatically.</p>
  </div>
  <div class="actions" style="margin-top:1rem">
    <form method="POST" action="/topics/{{.Topic.ID}}/delete" onsubmit="return confirm('Delete this topic?')">
      <input type="hidden" name="api_key" class="page-api-key">
      <button class="btn btn-ghost" type="submit" style="color:#ef4444">Delete</button>
    </form>
  </div>
  <meta http-equiv="refresh" content="8">
  {{end}}
</div>
</body>
</html>{{end}}`
