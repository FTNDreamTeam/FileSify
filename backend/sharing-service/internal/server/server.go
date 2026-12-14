package server

import (
	"context"
	"log"
	"strings"
	"time"

	pb "gen/sharing-service-gen"
	userpb "gen/user-service-gen"

	"github.com/google/uuid"
	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const maxGroupNameLen = 50

type SharingServer struct {
	pb.UnimplementedSharingServiceServer
	neo4j      neo4j.DriverWithContext
	userClient userpb.UserServiceClient
}

func NewSharingServer(neo4jDriver neo4j.DriverWithContext, userClient userpb.UserServiceClient) *SharingServer {
	return &SharingServer{
		neo4j:      neo4jDriver,
		userClient: userClient,
	}
}

func (s *SharingServer) authenticate(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", status.Error(codes.Unauthenticated, "missing token")
	}
	resp, err := s.userClient.ValidateToken(ctx, &userpb.ValidateTokenRequest{Token: token})
	if err != nil {
		log.Printf("[authenticate] user-service error: %v", err)
		return "", status.Error(codes.Unauthenticated, "invalid or expired token")
	}
	if resp.GetUserId() == "" {
		return "", status.Error(codes.Unauthenticated, "invalid or expired token")
	}
	return resp.GetUserId(), nil
}

func (s *SharingServer) CreateGroup(ctx context.Context, req *pb.CreateGroupRequest) (*pb.CreateGroupResponse, error) {
	// Authenticate
	ownerID, err := s.authenticate(ctx, req.GetToken())
	if err != nil {
		return nil, err
	}

	// Validate Name
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "Group name cannot be empty")
	}
	if len([]rune(name)) > maxGroupNameLen {
		return nil, status.Errorf(codes.InvalidArgument, "Group name cannot exceed %d characters", maxGroupNameLen)
	}

	// Prepare Graph Data
	groupID := uuid.New().String()
	createdAt := time.Now().Unix()

	// Execute Cypher Transaction
	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, err = session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {

		// Check if group name already exists for this user
		checkQuery := `
			MATCH (u:User {id: $ownerID})-[:OWNS]->(g:Group {name: $name})
			RETURN count(g) AS count
		`
		result, err := tx.Run(ctx, checkQuery, map[string]any{"ownerID": ownerID, "name": name})
		if err != nil {
			return nil, err
		}
		record, err := result.Single(ctx)
		if err != nil {
			return nil, err
		}

		count, _ := record.Get("count")
		if count.(int64) > 0 {
			return nil, status.Error(codes.AlreadyExists, "A group with this name already exists")
		}

		// Create the Group and link it to the User
		// MERGE ensures we don't create a duplicate User node if they already exist in the graph
		createQuery := `
			MERGE (u:User {id: $ownerID})
			CREATE (g:Group {id: $groupID, name: $name, created_at: $createdAt})
			CREATE (u)-[:OWNS]->(g)
		`
		_, err = tx.Run(ctx, createQuery, map[string]any{
			"ownerID":   ownerID,
			"groupID":   groupID,
			"name":      name,
			"createdAt": createdAt,
		})
		return nil, err
	})

	if err != nil {
		if _, ok := status.FromError(err); ok {
			return nil, err
		}
		log.Printf("[CreateGroup] Neo4j error: %v", err)
		return nil, status.Error(codes.Internal, "Failed to create group in database")
	}

	log.Printf("[CreateGroup] created graph node group=%s owner=%s name=%q", groupID, ownerID, name)

	return &pb.CreateGroupResponse{
		Group: &pb.Group{
			Id:            groupID,
			Name:          name,
			OwnerId:       ownerID,
			CreatedAtUnix: createdAt,
		},
	}, nil
}
