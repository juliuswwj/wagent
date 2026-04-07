package media

import (
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/anthropics/wagent/internal/auth"
	"github.com/anthropics/wagent/internal/file"
)

// Handler serves media files with HTTP Range request support.
type Handler struct {
	fileSvc *file.Service
}

// NewHandler creates a media streaming handler.
func NewHandler(fileSvc *file.Service) *Handler {
	return &Handler{fileSvc: fileSvc}
}

// ServeHTTP handles media streaming requests.
// URL: /media/stream?path=/data/media/video.mp4
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user := auth.GetUser(r.Context())
	if user == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	filePath := r.URL.Query().Get("path")
	if filePath == "" {
		http.Error(w, "missing path parameter", http.StatusBadRequest)
		return
	}

	// Verify user has read permission via file service
	info, err := h.fileSvc.Stat(r.Context(), user.ID, filePath)
	if err != nil {
		if strings.Contains(err.Error(), "permission denied") {
			http.Error(w, "forbidden", http.StatusForbidden)
		} else {
			http.Error(w, "file not found", http.StatusNotFound)
		}
		return
	}
	if info.IsDir {
		http.Error(w, "cannot stream a directory", http.StatusBadRequest)
		return
	}

	// Resolve the absolute path for serving
	// We need to open the file ourselves since file.Service doesn't expose abs paths
	absPath, err := h.fileSvc.ResolveForServe(r.Context(), user.ID, filePath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	f, err := os.Open(absPath)
	if err != nil {
		http.Error(w, "cannot open file", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	// Set MIME type
	w.Header().Set("Content-Type", file.MimeType(filePath))
	w.Header().Set("Accept-Ranges", "bytes")

	// Use http.ServeContent which handles Range requests automatically
	http.ServeContent(w, r, info.Name, time.Unix(info.ModTime, 0), f)
}
