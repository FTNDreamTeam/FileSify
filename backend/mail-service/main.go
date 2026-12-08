package main

import (
	"log"
	"mailService/config"
	"mailService/server"
	"net"
	"os"

	mailpb "gen/mail-service"

	"github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {

	configs := config.LoadConfigs()

	lis, err := net.Listen("tcp", ":"+configs.PORT)
	if err != nil {
		log.Fatalf("Failed to listen on port %s: %v", os.Getenv("PORT"), err)
	}

	// Secured server connection
	serverCreds, err := tlsutil.GetServerCreds("mail-service")
	if err != nil {
		log.Fatalf("Failed to load server creds: %v", err)
	}
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	mailServer := server.NewMailServer()

	mailpb.RegisterMailServiceServer(grpcServer, mailServer)
	reflection.Register(grpcServer)

	log.Println("gRPC Mail Service server is running on port :" + lis.Addr().String())
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("Failed to serve gRPC: %v", err)
	}
}
