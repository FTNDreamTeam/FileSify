package db

import (
	"context"
	"fmt"
	"log"
	"time"

	pb "gen/sharing-service-gen"

	"github.com/google/uuid"
	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// DB provides the Neo4j persistence operations for the sharing service.
type DB struct {
	neo4j neo4j.DriverWithContext
}

type User struct {
	ID        string
	FirstName string
	LastName  string
	Email     string
}

func New(neo4jDriver neo4j.DriverWithContext) *DB {
	return &DB{neo4j: neo4jDriver}
}

func (d *DB) createUser(ctx context.Context, user *User) error {
	query := `MERGE (u:User {id: $userID})
	ON CREATE SET u.first_name = $firstName, u.last_name = $lastName, u.email = $email
	`

	params := map[string]any{
		"userID":    user.ID,
		"firstName": user.FirstName,
		"lastName":  user.LastName,
		"email":     user.Email,
	}

	_, err := neo4j.ExecuteQuery(ctx, d.neo4j, query, params, neo4j.EagerResultTransformer, neo4j.ExecuteQueryWithDatabase("neo4j"))
	if err != nil {
		return fmt.Errorf("Failed to create user: %v", err)
	}

	return nil
}

func (d *DB) ShareResource(ctx context.Context, targetKind, targetID, resourceID, resourceName, ownerID string) (*pb.ShareResourceResponse, error) {
	// Share with a group: (Group)-[:CAN_ACCESS]->(File)
	query := `
  MATCH (g:Group {id: $targetID})
  MERGE (f:File {id: $resourceID})
  ON CREATE SET f.name = $resourceName, f.owner_id = $ownerID, f.created_at = $now
  MERGE (g)-[r:CAN_ACCESS]->(f)
  ON CREATE SET r.shared_at = $now, r.shared_by = $ownerID
  RETURN r.shared_at AS sharedAt`

	// Share with a single user: (User)-[:CAN_ACCESS]->(File)
	shareResourceUserQuery := `
  MERGE (u:User {id: $targetID})
  MERGE (f:File {id: $resourceID})
  ON CREATE SET f.name = $resourceName, f.owner_id = $ownerID, f.created_at = $now
  MERGE (u)-[r:CAN_ACCESS]->(f)
  ON CREATE SET r.shared_at = $now, r.shared_by = $ownerID
  RETURN r.shared_at AS sharedAt`

	successMsg := "resource shared with group"
	if targetKind == "user" {
		query = shareResourceUserQuery
		successMsg = "resource shared with user"
	}

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, txErr := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, query, map[string]any{
			"targetID":     targetID,
			"resourceID":   resourceID,
			"resourceName": resourceName,
			"ownerID":      ownerID,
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
			if targetKind == "group" {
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

func (d *DB) ListAccessibleResources(ctx context.Context, userID string) (*pb.ListAccessibleResourcesResponse, error) {
	// UNION of direct user access + group-mediated access
	listAccessibleResourcesQuery := `
  MATCH (u:User {id: $userID})-[:CAN_ACCESS]->(f:File)
  WHERE f.owner_id <> $userID
  RETURN DISTINCT f.id AS id, f.name AS name, f.owner_id AS owner_id
  UNION
  MATCH (u:User {id: $userID})-[:MEMBER_OF]->(g:Group)-[:CAN_ACCESS]->(f:File)
  WHERE f.owner_id <> $userID
  RETURN DISTINCT f.id AS id, f.name AS name, f.owner_id AS owner_id`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listAccessibleResourcesQuery, map[string]any{"userID": userID})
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

func (d *DB) CheckAccess(ctx context.Context, userID, resourceID string) (*pb.CheckAccessResponse, error) {
	// Access check must handle BOTH direct user edge and group-mediated edge
	checkAccessQuery := `
  MATCH (f:File {id: $resourceID})
  MATCH (u:User {id: $userID})
  OPTIONAL MATCH (u)-[r1:CAN_ACCESS]->(f)
  OPTIONAL MATCH (u)-[:MEMBER_OF]->(g:Group)-[r2:CAN_ACCESS]->(f)
  RETURN (r1 IS NOT NULL OR r2 IS NOT NULL) AS allowed`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, checkAccessQuery, map[string]any{
			"userID":     userID,
			"resourceID": resourceID,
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

func (d *DB) ListGroupMembers(ctx context.Context, groupID string) (*pb.ListGroupMembersResponse, error) {
	listGroupMembersQuery := `
  MATCH (u:User)-[:MEMBER_OF]->(g:Group {id: $groupID})
  RETURN u.id AS user_id`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listGroupMembersQuery, map[string]any{"groupID": groupID})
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

func (d *DB) ListUserGroups(ctx context.Context, userID string) (*pb.ListUserGroupsResponse, error) {
	listUserGroupsQuery := `
  MATCH (u:User {id: $userID})-[:MEMBER_OF]->(g:Group)
  RETURN g.id AS group_id`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listUserGroupsQuery, map[string]any{"userID": userID})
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

func (d *DB) ListResourceAccessors(ctx context.Context, resourceID string) (*pb.ListResourceAccessorsResponse, error) {
	// Return BOTH group accessors and direct user accessors
	listResourceAccessorsQuery := `
  MATCH (f:File {id: $resourceID})
  OPTIONAL MATCH (f)<-[:CAN_ACCESS]-(g:Group)
  OPTIONAL MATCH (f)<-[:CAN_ACCESS]-(u:User)
  RETURN f.owner_id AS owner_id,
    collect(DISTINCT g.id) AS group_ids,
    collect(DISTINCT u.id) AS user_ids`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listResourceAccessorsQuery, map[string]any{"resourceID": resourceID})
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

func (d *DB) CreateGroup(ctx context.Context, ownerID, name string) (*pb.CreateGroupResponse, error) {
	// Prepare Graph Data
	groupID := uuid.New().String()
	createdAt := time.Now().Unix()

	// Execute Cypher Transaction
	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, err := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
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

func (d *DB) AddUser(ctx context.Context, user *User, callerID, groupID string) (*pb.AddUserResponse, error) {
	addMemberQuery := `MATCH (owner:User {id: $callerID})-[:OWNS]->(g:Group {id: $groupID}) 
  MERGE (m:User {id: $memberID})
  ON CREATE SET m.first_name = $memberFirstName, m.last_name = $memberLastName, m.email = $memberEmail
  MERGE (m)-[r:MEMBER_OF]->(g)
  ON CREATE SET r.added_at = $now, r.added_by = $callerID
  RETURN r.added_at AS addedAt`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, txErr := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, addMemberQuery, map[string]any{
			"callerID": callerID, "groupID": groupID,
			"memberID": user.ID, "now": time.Now().Unix(),
			"memberFirstName": user.FirstName, "memberLastName": user.LastName,
			"memberEmail": user.Email,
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

func (d *DB) ListGroups(ctx context.Context, callerID string, resolveEmail func(string) string) (*pb.ListGroupsResponse, error) {
	const listGroupsQuery = `
	MATCH (caller:User {id: $callerID})
	OPTIONAL MATCH (caller)-[:OWNS]->(owned:Group)
	OPTIONAL MATCH (caller)-[:MEMBER_OF]->(joined:Group)
	WITH collect(DISTINCT owned) + collect(DISTINCT joined) AS allGroups
	UNWIND allGroups AS g
	WITH DISTINCT g
	OPTIONAL MATCH (owner:User)-[:OWNS]->(g)
	OPTIONAL MATCH (m:User)-[r:MEMBER_OF]->(g)
	WITH g, owner, collect(DISTINCT {
	    user_id: m.id,
	    added_at: r.added_at,
	    added_by: r.added_by
	}) AS members
	RETURN g.id AS id,
	       g.name AS name,
	       owner.id AS owner_id,
	       g.created_at AS created_at,
	       members
	ORDER BY g.name
	`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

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
			ownerID, _ := rec.Get("owner_id")

			group := &pb.Group{
				Id:            id.(string),
				Name:          name.(string),
				OwnerId:       resolveEmail(ownerID.(string)),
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

func (d *DB) RemoveMember(ctx context.Context, callerID, groupID, memberID string) (*pb.RemoveMemberResponse, error) {
	removeMemberQuery := `MATCH(g:Group {id: $groupID})
  OPTIONAL MATCH (owner:User {id: $callerID})-[o:OWNS]->(g)
  OPTIONAL MATCH (m:User {id: $memberID})-[r:MEMBER_OF]->(g)
  FOREACH (_ IN CASE WHEN o IS NOT NULL AND r IS NOT NULL THEN [1] ELSE [] END | DELETE r)
  RETURN o AS isOwner, r AS memberRel`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, txErr := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, removeMemberQuery, map[string]any{
			"callerID": callerID, "groupID": groupID,
			"memberID": memberID,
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

func (d *DB) ListResourceAccessorNames(ctx context.Context, resourceID string) (*pb.ListResourceAccessorNamesResponse, error) {
	// Return BOTH group accessors and direct user accessors
	listResourceAccessorNamesQuery := `
  MATCH (f:File {id: $resourceID})
  OPTIONAL MATCH (f)<-[:CAN_ACCESS]-(g:Group)
  OPTIONAL MATCH (f)<-[:CAN_ACCESS]-(u:User)
  RETURN f.owner_id AS owner_id,
    collect(DISTINCT g.name) AS group_names,
    collect(DISTINCT u.id) AS user_ids`

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)

	res, err := session.ExecuteRead(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, listResourceAccessorNamesQuery, map[string]any{"resourceID": resourceID})
		if err != nil {
			return nil, err
		}
		rec, err := result.Single(ctx)
		if err != nil {
			return &pb.ListResourceAccessorsResponse{}, nil
		}

		ownerID, _ := rec.Get("owner_id")
		groupNamesRaw, _ := rec.Get("group_names")
		userIDsRaw, _ := rec.Get("user_ids")

		owner := ""
		if ownerID != nil {
			owner = fmt.Sprint(ownerID)
		}

		var groupNames []string
		if arr, ok := groupNamesRaw.([]any); ok {
			for _, item := range arr {
				if item != nil {
					groupNames = append(groupNames, fmt.Sprint(item))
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

		return &pb.ListResourceAccessorNamesResponse{
			UserIds:    userIDs,
			GroupNames: groupNames,
		}, nil
	})
	if err != nil {
		log.Printf("[ListResourceAccessors] Neo4j error: %v", err)
		return nil, status.Error(codes.Internal, "failed to list resource accessors")
	}
	return res.(*pb.ListResourceAccessorNamesResponse), nil
}

func (d *DB) RevokeAccess(ctx context.Context, resourceID, targetID, callerID string) (*pb.RevokeAccessResponse, error) {
	query := `
  	MATCH (c:User {id: $callerID})
	MATCH (f:File {id: $resourceID})
	WHERE f.owner_id = c.id

	MATCH (t:User|Group {id: $targetID})-[r:CAN_ACCESS]->(f)
	WHERE t.id <> $callerID

	DELETE r
	RETURN count(*) AS deletedCount
  `

	session := d.neo4j.NewSession(ctx, neo4j.SessionConfig{AccessMode: neo4j.AccessModeWrite})
	defer session.Close(ctx)

	_, txErr := session.ExecuteWrite(ctx, func(tx neo4j.ManagedTransaction) (any, error) {
		result, err := tx.Run(ctx, query, map[string]any{
			"targetID":   targetID,
			"resourceID": resourceID,
			"callerID":   callerID,
		})
		if err != nil {
			return nil, err
		}
		recs, err := result.Collect(ctx)
		if err != nil {
			return nil, err
		}
		if len(recs) == 0 {
			return nil, status.Error(codes.NotFound, "Couldn't find permission")
		}

		rawCount, found := recs[0].Get("deletedCount")
		if !found {
			return nil, status.Error(codes.Internal, "deletedCount missing from record")
		}

		deletedCount, ok := rawCount.(int64)
		if !ok {
			return nil, status.Errorf(codes.Internal, "unexpected deletedCount type %T", deletedCount)
		}

		if deletedCount == 0 {
			return nil, status.Error(codes.NotFound, "permission not found")
		}

		return nil, nil
	})
	if txErr != nil {
		if _, ok := status.FromError(txErr); ok {
			return nil, txErr
		}
		log.Printf("[RevokeAccess] Neo4j error: %v", txErr)
		return nil, status.Error(codes.Internal, "failed to revoke access")
	}

	return &pb.RevokeAccessResponse{}, nil
}
