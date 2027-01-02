package main

import (
	"context"
	"log"
	"log/slog"
	"net"
	"net/http"
	"strings"

	storagepb "gen/data-storage-service-gen"
	pb "gen/gateway"
	notificationpb "gen/notification-service-gen"
	sharingpb "gen/sharing-service-gen"
	userpb "gen/user-service-gen"
	rpcclient "pkg/rpcclient"
	tlsutil "pkg/tlsutil"

	"github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/middleware"
	httpTransport "github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/transport/http"
	"github.com/FTNDreamTeam/FileSify/backend/pkg/logger"

	config "github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/config"
	service "github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/service"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
)

type server struct {
	pb.UnimplementedGatewayServiceServer
	userClient         userpb.UserServiceClient
	storageClient      storagepb.StorageServiceClient
	notificationClient notificationpb.NotificationServiceClient
	sharingClient      sharingpb.SharingServiceClient
}

func (s *server) RegisterUser(ctx context.Context, request *userpb.RegisterUserRequest) (*userpb.RegisterUserResponse, error) {
	return s.userClient.RegisterUser(ctx, request)
}

func (s *server) LoginUser(ctx context.Context, request *userpb.LoginUserRequest) (*userpb.LoginUserResponse, error) {
	return s.userClient.LoginUser(ctx, request)
}

func (s *server) VerifyAccount(ctx context.Context, request *userpb.VerifyAccountRequest) (*userpb.VerifyAccountResponse, error) {
	return s.userClient.VerifyAccount(ctx, request)
}

func (s *server) RequestMagicLink(ctx context.Context, request *userpb.RequestMagicLinkRequest) (*userpb.RequestMagicLinkResponse, error) {
	return s.userClient.RequestMagicLink(ctx, request)
}

func (s *server) VerifyMagicLink(ctx context.Context, request *userpb.VerifyMagicLinkRequest) (*userpb.LoginUserResponse, error) {
	return s.userClient.VerifyMagicLink(ctx, request)
}

func (s *server) ChangePassword(ctx context.Context, request *userpb.ChangePasswordRequest) (*userpb.ChangePasswordResponse, error) {
	return s.userClient.ChangePassword(ctx, request)
}

func (s *server) Verify2FA(ctx context.Context, request *userpb.Verify2FARequest) (*userpb.Verify2FAResponse, error) {
	return s.userClient.Verify2FA(ctx, request)
}

func (s *server) CreateFolder(ctx context.Context, request *storagepb.CreateFolderRequest) (*storagepb.CreateFolderResponse, error) {
	return s.storageClient.CreateFolder(ctx, request)
}

func (s *server) ListFiles(ctx context.Context, request *storagepb.ListFilesRequest) (*storagepb.ListFilesResponse, error) {
	return s.storageClient.ListFiles(ctx, request)
}

func (s *server) RenameFolder(ctx context.Context, request *storagepb.RenameFolderRequest) (*storagepb.RenameFolderResponse, error) {
	return s.storageClient.RenameFolder(ctx, request)
}

func (s *server) RenameFile(ctx context.Context, request *storagepb.RenameFileRequest) (*storagepb.RenameFileResponse, error) {
	return s.storageClient.RenameFile(ctx, request)
}

func (s *server) ListNotifications(ctx context.Context, request *notificationpb.ListNotificationsRequest) (*notificationpb.ListNotificationsResponse, error) {
	resp, err := s.notificationClient.ListNotifications(ctx, request)
	if err != nil {
		slog.Warn("fallback_triggered", "event", "resilience.fallback", "service", "notification-service", "reason", "unavailable", "error", err.Error(), "status", "failure")
		return &notificationpb.ListNotificationsResponse{}, nil
	}
	return resp, nil
}

func (s *server) ListExpansionReq(ctx context.Context, request *userpb.ListExpansionReqRequest) (*userpb.ListExpansionReqResponse, error) {
	return s.userClient.ListExpansionReq(ctx, request)
}

func (s *server) RequestResetPassword(ctx context.Context, request *userpb.RequestResetPasswordRequest) (*userpb.RequestResetPasswordResponse, error) {
	return s.userClient.RequestResetPassword(ctx, request)
}

func (s *server) VerifyResetPassword(ctx context.Context, request *userpb.VerifyResetPasswordRequest) (*userpb.VerifyResetPasswordResponse, error) {
	return s.userClient.VerifyResetPassword(ctx, request)
}

func (s *server) CreateExpansionReq(ctx context.Context, request *userpb.CreateExpansionReqRequest) (*userpb.CreateExpansionReqResponse, error) {
	return s.userClient.CreateExpansionReq(ctx, request)
}

func (s *server) HandleExpansionReq(ctx context.Context, request *userpb.HandleExpansionReqRequest) (*userpb.HandleExpansionReqResponse, error) {
	return s.userClient.HandleExpansionReq(ctx, request)
}

func (s *server) ListUsers(ctx context.Context, request *userpb.ListUsersRequest) (*userpb.ListUsersResponse, error) {
	return s.userClient.ListUsers(ctx, request)
}

func (s *server) GetFileMetadata(ctx context.Context, request *storagepb.GetFileMetadataRequest) (*storagepb.FileMetaData, error) {
	return s.storageClient.GetFileMetadata(ctx, request)
}

func (s *server) Search(ctx context.Context, req *storagepb.SearchRequest) (*storagepb.SearchResponse, error) {
	return s.storageClient.Search(ctx, req)
}

func (s *server) ListSharedWithMe(ctx context.Context, req *storagepb.ListSharedWithMeRequest) (*storagepb.ListSharedWithMeResponse, error) {
	return s.storageClient.ListSharedWithMe(ctx, req)
}

func (s *server) ShareFile(ctx context.Context, req *storagepb.ShareFileRequest) (*storagepb.ShareFileResponse, error) {
	return s.storageClient.ShareFile(ctx, req)
}

func (s *server) ShareFolder(ctx context.Context, req *storagepb.ShareFolderRequest) (*storagepb.ShareFolderResponse, error) {
	return s.storageClient.ShareFolder(ctx, req)
}

func (s *server) CreateGroup(ctx context.Context, req *sharingpb.CreateGroupRequest) (*sharingpb.CreateGroupResponse, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing metadata")
	}
	auth := md.Get("authorization")
	if len(auth) == 0 {
		return nil, status.Error(codes.Unauthenticated, "missing authorization header")
	}
	req.Token = strings.TrimPrefix(auth[0], "Bearer ")
	if req.Token == "" {
		return nil, status.Error(codes.Unauthenticated, "empty token")
	}
	return s.sharingClient.CreateGroup(ctx, req)
}

func (s *server) AddUser(ctx context.Context, req *sharingpb.AddUserRequest) (*sharingpb.AddUserResponse, error) {
	return s.sharingClient.AddUser(ctx, req)
}

func (s *server) ListGroups(ctx context.Context, req *sharingpb.ListGroupsRequest) (*sharingpb.ListGroupsResponse, error) {
	return s.sharingClient.ListGroups(ctx, req)
}

func (s *server) RemoveMember(ctx context.Context, req *sharingpb.RemoveMemberRequest) (*sharingpb.RemoveMemberResponse, error) {
	return s.sharingClient.RemoveMember(ctx, req)
}

func (s *server) ComposedFileMetadata(ctx context.Context, req *pb.ComposedFileMetadataRequest) (*pb.ComposedFileMetadataResponse, error) {
	response := &pb.ComposedFileMetadataResponse{}
	storageRequest := &storagepb.GetFileMetadataRequest{Path: req.GetPath()}
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing metadata")
	}
	auth := md.Get("authorization")
	if len(auth) == 0 {
		return nil, status.Error(codes.Unauthenticated, "missing authorization header")
	}
	storageRequest.Token = strings.TrimPrefix(auth[0], "Bearer ")
	if storageRequest.Token == "" {
		return nil, status.Error(codes.Unauthenticated, "empty token")
	}

	storageResponse, err := s.storageClient.GetFileMetadata(ctx, storageRequest)
	if err != nil {
		log.Printf("[main.go:180] Failed to fetch metadata: %v", err)
		return nil, err
	}
	response.Metadata = storageResponse

	sharingRequest := &sharingpb.ListResourceAccessorsRequest{ResourceId: response.GetMetadata().GetId()}
	sharingResponse, err := s.sharingClient.ListResourceAccessorNames(ctx, sharingRequest)
	if err != nil {
		log.Printf("[main.go:190] Failed to fetch resource accessors: %v", err)
		return nil, err
	}

	userRequest := &userpb.ListUsernamesByIdsRequest{UserIds: sharingResponse.GetUserIds()}
	userResponse, err := s.userClient.ListUsernamesByIds(ctx, userRequest)
	if err != nil {
		return nil, err
	}

	response.Accessors = &pb.AccessorNames{}
	response.Accessors.UserNames = make([]string, 0)
	response.Accessors.UserNames = userResponse.GetUsernames()
	response.Accessors.GroupNames = make([]string, 0)
	response.Accessors.GroupNames = sharingResponse.GroupNames
	response.Accessors.Targets = make([]*pb.Target, 0)
	accessorIDs, err := s.sharingClient.ListResourceAccessors(ctx, sharingRequest)
	for i, id := range sharingResponse.UserIds {
		if id == response.GetMetadata().GetUserId() {
			continue
		}
		name := response.Accessors.UserNames[i]
		kind := "user"
		response.Accessors.Targets = append(response.Accessors.Targets, &pb.Target{Id: id, Name: name, Kind: kind})
	}

	for i, id := range accessorIDs.GroupIds {
		name := response.Accessors.GroupNames[i]
		kind := "group"
		response.Accessors.Targets = append(response.Accessors.Targets, &pb.Target{Id: id, Name: name, Kind: kind})
	}

	return response, nil
}

func (s *server) RevokeAccess(ctx context.Context, req *sharingpb.RevokeAccessRequest) (*sharingpb.RevokeAccessResponse, error) {
	return s.sharingClient.RevokeAccess(ctx, req)
}

func main() {
	logger.Init("/app/logs/api-gateway.log")

	configs := config.LoadConfigs()

	// Internal gRPC listener (only reachable from inside the Docker network)
	lis, err := net.Listen("tcp", "api-gateway:"+configs.GATEWAY_PORT)
	if err != nil {
		log.Fatalln("Failed to listen:", err)
	}

	// dialService is used to create new grpc clients
	dialService := func(target string, cbDisabled bool, retryMax uint) *grpc.ClientConn {
		conn, err := rpcclient.NewClient(rpcclient.ClientConfig{
			Target:             target,
			EnableTLS:          configs.ENABLE_TLS,
			CertFile:           configs.TLS_CERT_PATH,
			KeyFile:            configs.TLS_KEY_PATH,
			CAFile:             configs.TLS_CA_PATH,
			CBMaxRequests:      configs.CB_MAX_REQUESTS,
			CBInterval:         configs.CB_INTERVAL,
			CBTimeout:          configs.CB_TIMEOUT,
			CBFailureThreshold: configs.CB_FAILURE_THRESHOLD,
			CBDisabled:         cbDisabled,
			RetryMax:           retryMax,
			RetryBackoff:       configs.RETRY_BACKOFF,
		})
		if err != nil {
			slog.Error("tls_dial_failed", "event", "tls.backend.failed", "target", target, "reason", "client_dial_failed", "error", err.Error(), "status", "failure")
			log.Fatalf("Failed to initialize gRPC client for %s: %v", target, err)
		}
		return conn
	}

	// Dial user-service
	userConn := dialService("user-service:"+configs.USER_SERVICE_PORT, false, configs.RETRY_MAX)
	defer userConn.Close()
	userClient := userpb.NewUserServiceClient(userConn)

	// Secured client Data Storage Service
	storageConn := dialService("data-storage-service:"+configs.STORAGE_PORT, false, configs.RETRY_MAX)
	defer storageConn.Close()
	storageClient := storagepb.NewStorageServiceClient(storageConn)

	// Secured client Notification Service
	notificationConn := dialService("notification-service:"+configs.NOTIFICATION_PORT, false, configs.RETRY_MAX)
	defer notificationConn.Close()
	notificationClient := notificationpb.NewNotificationServiceClient(notificationConn)

	// Dial sharing-service
	sharingConn := dialService("sharing-service:"+configs.SHARING_PORT, false, configs.RETRY_MAX)
	defer sharingConn.Close()
	sharingClient := sharingpb.NewSharingServiceClient(sharingConn)

	// Secured gRPC server
	serverCreds, err := tlsutil.GetServerCreds("api-gateway")
	if err != nil {
		slog.Error("tls_server_creds_failed", "event", "tls.backend.failed", "target", "api-gateway", "reason", "server_creds_load_failed", "error", err.Error(), "status", "failure")
		log.Fatalln("Failed to load server creds:", err)
	}
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	pb.RegisterGatewayServiceServer(grpcServer, &server{
		userClient:         userClient,
		storageClient:      storageClient,
		notificationClient: notificationClient,
		sharingClient:      sharingClient,
	})
	reflection.Register(grpcServer)
	go func() {
		log.Println(grpcServer.Serve(lis))
	}()

	// Secured gRPC-Gateway
	gwConn := dialService("api-gateway:"+configs.GATEWAY_PORT, true, 0)
	defer gwConn.Close()

	gwmux := runtime.NewServeMux(
		runtime.WithIncomingHeaderMatcher(func(key string) (string, bool) {
			if strings.EqualFold(key, "authorization") {
				return "authorization", true
			}
			if strings.EqualFold(key, "x-idempotency-key") {
				return "x-idempotency-key", true
			}
			return runtime.DefaultHeaderMatcher(key)
		}),
	)
	if err := pb.RegisterGatewayServiceHandler(context.Background(), gwmux, gwConn); err != nil {
		log.Println("Failed to register gateway:", err)
	}

	uploadService := service.NewFileUploadService(storageClient, userClient)
	uploadHandler := httpTransport.NewFileUploadHandler(uploadService)
	if err := uploadHandler.RegisterRoutes(gwmux); err != nil {
		log.Printf("Failed to route to /api/file:%s", err)
	}

	downloadService := service.NewFileDownloadService(storageClient)
	downloadHandler := httpTransport.NewFileDownloadHandler(downloadService)
	if err := downloadHandler.RegisterRoutes(gwmux); err != nil {
		log.Printf("Failed to route to /api/storage/file/download: %s", err)
	}

	// Rate limiter
	rl := middleware.NewRateLimiter()
	timeoutMiddleware := middleware.TimeoutMiddleware(configs.HTTP_TIMEOUT)
	rateLimitedAPI := rl.Middleware(timeoutMiddleware(gwmux))

	// Limit just the api requests
	root := http.NewServeMux()
	root.Handle("/api/", rateLimitedAPI)
	root.Handle("/", http.FileServer(http.Dir("./frontend")))

	httpServer := &http.Server{
		Addr:    ":8080",
		Handler: root,
	}

	log.Println("Serving frontend + API on http://0.0.0.0:8080")
	log.Fatalln(httpServer.ListenAndServe())
}
