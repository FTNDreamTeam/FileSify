package http

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/service"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
)

type FileDownloadHandler struct {
	downloadService *service.FileDownloadService
}

func NewFileDownloadHandler(downloadService *service.FileDownloadService) *FileDownloadHandler {
	return &FileDownloadHandler{downloadService: downloadService}
}

func (h *FileDownloadHandler) RegisterRoutes(mux *runtime.ServeMux) error {
	return mux.HandlePath("GET", "/api/storage/file/download", h.handleDownload)
}

func (h *FileDownloadHandler) handleDownload(w http.ResponseWriter, r *http.Request, _ map[string]string) {
	token := r.URL.Query().Get("token")
	if token == "" {
		token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if token == "" {
		slog.Warn("validation_failure", "event", "gateway.download.validation", "field", "authorization", "reason", "missing", "status", "failure")
		http.Error(w, "Missing authorization token", http.StatusUnauthorized)
		return
	}

	path := r.URL.Query().Get("path")
	if path == "" {
		slog.Warn("validation_failure", "event", "gateway.download.validation", "field", "path", "reason", "missing", "status", "failure")
		http.Error(w, "Missing 'path' query parameter", http.StatusBadRequest)
		return
	}

	preview := r.URL.Query().Get("preview") == "true"

	if err := h.downloadService.Download(r.Context(), w, service.DownloadInput{
		Token:   token,
		Path:    path,
		Preview: preview,
	}); err != nil {
		if errors.Is(err, service.ErrPreviewNotSupported) {
			slog.Warn("validation_failure", "event", "gateway.download.validation", "field", "preview", "reason", "unsupported_mime", "status", "failure")
			http.Error(w, "Preview not available for this file type", http.StatusUnsupportedMediaType)
			return
		}
		slog.Error("state_unexpected", "event", "gateway.state.unexpected", "reason", "download_failed", "error", err.Error(), "status", "failure")
		http.Error(w, "Download failed", http.StatusBadGateway)
	}
}
