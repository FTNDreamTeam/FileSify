package main

import (
	"log"
	"log/slog"
	"net"
	"time"

	"github.com/FTNDreamTeam/FileSify/backend/pkg/logger"
	"github.com/gocql/gocql"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	notificationpb "gen/notification-service-gen"
	userpb "gen/user-service-gen"
	"rpcclient"

	"github.com/FTNDreamTeam/FileSify/backend/notification-service/internal/config"
	"github.com/FTNDreamTeam/FileSify/backend/notification-service/internal/repo"
	"github.com/FTNDreamTeam/FileSify/backend/notification-service/internal/service"
	grpcTransport "github.com/FTNDreamTeam/FileSify/backend/notification-service/internal/transport/grpc"
	"github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil"
)

func main() {
	logger.Init("/app/logs/notification-service.log")

	configs := config.LoadConfigs()

	// Setup Cassandra
	cluster := gocql.NewCluster(configs.CASSANDRA_HOST)
	cluster.Keyspace = configs.KEYSPACE
	cluster.Consistency = gocql.Quorum
	cluster.Timeout = 5 * time.Second

	session, err := cluster.CreateSession()
	if err != nil {
		log.Fatalf("Failed to connect to Cassandra: %v", err)
	}
	defer session.Close()

	dialService := func(target string) *grpc.ClientConn {
		conn, err := rpcclient.NewClient(rpcclient.ClientConfig{
			Target:             target,
			EnableTLS:          configs.ENABLE_TLS,
			CertFile:           configs.TLS_CERT_PATH,
			KeyFile:            configs.TLS_KEY_PATH,
			CAFile:             configs.TLS_CA_PATH,
			CBDisabled:         false,
			CBMaxRequests:      configs.CB_MAX_REQUESTS,
			CBInterval:         configs.CB_INTERVAL,
			CBTimeout:          configs.CB_TIMEOUT,
			CBFailureThreshold: configs.CB_FAILURE_THRESHOLD,
		})
		if err != nil {
			slog.Error("tls_dial_failed", "event", "tls.backend.failed", "target", target, "reason", "client_dial_failed", "error", err.Error(), "status", "failure")
			log.Fatalf("Failed to initialize gRPC client for %s: %v", target, err)
		}
		return conn
	}

	// Secured client connection to user-service
	userConn := dialService("user-service:" + configs.USER_SERVICE_PORT)
	defer userConn.Close()
	userClient := userpb.NewUserServiceClient(userConn)

	// Setup Layers (DI)
	notificationRepo := repo.NewNotificationRepo(session)
	notificationService := service.NewNotificationService(notificationRepo, userClient)
	notificationHandler := grpcTransport.NewNotificationHandler(notificationService)

	// Start gRPC Server
	lis, err := net.Listen("tcp", ":"+configs.PORT)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	// Secured server connection
	serverCreds, err := tlsutil.GetServerCreds("notification-service")
	if err != nil {
		slog.Error("tls_server_creds_failed", "event", "tls.backend.failed", "target", "notification-service", "reason", "server_creds_load_failed", "error", err.Error(), "status", "failure")
		log.Fatalf("Failed to load server creds: %v", err)
	}
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	notificationpb.RegisterNotificationServiceServer(grpcServer, notificationHandler)
	reflection.Register(grpcServer)

	log.Printf("Notification Service listening on port %s", configs.PORT)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}
