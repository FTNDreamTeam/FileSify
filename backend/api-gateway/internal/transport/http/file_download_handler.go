package http

import (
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
		http.Error(w, "Missing authorization token", http.StatusUnauthorized)
		return
	}

	path := r.URL.Query().Get("path")
	if path == "" {
		http.Error(w, "Missing 'path' query parameter", http.StatusBadRequest)
		return
	}

	if err := h.downloadService.Download(r.Context(), w, service.DownloadInput{
		Token: token,
		Path:  path,
	}); err != nil {
		http.Error(w, "Download failed", http.StatusBadGateway)
	}
}
