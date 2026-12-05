package main

import (
	"context"
	"log"
	"net"
	"net/http"

	"github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/middleware"
	httpTransport "github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/transport/http"
	"github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/transport/rpc"

	storagepb "gen/data-storage-service-gen"
	pb "gen/gateway"
	notificationpb "gen/notification-service-gen"
	userpb "gen/user-service-gen"

	config "github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/config"
	service "github.com/FTNDreamTeam/FileSify/backend/api-gateway/internal/service"
	"github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

type server struct {
	pb.UnimplementedGatewayServiceServer
	userClient         userpb.UserServiceClient
	storageClient      storagepb.StorageServiceClient
	notificationClient notificationpb.NotificationServiceClient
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
	return s.notificationClient.ListNotifications(ctx, request)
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

func main() {
	configs := config.LoadConfigs()

	// Internal gRPC listener (only reachable from inside the Docker network)
	lis, err := net.Listen("tcp", "api-gateway:"+configs.GATEWAY_PORT)
	if err != nil {
		log.Fatalln("Failed to listen:", err)
	}

	// Secured client User Service
	userCreds, err := tlsutil.GetClientCreds("user-service")
	if err != nil {
		log.Fatalln("Failed to load client creds for user-service:", err)
	}
	userConn, err := grpc.NewClient(
		"user-service:"+configs.USER_SERVICE_PORT,
		grpc.WithTransportCredentials(userCreds),
		grpc.WithUnaryInterceptor(rpc.ForwardMetadataInterceptor),
	)
	if err != nil {
		log.Println("Failed to dial user-service:", err)
	}

	dialService := func(target string) *grpc.ClientConn {
		conn, err := rpc.NewClient(rpc.ClientConfig{
			Target:    target,
			EnableTLS: configs.ENABLE_TLS,
			CertFile:  configs.TLS_CERT_PATH,
			KeyFile:   configs.TLS_KEY_PATH,
			CAFile:    configs.TLS_CA_PATH,
		})
		if err != nil {
			log.Fatalf("Failed to initialize gRPC client for %s: %v", target, err)
		}
		return conn
	}

	// Dial user-service
	userConn = dialService("user-service:" + configs.USER_SERVICE_PORT)
	defer userConn.Close()
	userClient := userpb.NewUserServiceClient(userConn)

	// Secured client Data Storage Service
	storageCreds, err := tlsutil.GetClientCreds("data-storage-service")
	if err != nil {
		log.Fatalln("Failed to load client creds for data-storage-service:", err)
	}
	storageConn, err := grpc.NewClient(
		"data-storage-service:"+configs.STORAGE_PORT,
		grpc.WithTransportCredentials(storageCreds),
		grpc.WithUnaryInterceptor(rpc.ForwardMetadataInterceptor),
	)
	if err != nil {
		log.Println("Failed to dial data-storage-service:", err)
	}
	storageClient := storagepb.NewStorageServiceClient(storageConn)

	// Secured client Notification Service
	notifCreds, err := tlsutil.GetClientCreds("notification-service")
	if err != nil {
		log.Fatalln("Failed to load client creds for notification-service:", err)
	}
	notificationConn, err := grpc.NewClient(
		"notification-service:"+configs.NOTIFICATION_PORT,
		grpc.WithTransportCredentials(notifCreds),
		grpc.WithUnaryInterceptor(rpc.ForwardMetadataInterceptor),
	)
	if err != nil {
		log.Println("Failed to dial notification-service:", err)
	}
	notificationClient := notificationpb.NewNotificationServiceClient(notificationConn)

	// Secured gRPC server
	serverCreds, err := tlsutil.GetServerCreds("api-gateway")
	if err != nil {
		log.Fatalln("Failed to load server creds:", err)
	}
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	pb.RegisterGatewayServiceServer(grpcServer, &server{
		userClient:         userClient,
		storageClient:      storageClient,
		notificationClient: notificationClient,
	})
	reflection.Register(grpcServer)
	go func() {
		log.Println(grpcServer.Serve(lis))
	}()

	// Secured gRPC-Gateway
	gwCreds, err := tlsutil.GetClientCreds("api-gateway")
	if err != nil {
		log.Println("Failed to load client creds for self:", err)
	}
	gwConn, err := grpc.NewClient(
		"api-gateway:"+configs.GATEWAY_PORT,
		grpc.WithTransportCredentials(gwCreds),
	)
	if err != nil {
		log.Println("Failed to dial gateway gRPC:", err)
	}

	gwmux := runtime.NewServeMux()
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
	rateLimitedAPI := rl.Middleware(gwmux)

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
