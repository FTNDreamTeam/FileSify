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
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const maxGroupNameLen = 50

const addMemberQuery = `MATCH (owner:User {id: $callerID})-[:OWNS]->(g:Group {id: $groupID}) 
MERGE (m:User {id: $memberID})
MERGE (m)-[r:MEMBER_OF]->(g)
ON CREATE SET r.added_at = $now, r.added_by = $callerID
RETURN r.added_at AS addedAt`

const listGroupsQuery = `
MATCH (u:User {id: $callerID})-[:OWNS]->(g:Group)
OPTIONAL MATCH (m:User)-[r:MEMBER_OF]->(g)
WITH g, collect(DISTINCT {
	user_id: m.id,
	added_at: r.added_at,
	added_by: r.added_by
}) AS members
RETURN g.id AS id, g.name AS name, g.created_at AS created_at, members
ORDER BY g.name`

const removeMemberQuery = `MATCH(g:Group {id: $groupID})
OPTIONAL MATCH (owner:User {id: $callerID})-[o:OWNS]->(g)
OPTIONAL MATCH (m:User {id: $memberID})-[r:MEMBER_OF]->(g)
FOREACH (_ IN CASE WHEN o IS NOT NULL AND r IS NOT NULL THEN [1] ELSE [] END | DELETE r)
RETURN o AS isOwner, r AS memberRel`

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

func extractToken(ctx context.Context) (string, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "missing metadata")
	}
	auth := md.Get("authorization")
	if len(auth) == 0 {
		return "", status.Error(codes.Unauthenticated, "missing authorization header")
	}
	token := strings.TrimPrefix(auth[0], "Bearer ")
	if token == "" {
		return "", status.Error(codes.Unauthenticated, "empty token")
	}

	return token, nil
}

func (s *SharingServer) AddUser(ctx context.Context, req *pb.AddUserRequest) (*pb.AddUserResponse, error) {
	token, err := extractToken(ctx)
	if err != nil {
		return nil, err
	}

	callerId, err := s.authenticate(ctx, token)
	if err != nil {
		return nil, err
	}

	groupId := req.GetGroupId()
	memberEmail := strings.ToLower(strings.TrimSpace(req.GetUserId()))
	if groupId == "" || memberEmail == "" {
		return nil, status.Error(codes.InvalidArgument, "Group and User email are required")
	}

	lookup, err := s.userClient.GetUserByEmail(ctx, &userpb.GetUserByEmailRequest{Email: memberEmail})
	if err != nil || !lookup.GetFound() || lookup.GetId() == "" {
		return nil, status.Error(codes.NotFound, "Couldn't find user with that email")
	}
	memberId := lookup.GetId()

	if memberId == callerId {
		return nil, status.Error(codes.InvalidArgument, "Owner is already part of group")
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, txErr := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, addMemberQuery, map[string]any{
			"callerID": callerId, "groupID": groupId,
			"memberID": memberId, "now": time.Now().Unix(),
		})
		if err != nil {
			return nil, err
		}

		records, err := result.Collect(ctx)
		if err != nil {
			return nil, err
		}
		if len(records) == 0 {
			return nil, status.Error(codes.NotFound, "Group not found")
		}

		addedAt, _ := records[0].Get("addedAt")
		if addedAt == nil {
			return nil, status.Error(codes.AlreadyExists, "User is already a member")
		}
		return nil, nil
	})

	if txErr != nil {
		if s, ok := status.FromError(txErr); ok && s.Code() != codes.Unknown {
			return nil, txErr // pass through the NotFound / AlreadyExists you raised above
		}
		log.Printf("[AddUser] Neo4j error: %v", txErr)
		return nil, status.Error(codes.Internal, "Failed to add user to group")
	}

	return &pb.AddUserResponse{Response: "User added to group successfully"}, nil
}

func (s *SharingServer) ListGroups(ctx context.Context, req *pb.ListGroupsRequest) (*pb.ListGroupsResponse, error) {
	token, err := extractToken(ctx)
	if err != nil {
		return nil, err
	}
	callerID, err := s.authenticate(ctx, token)
	if err != nil {
		return nil, err
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	emailCache := map[string]string{}
	resolveEmail := func(uid string) string {
		if uid == "" {
			return ""
		}
		if e, ok := emailCache[uid]; ok {
			return e
		}
		lookup, err := s.userClient.GetUserByID(ctx, &userpb.GetUserByIDRequest{UserId: uid})
		if err == nil && lookup.GetFound() && lookup.GetEmail() != "" {
			emailCache[uid] = lookup.GetEmail()
			return lookup.GetEmail()
		}
		emailCache[uid] = uid
		return uid
	}

	result, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		res, err := tx.Run(ctx, listGroupsQuery, map[string]any{"callerID": callerID})
		if err != nil {
			return nil, err
		}

		var groups []*pb.Group
		for res.Next(ctx) {
			rec := res.Record()
			id, _ := rec.Get("id")
			name, _ := rec.Get("name")
			createdAt, _ := rec.Get("created_at")
			membersRaw, _ := rec.Get("members")

			group := &pb.Group{
				Id:            id.(string),
				Name:          name.(string),
				OwnerId:       resolveEmail(callerID),
				CreatedAtUnix: createdAt.(int64),
			}

			if membersList, ok := membersRaw.([]any); ok {
				for _, item := range membersList {
					if m, ok := item.(map[string]any); ok {
						if uid, ok := m["user_id"].(string); ok && uid != "" {
							member := &pb.GroupMember{UserId: resolveEmail(uid)}
							if at, ok := m["added_at"].(int64); ok {
								member.AddedAt = at
							}
							if ab, ok := m["added_by"].(string); ok && ab != "" {
								member.AddedBy = resolveEmail(ab)
							}
							group.Members = append(group.Members, member)
						}
					}
				}
			}
			groups = append(groups, group)
		}
		if err := res.Err(); err != nil {
			return nil, err
		}
		return groups, nil
	})

	if err != nil {
		log.Printf("[ListGroups] Neo4j error: %v", err)
		return nil, status.Error(codes.Internal, "Failed to list groups")
	}

	groups := result.([]*pb.Group)
	if groups == nil {
		groups = []*pb.Group{}
	}

	return &pb.ListGroupsResponse{Groups: groups}, nil
}

func (s *SharingServer) RemoveMember(ctx context.Context, req *pb.RemoveMemberRequest) (*pb.RemoveMemberResponse, error) {
	token, err := extractToken(ctx)
	if err != nil {
		return nil, err
	}

	callerId, err := s.authenticate(ctx, token)
	if err != nil {
		return nil, err
	}

	groupId := req.GetGroupId()
	memberEmail := strings.ToLower(strings.TrimSpace(req.GetUserId()))
	if groupId == "" || memberEmail == "" {
		return nil, status.Error(codes.InvalidArgument, "Group and User email are required")
	}

	lookup, err := s.userClient.GetUserByEmail(ctx, &userpb.GetUserByEmailRequest{Email: memberEmail})
	if err != nil {
		log.Printf("[RemoveMember] userClient error: %v", err)
		return nil, status.Error(codes.Internal, "Failed to look up user")
	}
	if !lookup.GetFound() || lookup.GetId() == "" {
		return nil, status.Error(codes.NotFound, "Couldn't find user with that email")
	}
	memberId := lookup.GetId()

	if memberId == callerId {
		return nil, status.Error(codes.InvalidArgument, "Can't remove the owner")
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, txErr := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, removeMemberQuery, map[string]any{
			"callerID": callerId, "groupID": groupId,
			"memberID": memberId,
		})
		if err != nil {
			return nil, err
		}

		records, err := result.Collect(ctx)
		if err != nil {
			return nil, err
		}
		if len(records) == 0 {
			return nil, status.Error(codes.NotFound, "Group not found")
		}

		isOwner, _ := records[0].Get("isOwner")
		if isOwner == nil {
			return nil, status.Error(codes.PermissionDenied, "Only the group owner can remove members")
		}

		memberRel, _ := records[0].Get("memberRel")
		if memberRel == nil {
			return nil, status.Error(codes.NotFound, "Couldn't find user in group")
		}
		return nil, nil
	})

	if txErr != nil {
		if s, ok := status.FromError(txErr); ok && s.Code() != codes.Unknown {
			return nil, txErr
		}
		log.Printf("[RemoveUser] Neo4j error: %v", txErr)
		return nil, status.Error(codes.Internal, "Failed to remove user from the group")
	}

	return &pb.RemoveMemberResponse{Message: "User removed from the group successfully"}, nil
}
