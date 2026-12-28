package main

import (
	"context"
	"log"
	"log/slog"
	"net"
	"os/signal"
	"syscall"
	"time"

	pb "gen/sharing-service-gen"
	userpb "gen/user-service-gen"

	"github.com/FTNDreamTeam/FileSify/backend/pkg/logger"
	rpcclient "github.com/FTNDreamTeam/FileSify/backend/pkg/rpcclient"
	tlsutil "github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil"

	"github.com/FTNDreamTeam/FileSify/backend/sharing-service/internal/config"
	"github.com/FTNDreamTeam/FileSify/backend/sharing-service/internal/server"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	logger.Init("/app/logs/sharing-service.log")
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Connect to Neo4j
	neo4jDriver, err := neo4j.NewDriverWithContext(cfg.Neo4jURI, neo4j.BasicAuth(cfg.Neo4jUser, cfg.Neo4jPass, ""))
	if err != nil {
		log.Fatalf("[startup] neo4j driver creation: %v", err)
	}
	defer neo4jDriver.Close(context.Background())

	if err := neo4jDriver.VerifyConnectivity(ctx); err != nil {
		log.Fatalf("[startup] neo4j connectivity: %v", err)
	}
	log.Println("[startup] connected to Neo4j")

	// Connect to user-service
	userConn, err := rpcclient.NewClient(rpcclient.ClientConfig{
		Target:    cfg.UserServiceTarget,
		EnableTLS: cfg.EnableTLS,
		CertFile:  cfg.TLSCert,
		KeyFile:   cfg.TLSKey,
		CAFile:    cfg.TLSCA,
	})
	if err != nil {
		slog.Error("tls_dial_failed", "event", "tls.backend.failed", "target", cfg.UserServiceTarget, "reason", "client_dial_failed", "error", err.Error(), "status", "failure")
		log.Fatalf("[startup] user service client: %v", err)
	}
	defer userConn.Close()
	userClient := userpb.NewUserServiceClient(userConn)

	// Setup gRPC listener
	lis, err := net.Listen("tcp", ":"+cfg.Port)
	if err != nil {
		log.Fatalf("[startup] listen: %v", err)
	}

	var opts []grpc.ServerOption
	if cfg.EnableTLS {
		creds, err := tlsutil.GetServerCreds("sharing-service")
		if err != nil {
			slog.Error("tls_server_creds_failed", "event", "tls.backend.failed", "target", "sharing-service", "reason", "server_creds_load_failed", "error", err.Error(), "status", "failure")
			log.Fatalf("[startup] server creds: %v", err)
		}
		opts = append(opts, grpc.Creds(creds))
	}

	grpcServer := grpc.NewServer(opts...)
	pb.RegisterSharingServiceServer(grpcServer, server.NewSharingServer(neo4jDriver, userClient))
	reflection.Register(grpcServer)

	go func() {
		log.Printf("[startup] sharing-service listening on :%s", cfg.Port)
		if err := grpcServer.Serve(lis); err != nil {
			log.Fatalf("[serve] %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("[shutdown] draining...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { grpcServer.GracefulStop(); close(done) }()
	select {
	case <-done:
		log.Println("[shutdown] clean")
	case <-shutdownCtx.Done():
		log.Println("[shutdown] timeout, forcing stop")
		grpcServer.Stop()
	}
}
