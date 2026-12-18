package server

import (
	"context"
	"fmt"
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

const shareResourceQuery = `
const listGroupMembersQuery = `
MATCH (u:User)-[:MEMBER_OF]->(g:Group {id: $groupID})
RETURN u.id AS user_id`

const listUserGroupsQuery = `
MATCH (u:User {id: $userID})-[:MEMBER_OF]->(g:Group)
RETURN g.id AS group_id`

// Share with a group: (Group)-[:CAN_ACCESS]->(File)
const shareResourceGroupQuery = `
MATCH (g:Group {id: $targetID})
MERGE (f:File {id: $resourceID})
  ON CREATE SET f.name = $resourceName, f.owner_id = $ownerID, f.created_at = $now
MERGE (g)-[r:CAN_ACCESS]->(f)
  ON CREATE SET r.shared_at = $now, r.shared_by = $ownerID
RETURN r.shared_at AS sharedAt`

// Share with a single user: (User)-[:CAN_ACCESS]->(File)
const shareResourceUserQuery = `
MERGE (u:User {id: $targetID})
MERGE (f:File {id: $resourceID})
  ON CREATE SET f.name = $resourceName, f.owner_id = $ownerID, f.created_at = $now
MERGE (u)-[r:CAN_ACCESS]->(f)
  ON CREATE SET r.shared_at = $now, r.shared_by = $ownerID
RETURN r.shared_at AS sharedAt`

// UNION of direct user access + group-mediated access
const listAccessibleResourcesQuery = `
MATCH (u:User {id: $userID})-[:CAN_ACCESS]->(f:File)
WHERE f.owner_id <> $userID
RETURN DISTINCT f.id AS id, f.name AS name, f.owner_id AS owner_id
UNION
MATCH (u:User {id: $userID})-[:MEMBER_OF]->(g:Group)-[:CAN_ACCESS]->(f:File)
WHERE f.owner_id <> $userID
RETURN DISTINCT f.id AS id, f.name AS name, f.owner_id AS owner_id`

// Access check must handle BOTH direct user edge and group-mediated edge
const checkAccessQuery = `
MATCH (f:File {id: $resourceID})
MATCH (u:User {id: $userID})
OPTIONAL MATCH (u)-[r1:CAN_ACCESS]->(f)
OPTIONAL MATCH (u)-[:MEMBER_OF]->(g:Group)-[r2:CAN_ACCESS]->(f)
RETURN (r1 IS NOT NULL OR r2 IS NOT NULL) AS allowed`

// Return BOTH group accessors and direct user accessors
const listResourceAccessorsQuery = `
MATCH (f:File {id: $resourceID})
OPTIONAL MATCH (f)<-[:CAN_ACCESS]-(g:Group)
OPTIONAL MATCH (f)<-[:CAN_ACCESS]-(u:User)
RETURN f.owner_id AS owner_id,
       collect(DISTINCT g.id) AS group_ids,
       collect(DISTINCT u.id) AS user_ids`

func (s *SharingServer) ShareResource(ctx context.Context, req *pb.ShareResourceRequest) (*pb.ShareResourceResponse, error) {
	if req.GetOwnerId() == "" || req.GetResourceId() == "" || req.GetTargetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "owner_id, resource_id, and target_id are required")
	}
	if req.GetResourceKind() != "file" && req.GetResourceKind() != "folder" {
		return nil, status.Error(codes.InvalidArgument, "resource_kind must be 'file' or 'folder'")
	}
	if req.GetTargetKind() != "group" && req.GetTargetKind() != "user" {
		return nil, status.Error(codes.InvalidArgument, "target_kind must be 'group' or 'user'")
	}

	// Pick the Cypher query based on target_kind
	query := shareResourceGroupQuery
	successMsg := "resource shared with group"
	if req.GetTargetKind() == "user" {
		query = shareResourceUserQuery
		successMsg = "resource shared with user"
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, txErr := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, query, map[string]any{
			"targetID":     req.GetTargetId(),
			"resourceID":   req.GetResourceId(),
			"resourceName": req.GetResourceName(),
			"ownerID":      req.GetOwnerId(),
			"now":          time.Now().Unix(),
		})
		if err != nil {
			return nil, err
		}
		recs, err := result.Collect(ctx)
		if err != nil {
			return nil, err
		}
		if len(recs) == 0 {
			// Group query starts with MATCH so empty result = group not found.
			// User query starts with MERGE so always returns a row — no group-not-found
			// case, but we still return a clear error if something odd happened.
			if req.GetTargetKind() == "group" {
				return nil, status.Error(codes.NotFound, "group not found")
			}
			return nil, status.Error(codes.NotFound, "user not found")
		}
		return nil, nil
	})
	if txErr != nil {
		if _, ok := status.FromError(txErr); ok {
			return nil, txErr
		}
		log.Printf("[ShareResource] Neo4j error: %v", txErr)
		return nil, status.Error(codes.Internal, "failed to create share")
	}

	return &pb.ShareResourceResponse{Message: successMsg}, nil
}

func (s *SharingServer) ListAccessibleResources(ctx context.Context, req *pb.ListAccessibleResourcesRequest) (*pb.ListAccessibleResourcesResponse, error) {
	if req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listAccessibleResourcesQuery, map[string]any{"userID": req.GetUserId()})
		if err != nil {
			return nil, err
		}
		var out []*pb.AccessibleResource
		for result.Next(ctx) {
			rec := result.Record()
			id, _ := rec.Get("id")
			name, _ := rec.Get("name")
			ownerID, _ := rec.Get("owner_id")
			out = append(out, &pb.AccessibleResource{
				Id:      fmt.Sprint(id),
				Name:    fmt.Sprint(name),
				Kind:    "file",
				OwnerId: fmt.Sprint(ownerID),
			})
		}
		if err := result.Err(); err != nil {
			return nil, err
		}
		return out, nil
	})
	if err != nil {
		log.Printf("[ListAccessibleResources] Neo4j error: %v", err)
		return nil, status.Error(codes.Internal, "failed to list accessible resources")
	}
	resources := res.([]*pb.AccessibleResource)
	if resources == nil {
		resources = []*pb.AccessibleResource{}
	}
	return &pb.ListAccessibleResourcesResponse{Resources: resources}, nil
}

func (s *SharingServer) CheckAccess(ctx context.Context, req *pb.CheckAccessRequest) (*pb.CheckAccessResponse, error) {
	if req.GetUserId() == "" || req.GetResourceId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id and resource_id are required")
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, checkAccessQuery, map[string]any{
			"userID":     req.GetUserId(),
			"resourceID": req.GetResourceId(),
		})
		if err != nil {
			return nil, err
		}
		rec, err := result.Single(ctx)
		if err != nil {
			return false, nil
		}
		allowed, _ := rec.Get("allowed")
		if b, ok := allowed.(bool); ok {
			return b, nil
		}
		return false, nil
	})
	if err != nil {
		log.Printf("[CheckAccess] Neo4j error: %v", err)
		return &pb.CheckAccessResponse{Allowed: false}, nil
	}
	return &pb.CheckAccessResponse{Allowed: res.(bool)}, nil
}

func (s *SharingServer) ListGroupMembers(ctx context.Context, req *pb.ListGroupMembersRequest) (*pb.ListGroupMembersResponse, error) {
	if req.GetGroupId() == "" {
		return nil, status.Error(codes.InvalidArgument, "group_id is required")
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listGroupMembersQuery, map[string]any{"groupID": req.GetGroupId()})
		if err != nil {
			return nil, err
		}
		var out []string
		for result.Next(ctx) {
			rec := result.Record()
			if uid, _ := rec.Get("user_id"); uid != nil {
				out = append(out, fmt.Sprint(uid))
			}
		}
		return out, result.Err()
	})
	if err != nil {
		log.Printf("[ListGroupMembers] Neo4j error: %v", err)
		return nil, status.Error(codes.Internal, "failed to list group members")
	}
	ids := res.([]string)
	if ids == nil {
		ids = []string{}
	}
	return &pb.ListGroupMembersResponse{UserIds: ids}, nil
}

func (s *SharingServer) ListUserGroups(ctx context.Context, req *pb.ListUserGroupsRequest) (*pb.ListUserGroupsResponse, error) {
	if req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listUserGroupsQuery, map[string]any{"userID": req.GetUserId()})
		if err != nil {
			return nil, err
		}
		var out []string
		for result.Next(ctx) {
			rec := result.Record()
			if gid, _ := rec.Get("group_id"); gid != nil {
				out = append(out, fmt.Sprint(gid))
			}
		}
		return out, result.Err()
	})
	if err != nil {
		log.Printf("[ListUserGroups] Neo4j error: %v", err)
		return nil, status.Error(codes.Internal, "failed to list user groups")
	}
	ids := res.([]string)
	if ids == nil {
		ids = []string{}
	}
	return &pb.ListUserGroupsResponse{GroupIds: ids}, nil
}

func (s *SharingServer) ListResourceAccessors(ctx context.Context, req *pb.ListResourceAccessorsRequest) (*pb.ListResourceAccessorsResponse, error) {
	if req.GetResourceId() == "" {
		return nil, status.Error(codes.InvalidArgument, "resource_id is required")
	}

	session := s.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listResourceAccessorsQuery, map[string]any{"resourceID": req.GetResourceId()})
		if err != nil {
			return nil, err
		}
		rec, err := result.Single(ctx)
		if err != nil {
			return &pb.ListResourceAccessorsResponse{}, nil
		}

		ownerID, _ := rec.Get("owner_id")
		groupIDsRaw, _ := rec.Get("group_ids")
		userIDsRaw, _ := rec.Get("user_ids")

		owner := ""
		if ownerID != nil {
			owner = fmt.Sprint(ownerID)
		}

		var groupIDs []string
		if arr, ok := groupIDsRaw.([]any); ok {
			for _, item := range arr {
				if item != nil {
					groupIDs = append(groupIDs, fmt.Sprint(item))
				}
			}
		}

		var directUsers []string
		if arr, ok := userIDsRaw.([]any); ok {
			for _, item := range arr {
				if item != nil {
					directUsers = append(directUsers, fmt.Sprint(item))
				}
			}
		}

		// UserIDs = owner + direct user accessors (deduped)
		seen := map[string]bool{}
		var userIDs []string
		if owner != "" {
			seen[owner] = true
			userIDs = append(userIDs, owner)
		}
		for _, uid := range directUsers {
			if uid != "" && !seen[uid] {
				seen[uid] = true
				userIDs = append(userIDs, uid)
			}
		}

		return &pb.ListResourceAccessorsResponse{
			UserIds:  userIDs,
			GroupIds: groupIDs,
		}, nil
	})
	if err != nil {
		log.Printf("[ListResourceAccessors] Neo4j error: %v", err)
		return nil, status.Error(codes.Internal, "failed to list resource accessors")
	}
	return res.(*pb.ListResourceAccessorsResponse), nil
}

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
