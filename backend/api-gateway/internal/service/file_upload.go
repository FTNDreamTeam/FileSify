package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	storagepb "gen/data-storage-service-gen"
	userpb "gen/user-service-gen"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/cache"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	ErrUnauthorized    = errors.New("invalid or expired token")
	ErrFileTooLarge    = errors.New("file exceeds the 100MB limit")
	ErrQuotaExceeded   = errors.New("remaining quota is less than file size")
	ErrUpstreamFailed  = errors.New("downstream service error")
	ErrInvalidFileType = errors.New("file type not allowed (whitelist rejection)")
	ErrCorruptedFile   = errors.New("file content does not match its extension")
)

const kb = 1_000
const mb = 1_000 * kb
const maxUploadSize = 100 * mb

type UploadInput struct {
	Token       string
	Filename    string
	MimeType    string
	FolderPath  string
	FileSize    int64
	FileContent io.Reader
}

type FileUploadService struct {
	storageClient storagepb.StorageServiceClient
	userClient    userpb.UserServiceClient
	tokenCache    *cache.Cache
	quotaCache    *cache.QuotaCache
}

func NewFileUploadService(storageClient storagepb.StorageServiceClient, userClient userpb.UserServiceClient) *FileUploadService {
	return &FileUploadService{
		storageClient: storageClient,
		userClient:    userClient,
		tokenCache:    cache.New(60 * time.Second),
		quotaCache:    cache.NewQuotaCache(60 * time.Second),
	}
}

// validateTokenWithFallback validates a token via user-service, falling
// back to a 60s in-memory cache when user-service is unreachable
func (s *FileUploadService) validateTokenWithFallback(ctx context.Context, token string) (string, error) {
	authResp, err := s.userClient.ValidateToken(ctx, &userpb.ValidateTokenRequest{Token: token})
	if err == nil && authResp.GetUserId() != "" {
		s.tokenCache.Set(token, authResp.GetUserId())
		return authResp.GetUserId(), nil
	}
	if userID, ok := s.tokenCache.Get(token); ok {
		slog.Warn("fallback_triggered", "event", "resilience.fallback", "service", "user-service", "operation", "validate_token", "user_id", userID, "reason", "cached", "status", "failure")
		return userID, nil
	}
	return "", ErrUnauthorized
}

// checkQuotaWithFallback returns whether the user has room for fileSize.
// Falls back to last-known cached quota, then optimistic allow if cache is cold
func (s *FileUploadService) checkQuotaWithFallback(ctx context.Context, userID string, fileSize int64) bool {
	resp, err := s.userClient.CheckStorageQuota(ctx, &storagepb.CheckStorageQuotaRequest{UserId: userID})
	if err == nil {
		quota := resp.GetQuota()
		s.quotaCache.Set(userID, quota)
		return int64(quota) >= fileSize/mb
	}

	if quota, ok := s.quotaCache.Get(userID); ok {
		slog.Warn("fallback_triggered", "event", "resilience.fallback", "service", "user-service", "operation", "check_quota", "user_id", userID, "quota_mb", quota, "reason", "cached", "status", "failure")
		return int64(quota) >= fileSize/mb
	}

	slog.Warn("fallback_triggered", "event", "resilience.fallback", "service", "user-service", "operation", "check_quota", "user_id", userID, "reason", "optimistic_allow", "status", "failure")
	return true
}

func (s *FileUploadService) Upload(context context.Context, input UploadInput) error {

	userID, err := s.validateTokenWithFallback(context, input.Token)
	if err != nil {
		return err
	}

	if input.FileSize > maxUploadSize {
		return ErrFileTooLarge
	}

	ext := strings.ToLower(filepath.Ext(input.Filename))
	allowedExtensions := map[string]bool{
		// Images
		".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".svg": true, ".bmp": true, ".tiff": true, ".ico": true,
		// Documents
		".pdf": true, ".txt": true, ".csv": true, ".md": true, ".json": true, ".xml": true, ".rtf": true,
		".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true, ".odt": true, ".ods": true,
		// Archives
		".zip": true, ".tar": true, ".gz": true, ".7z": true, ".rar": true,
		// Audio
		".mp3": true, ".wav": true, ".ogg": true, ".flac": true, ".m4a": true,
		// Video
		".mp4": true, ".mkv": true, ".webm": true, ".avi": true, ".mov": true,
	}
	if !allowedExtensions[ext] {
		return ErrInvalidFileType
	}

	headerBuffer := make([]byte, 512)
	n, err := input.FileContent.Read(headerBuffer)
	if err != nil && err != io.EOF {
		return fmt.Errorf("failed to read file header: %w", err)
	}

	detectedMime := http.DetectContentType(headerBuffer[:n])

	allowedMimes := []string{
		// Images
		"image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "image/tiff", "image/x-icon", "image/svg+xml",
		// Documents
		"application/pdf", "text/plain", "text/csv", "text/markdown", "application/json", "text/xml", "application/xml", "application/rtf",
		"application/msword", "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"application/vnd.ms-excel", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"application/vnd.ms-powerpoint", "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		"application/vnd.oasis.opendocument.text", "application/vnd.oasis.opendocument.spreadsheet",
		// Archives
		"application/zip", "application/x-tar", "application/gzip", "application/x-7z-compressed", "application/vnd.rar", "application/x-rar-compressed",
		// Audio
		"audio/mpeg", "audio/wav", "audio/ogg", "audio/flac", "audio/x-m4a",
		// Video
		"video/mp4", "video/x-matroska", "video/webm", "video/x-msvideo", "video/quicktime",
		// Fallback for unknown but safe binaries
		"application/octet-stream",
	}

	isAllowed := false
	for _, allowed := range allowedMimes {
		if strings.HasPrefix(detectedMime, allowed) {
			isAllowed = true
			break
		}
	}

	if !isAllowed {
		return ErrCorruptedFile
	}

	input.FileContent = io.MultiReader(bytes.NewReader(headerBuffer[:n]), input.FileContent)

	if !s.checkQuotaWithFallback(context, userID, input.FileSize) {
		return ErrQuotaExceeded
	}

	stream, err := s.storageClient.UploadFile(context) //Opens a RPC stream to storageClient
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUpstreamFailed, err)
	}

	now := time.Now().UTC()
	err = stream.Send(&storagepb.UploadFileRequest{ //Sends metadata through the stream to storage client
		Data: &storagepb.UploadFileRequest_Metadata{
			Metadata: &storagepb.FileMetaData{
				Name:          input.Filename,
				MimeType:      detectedMime,
				Path:          input.FolderPath,
				UserId:        userID,
				TimeCreatedAt: timestamppb.New(now),
				DateCreatedAt: &date.Date{
					Year:  int32(now.Year()),
					Month: int32(now.Month()),
					Day:   int32(now.Day()),
				},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("%w: Failed while streaming metadata: %v", ErrUpstreamFailed, err)
	}

	hasher := sha256.New()
	teeReader := io.TeeReader(input.FileContent, hasher)

	buf := make([]byte, 32*1024) //32kb for the buffer
	for {
		// Check if the HTTP request was canceled by the timeout middleware
		select {
		case <-context.Done():
			return fmt.Errorf("upload aborted: client disconnected (%w)", context.Err())
		default:
		}

		n, readErr := teeReader.Read(buf) //Starts reading the file
		if n > 0 {
			sendErr := stream.Send(&storagepb.UploadFileRequest{ //Sends part of file through RPC to storage client
				Data: &storagepb.UploadFileRequest_Content{
					buf[:n],
				},
			})
			if sendErr != nil {
				return fmt.Errorf("%w: Failed while streaming chunks: %v", ErrUpstreamFailed, sendErr)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf(": Error reading file stream: %w", readErr)
		}
	}

	//test := hasher.Sum(nil)
	//test[31]++
	//checksum := hex.EncodeToString(test)
	checksum := hex.EncodeToString(hasher.Sum(nil))
	if err := stream.Send(&storagepb.UploadFileRequest{
		Data: &storagepb.UploadFileRequest_Metadata{
			Metadata: &storagepb.FileMetaData{
				Checksum: checksum,
			},
		},
	}); err != nil {
		return fmt.Errorf("Couldn't generate checksum for file:%v", err)
	}

	if _, err := stream.CloseAndRecv(); err != nil {
		return fmt.Errorf("%w: Storage service rejected upload: %v", ErrUpstreamFailed, err)
	}

	return nil
}
