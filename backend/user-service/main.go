package main

import (
	"context"
	"log"
	"log/slog"
	"net"
	"os"
	"time"

	storagepb "gen/data-storage-service-gen"
	mailpb "gen/mail-service"
	userpb "gen/user-service-gen"

	"github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient"
	"github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil"

	"github.com/FTNDreamTeam/FileSify/backend/user-service/config"
	"github.com/FTNDreamTeam/FileSify/backend/user-service/logger"
	"github.com/FTNDreamTeam/FileSify/backend/user-service/server"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	logger.Init("/app/logs/user-service.log")

	configs := config.LoadConfigs()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mongoUri := os.Getenv("MONGO_URI")

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(mongoUri))
	if err != nil {
		log.Fatalf("Failed to initialize MongoDB client: %v", err)
	}

	if err := client.Ping(ctx, nil); err != nil {
		log.Fatalf("Failed to ping MongoDB: %v", err)
	}

	userCollection := client.Database("users_metadata").Collection("users")
	verificationCollection := client.Database("authentication_db").Collection("verification_mail")
	magicLinkCollection := client.Database("authentication_db").Collection("magic_link_tokens")
	requestCollection := client.Database("request_db").Collection("requests")
	forgottenPasswordCollection := client.Database("authentication_db").Collection("forgotten_password")

	if err := server.EnsureTTLIndex(ctx, verificationCollection); err != nil {
		log.Printf("Verification TTL index creation error: %v", err)
	}
	if err := server.EnsureTTLIndex(ctx, magicLinkCollection); err != nil {
		log.Printf("Magic link TTL index creation error: %v", err)
	}

	if os.Getenv("JWT_SECRET") == "" {
		log.Printf("JWT_SECRET is not set")
	}

	lis, err := net.Listen("tcp", ":"+os.Getenv("PORT"))
	if err != nil {
		log.Printf("Failed to listen on port 8082: %v", err)
	}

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

	// Secured client connection to mail-service
	mailConn := dialService("mail-service:" + configs.MAIL_PORT)
	defer mailConn.Close()
	mailClient := mailpb.NewMailServiceClient(mailConn)

	twoFactorService := server.NewTFAService(redis.NewClient(&redis.Options{Addr: "redis-otp:" + os.Getenv("REDIS_PORT"), Username: "", Password: ""}), []byte(os.Getenv("HMAC_SERCRET")))

	// Secured client connection to data-storage-service
	storageConn := dialService("data-storage-service:" + configs.STORAGE_PORT)
	defer storageConn.Close()
	storageClient := storagepb.NewStorageServiceClient(storageConn)

	// Secured client connection to user-service
	serverCreds, err := tlsutil.GetServerCreds("user-service")
	if err != nil {
		slog.Error("tls_server_creds_failed", "event", "tls.backend.failed", "target", "user-service", "reason", "server_creds_load_failed", "error", err.Error(), "status", "failure")
		log.Fatalf("Failed to load server creds: %v", err)
	}
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	userServer := server.NewUserServer(
		userCollection,
		verificationCollection,
		magicLinkCollection,
		mailClient,
		twoFactorService,
		storageClient,
		requestCollection,
		forgottenPasswordCollection,
	)
	userpb.RegisterUserServiceServer(grpcServer, userServer)
	reflection.Register(grpcServer)

	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("Failed to serve gRPC: %v", err)
	}
}
