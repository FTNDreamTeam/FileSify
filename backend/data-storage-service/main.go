package main

import (
	"context"
	"log"
	"log/slog"
	"net"
	"time"

	pb "gen/data-storage-service-gen"
	notificationpb "gen/notification-service-gen"
	sharingpb "gen/sharing-service-gen"
	userpb "gen/user-service-gen"

	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/config"
	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/internal/search"
	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/internal/server"
	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/internal/storage"
	"github.com/FTNDreamTeam/FileSify/backend/pkg/logger"
	"github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient"
	"github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	logger.Init("/app/logs/data-storage-service.log")

	// Silo Storage Setup
	configs := config.LoadConfigs()

	var store *storage.SiloStore
	var err error

	esAddr := configs.ES_ADDRESS
	if esAddr == "" {
		log.Fatalf("ES_ADDRESS is not set")
	}
	esClient, err := search.NewClient(esAddr)
	if err != nil {
		log.Fatalf("Failed to initialize Elasticsearch client: %v", err)
	}

	esCtx, esCancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer esCancel()

	for i := 0; i < 30; i++ {
		if err := esClient.EnsureIndex(esCtx); err == nil {
			log.Println("Elasticsearch index 'files' is ready")
			break
		} else if i == 29 {
			log.Fatalf("Failed to create Elasticsearch index after 30 retries: %v", err)
		} else {
			log.Printf("WARNING: Elasticsearch not ready, retrying in 2s... (%v)", err)
			time.Sleep(2 * time.Second)
		}
	}

	// Register Services
	//User Service
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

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

	// Secured client connection to sharing-service
	sharingConn := dialService("sharing-service:" + configs.SHARING_PORT)
	defer sharingConn.Close()
	sharingClient := sharingpb.NewSharingServiceClient(sharingConn)

	// Secured client connection to notification-service
	notifConn := dialService("notification-service:" + configs.NOTIFICATION_PORT)
	defer notifConn.Close()
	notificationClient := notificationpb.NewNotificationServiceClient(notifConn)

	//Metadata DB
	mongoClient, err := mongo.Connect(ctx, options.Client().ApplyURI(configs.METADATA_URI))

	if err != nil {
		log.Fatalf("Failed to initialize mongo:%v", err)
	}

	if err := mongoClient.Ping(ctx, nil); err != nil {
		log.Fatalf("Failed to ping Mongo:%v", err)
	}

	fileMetaColl := mongoClient.Database(configs.META_DB).Collection("file_meta")
	folderMetaColl := mongoClient.Database(configs.META_DB).Collection("folder_meta")

	// Keep trying to connect to Silo until successful
	for {
		store, err = storage.NewSiloStore(configs.SILO_ENDPOINT, configs.MINIO_ROOT_USER, configs.MINIO_ROOT_PASSWORD, false)
		if err == nil {
			ctx := context.Background()
			err = store.CreateBucket(ctx, "filesify")
			if err == nil {
				break
			}
		}

		log.Printf("WARNING: Failed to connect to Silo: %v. Retrying in 5 seconds...", err)
		time.Sleep(5 * time.Second)
	}
	log.Println("Successfully connected to Silo!")

	// gRPC Server Setup
	port := configs.STORAGE_PORT

	// Keep trying to bind to the port until successful
	var lis net.Listener
	for {
		lis, err = net.Listen("tcp", ":"+port)
		if err == nil {
			break
		}
		log.Printf("WARNING: Failed to listen on port %s: %v. Retrying in 5 seconds...", port, err)
		time.Sleep(5 * time.Second)
	}

	// Secured server connection
	serverCreds, err := tlsutil.GetServerCreds("data-storage-service")
	if err != nil {
		slog.Error("tls_server_creds_failed", "event", "tls.backend.failed", "target", "data-storage-service", "reason", "server_creds_load_failed", "error", err.Error(), "status", "failure")
		log.Fatalf("Failed to load server creds: %v", err)
	}
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	storageServer := server.NewStorageServer(store, userClient, fileMetaColl, folderMetaColl, esClient, sharingClient, notificationClient)

	pb.RegisterStorageServiceServer(grpcServer, storageServer)
	reflection.Register(grpcServer)

	log.Printf("gRPC Data Storage Service server is running on port :%s", lis.Addr().String())

	// Start the gRPC server
	if err := grpcServer.Serve(lis); err != nil {
		log.Printf("gRPC server failed unexpectedly: %v", err)
	}
}
