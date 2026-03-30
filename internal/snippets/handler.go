package snippets

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Handler provides HTTP handlers for snippet operations.
type Handler struct {
	store  *Store
	logger *slog.Logger
}

func NewHandler(store *Store, logger *slog.Logger) *Handler {
	return &Handler{store: store, logger: logger}
}

// ServeHTTP routes snippet requests.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Extract snippet ID from path: /snippets/ or /snippets/{id}
	subpath := strings.TrimPrefix(r.URL.Path, "/snippets")
	subpath = strings.Trim(subpath, "/")

	switch {
	case r.Method == http.MethodGet && subpath == "":
		h.handleList(w, r)
	case r.Method == http.MethodPost && subpath == "":
		h.handleCreate(w, r)
	case r.Method == http.MethodGet && subpath != "":
		h.handleGet(w, r, subpath)
	case r.Method == http.MethodDelete && subpath != "":
		h.handleDelete(w, r, subpath)
	case r.Method == http.MethodPost && subpath != "" && r.URL.Query().Get("_method") == "DELETE":
		h.handleDelete(w, r, subpath)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	snippets := h.store.List()
	if snippets == nil {
		snippets = []*Snippet{}
	}

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(snippets)
		return
	}

	// HTML response
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html><html><head><title>Snippets - Local Exchange</title>
<style>
body{font-family:system-ui;background:#1a1a2e;color:#e0e0e0;margin:2rem}
a{color:#64b5f6;text-decoration:none}a:hover{text-decoration:underline}
.card{background:#16213e;padding:1rem;border-radius:8px;margin:0.5rem 0}
.create{margin:1rem 0;padding:1rem;background:#16213e;border-radius:8px}
textarea{width:100%%;min-height:80px;background:#0f3460;color:#e0e0e0;border:1px solid #444;border-radius:4px;padding:0.5rem;box-sizing:border-box}
input,select{padding:0.5rem;background:#0f3460;color:#e0e0e0;border:1px solid #444;border-radius:4px;margin:0.3rem 0}
button{background:#e94560;color:white;border:none;padding:0.4rem 1rem;border-radius:4px;cursor:pointer}
button:hover{background:#c73e54}
.meta{font-size:0.85em;color:#999}
nav{margin-bottom:1rem}nav a{margin-right:1rem}
</style></head><body>`)
	fmt.Fprintf(w, `<nav><a href="/files/">Files</a> <a href="/snippets/">Snippets</a> <a href="/logout">Logout</a></nav>`)
	fmt.Fprintf(w, `<h2>Snippets</h2>`)

	// Create form
	fmt.Fprintf(w, `<div class="create">
<form method="POST" action="/snippets/">
<input type="text" name="label" placeholder="Label (optional)" style="width:100%%"><br>
<textarea name="content" placeholder="Paste your text here..." required></textarea><br>
<label>Expires in: </label>
<select name="ttl">
<option value="3600">1 hour</option>
<option value="86400" selected>24 hours</option>
<option value="604800">7 days</option>
</select>
<button type="submit">Share Snippet</button>
</form></div>`)

	// List
	for _, sn := range snippets {
		label := sn.Label
		if label == "" {
			label = sn.ID[:8]
		}
		fmt.Fprintf(w, `<div class="card">
<strong><a href="/snippets/%s">%s</a></strong>
<span class="meta"> — created %s, expires %s</span>
<form method="POST" action="/snippets/%s?_method=DELETE" style="display:inline">
<button style="background:#555;padding:0.2rem 0.5rem;font-size:0.85em">Delete</button>
</form></div>`, sn.ID, label, sn.CreatedAt.Format("15:04"), sn.ExpiresAt.Format("15:04"), sn.ID)
	}

	if len(snippets) == 0 {
		fmt.Fprintf(w, `<p style="color:#666">No snippets yet. Create one above.</p>`)
	}

	fmt.Fprintf(w, `</body></html>`)
}

func (h *Handler) handleCreate(w http.ResponseWriter, r *http.Request) {
	contentType := r.Header.Get("Content-Type")

	var label, content string
	var ttlSeconds int64

	if strings.Contains(contentType, "application/json") {
		var req struct {
			Label   string `json:"label"`
			Content string `json:"content"`
			TTL     int64  `json:"ttl"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		label = req.Label
		content = req.Content
		ttlSeconds = req.TTL
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		label = r.FormValue("label")
		content = r.FormValue("content")
		if v := r.FormValue("ttl"); v != "" {
			fmt.Sscanf(v, "%d", &ttlSeconds)
		}
	}

	if content == "" {
		http.Error(w, "content is required", http.StatusBadRequest)
		return
	}

	ttl := time.Duration(ttlSeconds) * time.Second
	snippet, err := h.store.Create(label, content, ttl)
	if err != nil {
		h.logger.Error("create snippet failed", "error", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	h.logger.Info("snippet created", "id", snippet.ID)

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") || strings.Contains(contentType, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(snippet)
		return
	}

	http.Redirect(w, r, "/snippets/", http.StatusSeeOther)
}

func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request, id string) {
	snippet, err := h.store.Get(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(snippet)
		return
	}

	// HTML view
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	label := snippet.Label
	if label == "" {
		label = snippet.ID[:8]
	}
	fmt.Fprintf(w, `<!DOCTYPE html><html><head><title>Snippet: %s</title>
<style>
body{font-family:system-ui;background:#1a1a2e;color:#e0e0e0;margin:2rem}
a{color:#64b5f6;text-decoration:none}
pre{background:#0f3460;padding:1rem;border-radius:8px;overflow-x:auto;white-space:pre-wrap;word-wrap:break-word}
button{background:#e94560;color:white;border:none;padding:0.4rem 1rem;border-radius:4px;cursor:pointer}
.meta{color:#999;font-size:0.85em}
nav{margin-bottom:1rem}nav a{margin-right:1rem}
</style></head><body>`, label)
	fmt.Fprintf(w, `<nav><a href="/files/">Files</a> <a href="/snippets/">Snippets</a> <a href="/logout">Logout</a></nav>`)
	fmt.Fprintf(w, `<h2>%s</h2>`, label)
	fmt.Fprintf(w, `<p class="meta">Created: %s | Expires: %s</p>`, snippet.CreatedAt.Format("2006-01-02 15:04"), snippet.ExpiresAt.Format("2006-01-02 15:04"))
	fmt.Fprintf(w, `<pre id="content">%s</pre>`, snippet.Content)
	fmt.Fprintf(w, `<button onclick="navigator.clipboard.writeText(document.getElementById('content').textContent)">Copy to Clipboard</button>`)
	fmt.Fprintf(w, ` <a href="/snippets/">Back</a></body></html>`)
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request, id string) {
	if err := h.store.Delete(id); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	h.logger.Info("snippet deleted", "id", id)

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
		return
	}

	http.Redirect(w, r, "/snippets/", http.StatusSeeOther)
}
