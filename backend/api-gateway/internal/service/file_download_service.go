package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	storagepb "gen/data-storage-service-gen"
)

type FileDownloadService struct {
	storageClient storagepb.StorageServiceClient
}

func NewFileDownloadService(storageClient storagepb.StorageServiceClient) *FileDownloadService {
	return &FileDownloadService{storageClient: storageClient}
}

type DownloadInput struct {
	Token string
	Path  string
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

	if meta.MimeType != "" {
		w.Header().Set("Content-Type", meta.MimeType)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if meta.Size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	}
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="%s"`, sanitizeFilename(meta.Name)))

	for {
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
