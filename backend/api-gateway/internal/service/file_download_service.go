package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	storagepb "gen/data-storage-service-gen"
)

var ErrPreviewNotSupported = errors.New("preview not supported for this file type")

type FileDownloadService struct {
	storageClient storagepb.StorageServiceClient
}

func NewFileDownloadService(storageClient storagepb.StorageServiceClient) *FileDownloadService {
	return &FileDownloadService{storageClient: storageClient}
}

type DownloadInput struct {
	Token   string
	Path    string
	Preview bool
}

func (s *FileDownloadService) Download(ctx context.Context, w http.ResponseWriter, input DownloadInput) error {
	stream, err := s.storageClient.DownloadFile(ctx, &storagepb.DownloadFileRequest{
		Path:  input.Path,
		Token: &input.Token,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUpstreamFailed, err)
	}

	first, err := stream.Recv()
	if err != nil {
		return fmt.Errorf("%w: failed to read metadata: %v", ErrUpstreamFailed, err)
	}
	meta := first.GetMetadata()
	if meta == nil {
		return fmt.Errorf("%w: storage sent no metadata", ErrUpstreamFailed)
	}

	// Preview: validate MIME whitelist BEFORE any headers go out
	disposition := "attachment"
	if input.Preview {
		if !isPreviewableMime(meta.MimeType) {
			return ErrPreviewNotSupported
		}
		disposition = "inline"
	}

	if meta.MimeType != "" {
		w.Header().Set("Content-Type", meta.MimeType)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if meta.Size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	}
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`%s; filename="%s"`, disposition, sanitizeFilename(meta.Name)))

	for {
		// Check if the HTTP request was canceled
		select {
		case <-ctx.Done():
			return fmt.Errorf("download aborted: %w", ctx.Err())
		default:
		}

		msg, recvErr := stream.Recv()
		if recvErr == io.EOF {
			return nil
		}
		if recvErr != nil {
			return fmt.Errorf("stream error mid-download: %w", recvErr)
		}
		if chunk := msg.GetChunk(); len(chunk) > 0 {
			if _, werr := w.Write(chunk); werr != nil {
				return werr
			}
		}
	}
}

func isPreviewableMime(m string) bool {
	if strings.HasPrefix(m, "text/") {
		return true
	}
	if strings.HasPrefix(m, "image/") && m != "image/svg+xml" {
		return true
	}
	return false
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, `"`, `'`)
	var b strings.Builder
	for _, r := range name {
		if r < 32 || r == 127 {
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	if out == "" {
		out = "download"
	}
	return out
}
