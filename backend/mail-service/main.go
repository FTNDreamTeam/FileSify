package main

import (
	"log"
	"mailService/server"
	"net"
	"os"

	mailpb "gen/mail-service"
	userpb "gen/user-service-gen"

	"github.com/FTNDreamTeam/FileSify/backend/pkg/tlsutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	lis, err := net.Listen("tcp", ":"+os.Getenv("PORT"))
	if err != nil {
		log.Fatalf("Failed to listen on port %s: %v", os.Getenv("PORT"), err)
	}

	// Secured client connection to user-service
	userCreds, err := tlsutil.GetClientCreds("mail-service", "user-service")
	if err != nil {
		log.Fatalf("Failed to load client creds: %v", err)
	}
	userConn, err := grpc.NewClient(
		"user-service:"+os.Getenv("USER_SERVICE_PORT"),
		grpc.WithTransportCredentials(userCreds),
	)
	if err != nil {
		log.Fatalf("Failed to dial user-service: %v", err)
	}
	userClient := userpb.NewUserServiceClient(userConn)

	// Secured server connection
	serverCreds, err := tlsutil.GetServerCreds("mail-service")
	if err != nil {
		log.Fatalf("Failed to load server creds: %v", err)
	}
	grpcServer := grpc.NewServer(grpc.Creds(serverCreds))

	mailServer := server.NewMailServer(userClient)

	mailpb.RegisterMailServiceServer(grpcServer, mailServer)
	reflection.Register(grpcServer)

	log.Println("gRPC Mail Service server is running on port :" + lis.Addr().String())
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("Failed to serve gRPC: %v", err)
	}
}
