package files

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Handler provides HTTP handlers for file operations.
type Handler struct {
	svc           *Service
	logger        *slog.Logger
	maxUploadSize int64
}

func NewHandler(svc *Service, logger *slog.Logger, maxUploadSize int64) *Handler {
	return &Handler{
		svc:           svc,
		logger:        logger,
		maxUploadSize: maxUploadSize,
	}
}

// ServeHTTP routes file requests based on method.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Strip the /files/ prefix to get the subpath
	subpath := strings.TrimPrefix(r.URL.Path, "/files")
	subpath = strings.TrimPrefix(subpath, "/")

	switch r.Method {
	case http.MethodGet:
		h.handleGet(w, r, subpath)
	case http.MethodPost:
		h.handleUpload(w, r, subpath)
	case http.MethodDelete:
		h.handleDelete(w, r, subpath)
	case http.MethodPut:
		h.handleMkdir(w, r, subpath)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request, subpath string) {
	info, err := h.svc.Stat(subpath)
	if err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		h.logger.Error("stat failed", "path", subpath, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	if info.IsDir {
		h.handleList(w, r, subpath)
		return
	}

	h.handleDownload(w, r, subpath)
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request, subpath string) {
	files, err := h.svc.List(subpath)
	if err != nil {
		h.logger.Error("list failed", "path", subpath, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if files == nil {
		files = []FileInfo{}
	}

	// Determine parent path for breadcrumbs
	parentPath := ""
	if subpath != "" && subpath != "." {
		parentPath = filepath.ToSlash(filepath.Dir(subpath))
		if parentPath == "." {
			parentPath = ""
		}
	}

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"path":   subpath,
			"parent": parentPath,
			"files":  files,
		})
		return
	}

	// HTML response
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html><html><head><title>Files - /%s</title>
<style>
body{font-family:system-ui;background:#1a1a2e;color:#e0e0e0;margin:2rem}
a{color:#64b5f6;text-decoration:none}a:hover{text-decoration:underline}
table{border-collapse:collapse;width:100%%}
th,td{text-align:left;padding:0.5rem 1rem;border-bottom:1px solid #333}
th{color:#e94560}
.actions form{display:inline}
.actions button{background:#e94560;color:white;border:none;padding:0.3rem 0.8rem;border-radius:4px;cursor:pointer}
.upload{margin:1rem 0;padding:1rem;background:#16213e;border-radius:8px}
.breadcrumb{margin-bottom:1rem}
nav{margin-bottom:1rem}nav a{margin-right:1rem}
.toast{position:fixed;top:1rem;right:1rem;background:#e94560;color:white;padding:0.5rem 1rem;border-radius:4px;display:none;z-index:999}
#ws-status{font-size:0.8em;color:#666}
</style></head><body>
<div class="toast" id="toast"></div>`, subpath)

	// Navigation
	fmt.Fprintf(w, `<nav><a href="/files/">Files</a> <a href="/snippets/">Snippets</a> <span id="ws-status"></span> <a href="/logout" style="float:right">Logout</a></nav>`)

	// Breadcrumbs
	fmt.Fprintf(w, `<div class="breadcrumb"><a href="/files/">root</a>`)
	if subpath != "" && subpath != "." {
		parts := strings.Split(subpath, "/")
		for i, part := range parts {
			path := strings.Join(parts[:i+1], "/")
			fmt.Fprintf(w, ` / <a href="/files/%s">%s</a>`, path, part)
		}
	}
	fmt.Fprintf(w, `</div>`)

	// Upload form
	fmt.Fprintf(w, `<div class="upload">
<form method="POST" action="/files/%s" enctype="multipart/form-data">
<input type="file" name="file" multiple>
<button type="submit">Upload</button>
</form></div>`, subpath)

	// File table
	fmt.Fprintf(w, `<table><thead><tr><th>Name</th><th>Size</th><th>Modified</th><th>Actions</th></tr></thead><tbody>`)

	if subpath != "" && subpath != "." {
		fmt.Fprintf(w, `<tr><td><a href="/files/%s">..</a></td><td></td><td></td><td></td></tr>`, parentPath)
	}

	for _, f := range files {
		if f.IsDir {
			fmt.Fprintf(w, `<tr><td>📁 <a href="/files/%s">%s/</a></td><td>-</td><td>%s</td>`,
				f.Path, f.Name, f.ModTime.Format("2006-01-02 15:04"))
		} else {
			fmt.Fprintf(w, `<tr><td>📄 <a href="/files/%s">%s</a></td><td>%s</td><td>%s</td>`,
				f.Path, f.Name, formatSize(f.Size), f.ModTime.Format("2006-01-02 15:04"))
		}
		fmt.Fprintf(w, `<td class="actions"><form method="POST" action="/files/%s?_method=DELETE" onsubmit="return confirm('Delete %s?')"><button>Delete</button></form></td></tr>`,
			f.Path, f.Name)
	}

	fmt.Fprintf(w, `</tbody></table>`)
	// WebSocket for live updates
	fmt.Fprintf(w, `<script>
(function(){
  var proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  var ws, retryDelay = 1000;
  function connect() {
    ws = new WebSocket(proto + '//' + location.host + '/ws');
    ws.onopen = function() {
      document.getElementById('ws-status').textContent = '(live)';
      retryDelay = 1000;
    };
    ws.onmessage = function(e) {
      var t = document.getElementById('toast');
      var ev = JSON.parse(e.data);
      t.textContent = ev.type + ': ' + ev.path;
      t.style.display = 'block';
      setTimeout(function(){ t.style.display='none'; }, 3000);
      setTimeout(function(){ location.reload(); }, 500);
    };
    ws.onclose = function() {
      document.getElementById('ws-status').textContent = '(reconnecting...)';
      setTimeout(connect, retryDelay);
      retryDelay = Math.min(retryDelay * 2, 30000);
    };
  }
  connect();
})();
</script>`)
	fmt.Fprintf(w, `</body></html>`)
}

func (h *Handler) handleDownload(w http.ResponseWriter, r *http.Request, subpath string) {
	reader, info, err := h.svc.Read(subpath)
	if err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		h.logger.Error("read failed", "path", subpath, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer reader.Close()

	contentType := mime.TypeByExtension(filepath.Ext(info.Name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, info.Name))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size))

	io.Copy(w, reader)
}

func (h *Handler) handleUpload(w http.ResponseWriter, r *http.Request, subpath string) {
	// Support method override for HTML forms (DELETE via POST)
	if r.URL.Query().Get("_method") == "DELETE" {
		h.handleDelete(w, r, subpath)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, h.maxUploadSize)

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		h.logger.Error("parse multipart failed", "error", err)
		http.Error(w, "upload too large or invalid", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()

	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		http.Error(w, "no files provided", http.StatusBadRequest)
		return
	}

	for _, fh := range files {
		src, err := fh.Open()
		if err != nil {
			h.logger.Error("open uploaded file failed", "name", fh.Filename, "error", err)
			http.Error(w, "failed to read upload", http.StatusInternalServerError)
			return
		}

		destPath := fh.Filename
		if subpath != "" {
			destPath = subpath + "/" + fh.Filename
		}

		err = h.svc.Write(destPath, src, h.maxUploadSize)
		src.Close()
		if err != nil {
			h.logger.Error("write file failed", "path", destPath, "error", err)
			http.Error(w, fmt.Sprintf("failed to save %s: %s", fh.Filename, err), http.StatusInternalServerError)
			return
		}

		h.logger.Info("file uploaded", "path", destPath, "size", fh.Size)
	}

	// Redirect back to the directory listing
	redirectPath := "/files/"
	if subpath != "" {
		redirectPath = "/files/" + subpath
	}
	http.Redirect(w, r, redirectPath, http.StatusSeeOther)
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request, subpath string) {
	if subpath == "" {
		http.Error(w, "cannot delete root", http.StatusForbidden)
		return
	}

	if err := h.svc.Delete(subpath); err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		h.logger.Error("delete failed", "path", subpath, "error", err)
		http.Error(w, fmt.Sprintf("delete failed: %s", err), http.StatusInternalServerError)
		return
	}

	h.logger.Info("file deleted", "path", subpath)

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
		return
	}

	// Redirect to parent directory
	parent := filepath.ToSlash(filepath.Dir(subpath))
	if parent == "." {
		parent = ""
	}
	http.Redirect(w, r, "/files/"+parent, http.StatusSeeOther)
}

func (h *Handler) handleMkdir(w http.ResponseWriter, r *http.Request, subpath string) {
	if subpath == "" {
		http.Error(w, "directory name required", http.StatusBadRequest)
		return
	}

	if err := h.svc.Mkdir(subpath); err != nil {
		h.logger.Error("mkdir failed", "path", subpath, "error", err)
		http.Error(w, fmt.Sprintf("mkdir failed: %s", err), http.StatusInternalServerError)
		return
	}

	h.logger.Info("directory created", "path", subpath)

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "created"})
		return
	}

	http.Redirect(w, r, "/files/"+subpath, http.StatusSeeOther)
}

func formatSize(bytes int64) string {
	const (
		kb = 1024
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case bytes >= gb:
		return fmt.Sprintf("%.1f GB", float64(bytes)/float64(gb))
	case bytes >= mb:
		return fmt.Sprintf("%.1f MB", float64(bytes)/float64(mb))
	case bytes >= kb:
		return fmt.Sprintf("%.1f KB", float64(bytes)/float64(kb))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
