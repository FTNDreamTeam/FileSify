package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"math"
	"mime"
	"path"
	"strings"
	"time"

	pb "gen/data-storage-service-gen"
	userpb "gen/user-service-gen"

	"github.com/FTNDreamTeam/FileSify/backend/pkg/idempotency"

	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/internal/cache"
	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/internal/db"
	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/internal/search"
	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/internal/storage"
	"github.com/minio/minio-go/v7"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type StorageServer struct {
	pb.UnimplementedStorageServiceServer
	Store        storage.ObjectStore
	UserClient   userpb.UserServiceClient
	FileMeta     *mongo.Collection
	FolderMeta   *mongo.Collection
	SearchClient *search.Client
	tokenCache   *cache.Cache
	quotaCache   *cache.QuotaCache
	idemStore    *idempotency.Store
}

func NewStorageServer(store storage.ObjectStore,
	userClient userpb.UserServiceClient,
	fileMeta *mongo.Collection,
	folderMeta *mongo.Collection,
	searchClient *search.Client) *StorageServer {
	return &StorageServer{
		Store:        store,
		UserClient:   userClient,
		FileMeta:     fileMeta,
		FolderMeta:   folderMeta,
		SearchClient: searchClient,
		tokenCache:   cache.New(60 * time.Second),
		quotaCache:   cache.NewQuotaCache(60 * time.Second),
		idemStore:    idempotency.New(time.Hour),
	}
}

// validateTokenWithFallback validates a token via user-service, falling back
// to a short-lived in-memory cache when user-service is unreachable.
// Cached entries expire after 60s.
func (s *StorageServer) validateTokenWithFallback(ctx context.Context, token string) (string, error) {
	// 1. Try user-service
	valResp, err := s.UserClient.ValidateToken(ctx, &userpb.ValidateTokenRequest{Token: token})
	if err == nil && valResp.GetUserId() != "" {
		s.tokenCache.Set(token, valResp.GetUserId())
		return valResp.GetUserId(), nil
	}

	// 2. Fallback: cached value if fresh
	if userID, ok := s.tokenCache.Get(token); ok {
		log.Printf("fallback: using cached token user=%s (reason=%v)", userID, err)
		return userID, nil
	}

	// 3. No cache → clean error
	return "", status.Error(codes.Unauthenticated, "authentication service unavailable")
}

// getQuotaWithFallback returns the user's remaining quota (in MB), falling
// back to the last-known cached value when user-service is unreachable.
// If both fail, returns MaxInt32 to allow the upload optimistically
// the per-upload size limit and rate limiter still apply.
func (s *StorageServer) getQuotaWithFallback(ctx context.Context, userID string) int32 {
	// Try user-service
	resp, err := s.UserClient.CheckStorageQuota(ctx, &pb.CheckStorageQuotaRequest{UserId: userID})
	if err == nil {
		quota := resp.GetQuota()
		s.quotaCache.Set(userID, quota)
		return quota
	}

	// Fallback: cached quota (bounded 60s staleness)
	if quota, ok := s.quotaCache.Get(userID); ok {
		log.Printf("fallback: using cached quota=%d for user=%s (reason=%v)", quota, userID, err)
		return quota
	}

	// Fallback: optimistic (no cache — allow but log the risk)
	log.Printf("fallback: no cached quota, allowing upload optimistically for user=%s (reason=%v)", userID, err)
	return math.MaxInt32
}

func (s *StorageServer) CreateFolder(ctx context.Context, req *pb.CreateFolderRequest) (*pb.CreateFolderResponse, error) {
	return idempotency.Do(s.idemStore, idempotency.Key(ctx), func() (*pb.CreateFolderResponse, error) { return s.createFolder(ctx, req) })
}

func (s *StorageServer) createFolder(ctx context.Context, req *pb.CreateFolderRequest) (*pb.CreateFolderResponse, error) {
	folderPath := req.GetPath()
	if folderPath == "" {
		log.Print("Folder path empty")
		return nil, status.Error(codes.InvalidArgument, "path cannot be empty")
	}
	if !strings.HasSuffix(folderPath, "/") {
		folderPath += "/"
	}

	fileMeta := db.FolderMeta{
		ID:      primitive.NewObjectID(),
		Path:    folderPath,
		Created: primitive.NewDateTimeFromTime(time.Now()),
	}

	if req.GetToken() != "" {
		//Checks if request has token
		//If it does it means it is a user created folder
		userID, err := s.validateTokenWithFallback(ctx, req.GetToken())
		if err != nil {
			log.Printf("Error validating token:%v", err)
			return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
		}
		finalPath := userID + "/" + folderPath // Folders in Silo must end with a slash
		folderPath = finalPath

		fileMeta.Owner, err = primitive.ObjectIDFromHex(userID)
		if err != nil {
			log.Printf("Couldn't create ObjectID from string:%v", err)
		}
	}

	//If it doesn't it means it is a root folder created after verification
	_, err := s.FolderMeta.InsertOne(ctx, fileMeta) //Insert metadata in Mongo

	if err != nil {
		log.Printf("Couldn't save metadata to MongoDB:%v", err)
	}

	// Create a 0-byte object
	emptyReader := bytes.NewReader([]byte{})

	err = s.Store.Put(ctx, "filesify", folderPath, emptyReader, 0, "application/x-directory")
	if err != nil {
		log.Printf("Create folder error: %v", err)
		return nil, status.Error(codes.Internal, "failed to create folder in Silo")
	}

	log.Printf("Successfully created folder: %s", folderPath)

	if s.SearchClient != nil {
		doc := search.FromFolderMeta(&fileMeta)
		if err := s.SearchClient.IndexDocument(ctx, doc); err != nil {
			log.Printf("WARN: failed to index folder %s: %v", fileMeta.ID.Hex(), err)
		}
	}

	return &pb.CreateFolderResponse{}, nil
}

func (s *StorageServer) UploadFile(stream pb.StorageService_UploadFileServer) error {
	key := idempotency.Key(stream.Context())

	if key != "" {
		if payload, ok := s.idemStore.Get(key); ok {
			for {
				if _, err := stream.Recv(); err != nil {
					break
				}
			}
			var cached pb.UploadFileResponse
			_ = proto.Unmarshal(payload, &cached)
			log.Printf("upload: idempotent replay for key %s", key)
			return stream.SendAndClose(&cached)
		}
	}

	firstReq, err := stream.Recv() //Receive data through the stream
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "Failed to receive metadata: %v", err)
	}

	meta := firstReq.GetMetadata() //Get the metadata from stream
	if meta == nil {
		return status.Errorf(codes.InvalidArgument, "First message must contain file metadata: %v", err)
	}

	remainingQuota := s.getQuotaWithFallback(stream.Context(), meta.GetUserId())
	if remainingQuota <= 0 {
		log.Printf("Remaining storage quota:%d", remainingQuota)
		return status.Error(codes.InvalidArgument, "There is no remaining storage quota")
	}

	safeUserID := path.Base(meta.GetUserId())                                     //Determine users root folder
	cleanSubFolder := strings.Trim(path.Clean("/"+meta.GetPath()), "/")           //Determine path to the file
	objectKey := path.Join(safeUserID, cleanSubFolder, path.Base(meta.GetName())) //Make object key

	contentType := meta.GetMimeType()
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	pipeReader, pipeWriter := io.Pipe() //Make reader and writer for stream and writing to object store
	uploadErrCh := make(chan error, 1)  //Error channel for eventual errors in read/write

	go func() {
		putErr := s.Store.Put( //Store the metadata in object store
			stream.Context(),
			"filesify",
			objectKey,
			pipeReader,
			-1,
			contentType,
		)
		uploadErrCh <- putErr
	}()

	metaUserId, err := primitive.ObjectIDFromHex(meta.GetUserId())
	if err != nil {
		log.Printf("Couldn't parse ObjectID from string:%v", err)
	}

	hasher := sha256.New()
	multiWriter := io.MultiWriter(pipeWriter, hasher)

	var totalBytes int32
	for {
		// On timeout stop processing + Close the pipe to abort MinIO's upload + clean partial file
		select {
		case <-stream.Context().Done():
			pipeWriter.CloseWithError(stream.Context().Err())
			log.Printf("upload: context canceled mid-stream (gateway timeout/abort), key=%s", objectKey)
			// Best-effort cleanup of the partial object
			if delErr := s.Store.Delete(context.Background(), "filesify", objectKey); delErr != nil {
				log.Printf("upload: cleanup of partial object %s failed: %v", objectKey, delErr)
			}
			return status.Error(codes.Canceled, "upload canceled by client")
		default:
		}

		req, err := stream.Recv() //Begin receiveing through stream
		if err == io.EOF {
			pipeWriter.Close()
			break
		}
		if err != nil {
			pipeWriter.CloseWithError(err)
			log.Printf("upload: recv error (likely upstream cancel), key=%s err=%v", objectKey, err)
			_ = s.Store.Delete(context.Background(), "filesify", objectKey)
			return status.Errorf(codes.Canceled, "client canceled stream: %v", err)
		}

		if trailingMeta := req.GetMetadata(); trailingMeta != nil {
			proto.Merge(meta, trailingMeta)
			continue
		}

		chunk := req.GetContent() //Get part of file through stream
		if len(chunk) > 0 {
			n, writeErr := multiWriter.Write(chunk)
			if writeErr != nil {
				pipeWriter.CloseWithError(writeErr)
				return status.Errorf(codes.Internal, "Error writing to Silo stream: %v", writeErr)
			}
			totalBytes += int32(n)
		}
	}

	if err := <-uploadErrCh; err != nil {
		return status.Errorf(codes.Internal, "Failed to save file to Silo: %v", err)
	}

	actualChecksum := hex.EncodeToString(hasher.Sum(nil))
	if meta.GetChecksum() == "" || meta.GetChecksum() != actualChecksum {
		if delErr := s.Store.Delete(stream.Context(), "filesify", objectKey); delErr != nil {
			log.Printf("Failed to delete corrupted object %s: %v", objectKey, delErr)
		}
		return status.Errorf(codes.DataLoss, "File integrity check failed: expected %s, got %s", meta.GetChecksum(), actualChecksum)
	}

	megaBytes := int32(math.Ceil(float64(totalBytes) / (1024 * 1024)))

	var existingFile db.FileMeta
	err = s.FileMeta.FindOne(stream.Context(), bson.M{"path": objectKey}).Decode(&existingFile)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		log.Printf("Error looking for existing files in metadb:%v", err)
	}

	megaBytes = megaBytes - existingFile.Size

	if remainingQuota-megaBytes < 0 {
		err := s.Store.Delete(stream.Context(), "filesify", objectKey)
		if err != nil {
			return status.Errorf(codes.Internal, "Failed to delete object after checking remaining quota:%v", err)
		}
		return status.Error(codes.InvalidArgument, "The file is larger than the remaining storage quota")
	}

	var indexedDoc search.FileDocument
	if existingFile.Size >= 1 {
		_, err = s.FileMeta.UpdateByID(stream.Context(), existingFile.ID,
			bson.M{
				"$set": bson.M{
					"size": existingFile.Size + megaBytes,
					"date": *meta.GetDateCreatedAt(),
					"time": primitive.Timestamp{},
				},
			})
		if err != nil {
			log.Printf("WARN: mongo update existing file failed: %v", err)
		}
		existingFile.Size = existingFile.Size + megaBytes
		indexedDoc = search.FromFileMeta(&existingFile)
	} else {
		newMeta := db.FileMeta{
			Name:  meta.GetName(),
			Date:  *meta.GetDateCreatedAt(),
			Time:  primitive.Timestamp{},
			Owner: metaUserId,
			Path:  objectKey,
			Size:  megaBytes,
		}
		res, err := s.FileMeta.InsertOne(stream.Context(), newMeta)
		if err != nil {
			log.Printf("WARN: mongo insert file failed: %v", err)
		} else {
			if oid, ok := res.InsertedID.(primitive.ObjectID); ok {
				newMeta.ID = oid
			}
		}
		indexedDoc = search.FromFileMeta(&newMeta)
	}

	if s.SearchClient != nil && indexedDoc.ID != "" {
		if err := s.SearchClient.IndexDocument(stream.Context(), indexedDoc); err != nil {
			log.Printf("WARN: failed to index file %s: %v", indexedDoc.ID, err)
		}
	}

	_, quotaErr := s.UserClient.ChangeUsedQuota(stream.Context(), &pb.ChangeQuotaRequest{
		Amount: megaBytes,
		UserId: meta.GetUserId(),
	})
	if quotaErr != nil {
		// File is already saved in Silo. Don't fail the upload because of possible retry
		log.Printf("fallback: failed to update used quota, file saved anyway (reason=%v)", quotaErr)
	}

	// Keep the local quota cache in sync
	if userID := meta.GetUserId(); userID != "" {
		if currentQuota, ok := s.quotaCache.Get(userID); ok {
			s.quotaCache.Set(userID, currentQuota-megaBytes)
		}
	}

	if key != "" {
		if payload, err := proto.Marshal(&pb.UploadFileResponse{}); err == nil {
			s.idemStore.Set(key, payload)
		}
	}

	return stream.SendAndClose(&pb.UploadFileResponse{})
}

// ListFiles lists the contents of a directory for a specific user.
func (s *StorageServer) ListFiles(ctx context.Context, req *pb.ListFilesRequest) (*pb.ListFilesResponse, error) {
	// Ensure the user sent a token
	if req.GetToken() == "" {
		return nil, status.Error(codes.InvalidArgument, "token cannot be empty")
	}
	// Validate the token and get the user ID
	userID, err := s.validateTokenWithFallback(ctx, req.GetToken())
	if err != nil {
		log.Printf("Error validating token:%v", err)
		return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
	}

	// Clean the request path and prepend the user ID to ensure users can only access their own files
	requestPath := req.GetPath()
	// UserID/path/
	cleanPath := strings.Trim(path.Clean("/"+requestPath), "/")

	// Ensures users can only see files inside their own root folder (UserID/)
	prefix := userID + "/"
	if cleanPath != "" {
		prefix += cleanPath + "/"
	}

	// "Recursive: false" means we only get the immediate files/folders, not sub-folders.
	opts := minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: false,
	}
	// Start reading from MinIO
	objectCh := s.Store.ListObjects(ctx, "filesify", opts)
	var files []*pb.FileInfo

	//Loop through the channel one object at a time
	for object := range objectCh {
		if object.Err != nil {
			log.Printf("Error listing object:%v", object.Err)
			return nil, status.Errorf(codes.Internal, "failed to list files")
		}

		// Skip the folder itself
		if object.Key == prefix {
			continue
		}

		// Determine if the object is a directory or a file
		isDir := object.ContentType == "application/x-directory" || strings.HasSuffix(object.Key, "/")

		// Extract just the name insted of path
		name := strings.TrimPrefix(object.Key, prefix)
		name = strings.TrimSuffix(name, "/")

		// Append to response list
		files = append(files, &pb.FileInfo{
			Name:        name,
			IsDirectory: isDir,
			Size:        object.Size,
			Path:        strings.TrimPrefix(object.Key, userID+"/"), // Path without UserID
		})
	}

	return &pb.ListFilesResponse{Files: files}, nil

}

func (s *StorageServer) RenameFolder(ctx context.Context, req *pb.RenameFolderRequest) (*pb.RenameFolderResponse, error) {
	return idempotency.Do(s.idemStore, idempotency.Key(ctx), func() (*pb.RenameFolderResponse, error) { return s.renameFolder(ctx, req) })
}

// RenameFolder renames a folder (and all its contents) for a specific user.
func (s *StorageServer) renameFolder(ctx context.Context, req *pb.RenameFolderRequest) (*pb.RenameFolderResponse, error) {
	// Ensure token is present
	if req.GetToken() == "" {
		return nil, status.Error(codes.InvalidArgument, "token cannot be empty")
	}
	// Validate the token and get the user ID
	userID, err := s.validateTokenWithFallback(ctx, req.GetToken())
	if err != nil {
		log.Printf("Error validating token:%v", err)
		return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
	}

	// Clean the paths
	oldCleanPath := strings.Trim(path.Clean("/"+req.GetOldPath()), "/")
	newCleanPath := strings.Trim(path.Clean("/"+req.GetNewPath()), "/")

	oldPrefix := userID + "/" + oldCleanPath + "/"
	newPrefix := userID + "/" + newCleanPath + "/"

	// If the old and new prefixes are the same, there's nothing to rename
	if oldPrefix == newPrefix {
		return &pb.RenameFolderResponse{}, nil
	}
	// List all files inside the old folder recursively
	opts := minio.ListObjectsOptions{
		Prefix:    oldPrefix,
		Recursive: true,
	}

	objectCh := s.Store.ListObjects(ctx, "filesify", opts)
	// Iterate over the objects and copy them to the new folder, then delete the old ones
	for object := range objectCh {
		if object.Err != nil {
			log.Printf("Error listing object:%v", object.Err)
			return nil, status.Errorf(codes.Internal, "failed to list files")
		}
		// Calculate the new path for this specific file
		newKey := strings.Replace(object.Key, oldPrefix, newPrefix, 1)
		// Copy the file to the new path
		err := s.Store.CopyObject(ctx, "filesify", newKey, "filesify", object.Key)
		if err != nil {
			log.Printf("Error copying object from %s to %s: %v", object.Key, newKey, err)
			return nil, status.Errorf(codes.Internal, "failed to copy object")
		}
		// Delete the old file
		err = s.Store.Delete(ctx, "filesify", object.Key)
		if err != nil {
			log.Printf("Error deleting old object %s: %v", object.Key, err)
			return nil, status.Errorf(codes.Internal, "failed to delete old object")
		}
	}

	// Update the folder metadata in MongoDB
	userObjID, err := primitive.ObjectIDFromHex(userID)
	if err == nil {
		// Find only the folders that match this old prefix
		folderFilter := bson.M{
			"owner": userObjID,
			"name":  bson.M{"$regex": "^" + oldPrefix},
		}

		folderCursor, err := s.FolderMeta.Find(ctx, folderFilter)
		if err != nil {
			log.Printf("Error finding folders to rename in Mongo: %v", err)
		} else {
			defer folderCursor.Close(ctx)
			for folderCursor.Next(ctx) {
				var folder db.FolderMeta
				if err := folderCursor.Decode(&folder); err == nil {
					// Swap the old prefix for the new one
					newPath := strings.Replace(folder.Path, oldPrefix, newPrefix, 1)

					_, err = s.FolderMeta.UpdateByID(ctx, folder.ID, bson.M{
						"$set": bson.M{"name": newPath},
					})
					if err != nil {
						log.Printf("Error updating folder %s in Mongo: %v", folder.Path, err)
					}

					folder.Path = newPath
					if s.SearchClient != nil {
						if err := s.SearchClient.IndexDocument(ctx, search.FromFolderMeta(&folder)); err != nil {
							log.Printf("WARN: failed to reindex folder %s: %v", folder.ID.Hex(), err)
						}
					}
				}
			}
		}

		// Update FileMeta
		fileFilter := bson.M{
			"owner": userObjID,
			"path":  bson.M{"$regex": "^" + oldPrefix},
		}

		fileCursor, err := s.FileMeta.Find(ctx, fileFilter)
		if err != nil {
			log.Printf("Error finding files to rename in Mongo: %v", err)
		} else {
			defer fileCursor.Close(ctx)
			for fileCursor.Next(ctx) {
				var file db.FileMeta
				if err := fileCursor.Decode(&file); err == nil {
					// Swap the old prefix for the new one
					newFilePath := strings.Replace(file.Path, oldPrefix, newPrefix, 1)

					_, err = s.FileMeta.UpdateByID(ctx, file.ID, bson.M{
						"$set": bson.M{"path": newFilePath},
					})
					if err != nil {
						log.Printf("Error updating file %s in Mongo: %v", file.Path, err)
					}

					file.Path = newFilePath
					if s.SearchClient != nil {
						if err := s.SearchClient.IndexDocument(ctx, search.FromFileMeta(&file)); err != nil {
							log.Printf("WARN: failed to reindex file %s: %v", file.ID.Hex(), err)
						}
					}
				}
			}
		}
	}

	return &pb.RenameFolderResponse{}, nil
}

func (s *StorageServer) RenameFile(ctx context.Context, req *pb.RenameFileRequest) (*pb.RenameFileResponse, error) {
	key := idempotency.Key(ctx)
	return idempotency.Do(s.idemStore, key, func() (*pb.RenameFileResponse, error) { return s.renameFile(ctx, req) })
}

// RenameFile renames a single file for a specific user.
func (s *StorageServer) renameFile(ctx context.Context, req *pb.RenameFileRequest) (*pb.RenameFileResponse, error) {
	if req.GetToken() == "" {
		return nil, status.Error(codes.InvalidArgument, "token cannot be empty")
	}

	// Validate token
	userID, err := s.validateTokenWithFallback(ctx, req.GetToken())
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
	}

	// Format paths
	oldCleanPath := strings.Trim(path.Clean("/"+req.GetOldPath()), "/")
	oldKey := userID + "/" + oldCleanPath

	// Get the directory of the old file, and append the new name
	dir := path.Dir(oldCleanPath)
	newName := path.Base(req.GetNewName())

	ext := strings.ToLower(path.Ext(newName))
	allowedExtensions := map[string]bool{
		".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".svg": true, ".bmp": true, ".tiff": true, ".ico": true,
		".pdf": true, ".txt": true, ".csv": true, ".md": true, ".json": true, ".xml": true, ".rtf": true,
		".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true, ".odt": true, ".ods": true,
		".zip": true, ".tar": true, ".gz": true, ".7z": true, ".rar": true,
		".mp3": true, ".wav": true, ".ogg": true, ".flac": true, ".m4a": true,
		".mp4": true, ".mkv": true, ".webm": true, ".avi": true, ".mov": true,
	}
	if !allowedExtensions[ext] {
		return nil, status.Error(codes.InvalidArgument, "file type not allowed")
	}

	newKey := userID + "/"
	if dir != "." {
		newKey += dir + "/"
	}
	newKey += newName

	// If old and new are the same, do nothing
	if oldKey == newKey {
		return &pb.RenameFileResponse{}, nil
	}

	// Copy the file in MinIO
	err = s.Store.CopyObject(ctx, "filesify", newKey, "filesify", oldKey)
	if err != nil {
		log.Printf("Error copying file: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to copy file")
	}

	// Delete the old file in MinIO
	err = s.Store.Delete(ctx, "filesify", oldKey)
	if err != nil {
		log.Printf("Error deleting old file: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to delete old file")
	}

	// Update MongoDB
	userObjID, err := primitive.ObjectIDFromHex(userID)
	if err == nil {
		filter := bson.M{"owner": userObjID, "path": oldKey}
		update := bson.M{"$set": bson.M{"path": newKey, "name": newName}}

		_, err = s.FileMeta.UpdateOne(ctx, filter, update)
		if err != nil {
			log.Printf("Warning: Failed to update file metadata in Mongo: %v", err)
		}
		if s.SearchClient != nil {
			var meta db.FileMeta
			if err := s.FileMeta.FindOne(ctx, bson.M{"path": newKey}).Decode(&meta); err == nil {
				doc := search.FromFileMeta(&meta)
				if err := s.SearchClient.IndexDocument(ctx, doc); err != nil {
					log.Printf("WARN: failed to reindex file %s: %v", meta.ID.Hex(), err)
				}
			}
		}
	}

	return &pb.RenameFileResponse{}, nil

}

func (s *StorageServer) DownloadFile(req *pb.DownloadFileRequest, stream pb.StorageService_DownloadFileServer) error {
	// Validate token
	userID, err := s.validateTokenWithFallback(stream.Context(), req.GetToken())
	if err != nil {
		log.Printf("download: invalid token: %v", err)
		return status.Error(codes.Unauthenticated, "invalid or expired token")
	}

	ownerID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return status.Error(codes.Unauthenticated, "invalid user id in token")
	}

	relPath := strings.TrimPrefix(req.GetPath(), "/")
	if relPath == "" {
		return status.Error(codes.InvalidArgument, "path is required")
	}

	// Build Silo key
	siloKey := userID + "/" + relPath
	if strings.HasPrefix(relPath, userID+"/") {
		siloKey = relPath
	}

	// Ownership check
	var meta db.FileMeta
	err = s.FileMeta.FindOne(stream.Context(), bson.M{
		"path":  siloKey,
		"owner": ownerID,
	}).Decode(&meta)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			log.Printf("download: not found or not owned path=%q user=%q", siloKey, userID)
			return status.Error(codes.NotFound, "file not found")
		}
		log.Printf("download: metadata lookup failed: %v", err)
		return status.Error(codes.Internal, "metadata lookup failed")
	}

	// Stat Silo
	info, err := s.Store.Stat(stream.Context(), "filesify", siloKey)
	if err != nil {
		log.Printf("download: stat failed key=%q: %v", siloKey, err)
		return status.Error(codes.NotFound, "file not found in storage")
	}

	mimeType := info.ContentType
	if mimeType == "" {
		mimeType = mime.TypeByExtension(path.Ext(siloKey))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	// Send metadata
	if err := stream.Send(&pb.DownloadFileResponse{
		Data: &pb.DownloadFileResponse_Metadata{
			Metadata: &pb.FileMetaData{
				Name:     path.Base(siloKey),
				Path:     siloKey,
				UserId:   userID,
				Size:     info.Size,
				MimeType: mimeType,
			},
		},
	}); err != nil {
		log.Printf("download: failed to send metadata: %v", err)
		return status.Error(codes.Internal, "failed to send metadata")
	}

	// Open and stream
	obj, err := s.Store.Get(stream.Context(), "filesify", siloKey)
	if err != nil {
		log.Printf("download: get failed key=%q: %v", siloKey, err)
		return status.Error(codes.Internal, "storage read failed")
	}
	defer obj.Close()

	buf := make([]byte, 32*1024)
	for {
		// If API Gateway canceled the RPC stop reading from Silo
		select {
		case <-stream.Context().Done():
			log.Printf("download: context canceled mid-stream (gateway aborted), key=%q", siloKey)
			return status.Error(codes.Canceled, "download canceled by client")
		default:
		}

		n, readErr := obj.Read(buf)
		if n > 0 {
			if sendErr := stream.Send(&pb.DownloadFileResponse{
				Data: &pb.DownloadFileResponse_Chunk{Chunk: buf[:n]},
			}); sendErr != nil {
				log.Printf("download: send failed (upstream aborted), key=%q err=%v", siloKey, sendErr)
				return status.Error(codes.Canceled, "stream failed: client canceled")
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			log.Printf("download: read error: %v", readErr)
			return status.Error(codes.Internal, "file read failed")
		}
	}

	log.Printf("download: success key=%q user=%q size=%d", siloKey, userID, info.Size)
	return nil
}

func (s *StorageServer) GetFileMetadata(ctx context.Context, req *pb.GetFileMetadataRequest) (*pb.FileMetaData, error) {
	// Validate token
	userID, err := s.validateTokenWithFallback(ctx, req.GetToken())
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
	}

	ownerID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid user id in token")
	}

	relPath := strings.TrimPrefix(req.GetPath(), "/")
	if relPath == "" {
		return nil, status.Error(codes.InvalidArgument, "path is required")
	}

	siloKey := userID + "/" + relPath
	if strings.HasPrefix(relPath, userID+"/") {
		siloKey = relPath
	}

	// Look up
	var meta db.FileMeta
	err = s.FileMeta.FindOne(ctx, bson.M{
		"path":  siloKey,
		"owner": ownerID,
	}).Decode(&meta)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, status.Error(codes.NotFound, "file not found")
		}
		log.Printf("metadata: DB lookup failed: %v", err)
		return nil, status.Error(codes.Internal, "metadata lookup failed")
	}

	// Stat Silo for accurate size + content type
	info, err := s.Store.Stat(ctx, "filesify", siloKey)
	if err != nil {
		// Silo missing but DB says it exists — log, fall back to DB size
		log.Printf("metadata: Silo stat failed key=%q: %v", siloKey, err)
		info.Size = int64(meta.Size)
		info.ContentType = ""
	}

	mimeType := info.ContentType
	if mimeType == "" {
		mimeType = mime.TypeByExtension(path.Ext(siloKey))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	// Build response
	return &pb.FileMetaData{
		Id:            meta.ID.Hex(),
		Name:          meta.Name,
		MimeType:      mimeType,
		Path:          meta.Path,
		UserId:        meta.Owner.Hex(),
		Size:          info.Size,
		DateCreatedAt: &meta.Date,
		TimeCreatedAt: timestamppb.New(time.Unix(int64(meta.Time.T), 0)),
	}, nil
}

func (s *StorageServer) Search(ctx context.Context, req *pb.SearchRequest) (*pb.SearchResponse, error) {
	if req.GetToken() == "" {
		return nil, status.Error(codes.InvalidArgument, "token cannot be empty")
	}
	userID, err := s.validateTokenWithFallback(ctx, req.GetToken())
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
	}
	if s.SearchClient == nil {
		return nil, status.Error(codes.Unavailable, "search backend not configured")
	}

	results, err := s.SearchClient.Search(ctx, userID, req.GetQuery(), int(req.GetLimit()))
	if err != nil {
		log.Printf("search failed user=%s q=%q: %v", userID, req.GetQuery(), err)
		return nil, status.Error(codes.Internal, "search failed")
	}

	out := &pb.SearchResponse{Results: make([]*pb.SearchResult, 0, len(results))}
	for _, r := range results {
		out.Results = append(out.Results, &pb.SearchResult{
			Id:          r.ID,
			Name:        r.Name,
			Path:        r.Path,
			OwnerId:     r.OwnerID,
			OwnerName:   r.OwnerName,
			IsDirectory: r.IsDirectory,
			SizeBytes:   r.SizeBytes,
			MimeType:    r.MimeType,
			CreatedAt:   timestamppb.New(r.CreatedAt),
		})
	}
	return out, nil
}
