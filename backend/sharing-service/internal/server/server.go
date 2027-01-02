package server

import (
	"context"
	"log"
	"log/slog"
	"strings"

	pb "gen/sharing-service-gen"
	userpb "gen/user-service-gen"

	"github.com/FTNDreamTeam/FileSify/backend/sharing-service/internal/db"
	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const maxGroupNameLen = 50

type SharingServer struct {
	pb.UnimplementedSharingServiceServer
	database   *db.DB
	userClient userpb.UserServiceClient
}

func NewSharingServer(neo4jDriver neo4j.DriverWithContext, userClient userpb.UserServiceClient) *SharingServer {
	return &SharingServer{
		database:   db.New(neo4jDriver),
		userClient: userClient,
	}
}

func (s *SharingServer) authenticate(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", status.Error(codes.Unauthenticated, "missing token")
	}
	resp, err := s.userClient.ValidateToken(ctx, &userpb.ValidateTokenRequest{Token: token})
	if err != nil {
		slog.Warn("token_invalid", "event", "auth.token.invalid", "reason", "user_service_rejected", "endpoint", "authenticate", "error", err.Error(), "status", "failure")
		return "", status.Error(codes.Unauthenticated, "invalid or expired token")
	}
	if resp.GetUserId() == "" {
		slog.Warn("token_invalid", "event", "auth.token.invalid", "reason", "empty_user_id", "endpoint", "authenticate", "status", "failure")
		return "", status.Error(codes.Unauthenticated, "invalid or expired token")
	}
	return resp.GetUserId(), nil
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

func (s *SharingServer) CreateGroup(ctx context.Context, req *pb.CreateGroupRequest) (*pb.CreateGroupResponse, error) {
	// Authenticate
	ownerID, err := s.authenticate(ctx, req.GetToken())
	if err != nil {
		return nil, err
	}

	// Validate Name
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		slog.Warn("validation_failure", "event", "sharing.group.validation", "field", "name", "reason", "empty", "user_id", ownerID, "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "Group name cannot be empty")
	}
	if len([]rune(name)) > maxGroupNameLen {
		slog.Warn("validation_failure", "event", "sharing.group.validation", "field", "name", "reason", "too_long", "user_id", ownerID, "status", "failure")
		return nil, status.Errorf(codes.InvalidArgument, "Group name cannot exceed %d characters", maxGroupNameLen)
	}

	return s.database.CreateGroup(ctx, ownerID, name)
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
		slog.Warn("validation_failure", "event", "sharing.member.validation", "reason", "missing_fields", "user_id", callerId, "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "Group and User email are required")
	}

	lookup, err := s.userClient.GetUserByEmail(ctx, &userpb.GetUserByEmailRequest{Email: memberEmail})
	if err != nil || !lookup.GetFound() || lookup.GetId() == "" {
		return nil, status.Error(codes.NotFound, "Couldn't find user with that email")
	}
	user := &db.User{
		ID:        lookup.GetId(),
		FirstName: lookup.GetFirstName(),
		LastName:  lookup.GetLastName(),
		Email:     lookup.GetEmail(),
	}

	if user.ID == callerId {
		return nil, status.Error(codes.InvalidArgument, "Owner is already part of group")
	}

	return s.database.AddUser(ctx, user, callerId, groupId)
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

	return s.database.ListGroups(ctx, callerID, resolveEmail)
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
		slog.Warn("validation_failure", "event", "sharing.member.validation", "reason", "missing_fields", "user_id", callerId, "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "Group and User email are required")
	}

	lookup, err := s.userClient.GetUserByEmail(ctx, &userpb.GetUserByEmailRequest{Email: memberEmail})
	if err != nil {
		slog.Error("state_unexpected", "event", "sharing.state.unexpected", "reason", "user_lookup_failed", "group_id", groupId, "error", err.Error(), "status", "failure")
		return nil, status.Error(codes.Internal, "Failed to look up user")
	}
	if !lookup.GetFound() || lookup.GetId() == "" {
		slog.Warn("access_denied", "event", "sharing.access.denied", "action", "remove_member", "group_id", groupId, "reason", "user_not_found", "status", "failure")
		return nil, status.Error(codes.NotFound, "Couldn't find user with that email")
	}
	memberId := lookup.GetId()

	if memberId == callerId {
		slog.Warn("access_denied", "event", "sharing.access.denied", "action", "remove_member", "group_id", groupId, "user_id", callerId, "reason", "cannot_remove_owner", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "Can't remove the owner")
	}

	return s.database.RemoveMember(ctx, callerId, groupId, memberId)
}

func (s *SharingServer) ShareResource(ctx context.Context, req *pb.ShareResourceRequest) (*pb.ShareResourceResponse, error) {
	if req.GetOwnerId() == "" || req.GetResourceId() == "" || req.GetTargetId() == "" {
		slog.Warn("validation_failure", "event", "sharing.share.validation", "reason", "missing_fields", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "owner_id, resource_id, and target_id are required")
	}
	if req.GetResourceKind() != "file" && req.GetResourceKind() != "folder" {
		slog.Warn("validation_failure", "event", "sharing.share.validation", "field", "resource_kind", "reason", "invalid_value", "value", req.GetResourceKind(), "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "resource_kind must be 'file' or 'folder'")
	}
	if req.GetTargetKind() != "group" && req.GetTargetKind() != "user" {
		slog.Warn("validation_failure", "event", "sharing.share.validation", "field", "target_kind", "reason", "invalid_value", "value", req.GetTargetKind(), "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "target_kind must be 'group' or 'user'")
	}

	return s.database.ShareResource(ctx, req.GetTargetKind(), req.GetTargetId(), req.GetResourceId(), req.GetResourceName(), req.GetOwnerId())
}

func (s *SharingServer) ListAccessibleResources(ctx context.Context, req *pb.ListAccessibleResourcesRequest) (*pb.ListAccessibleResourcesResponse, error) {
	if req.GetUserId() == "" {
		slog.Warn("validation_failure", "event", "sharing.validation", "field", "user_id", "reason", "empty", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}

	return s.database.ListAccessibleResources(ctx, req.GetUserId())
}

func (s *SharingServer) CheckAccess(ctx context.Context, req *pb.CheckAccessRequest) (*pb.CheckAccessResponse, error) {
	if req.GetUserId() == "" || req.GetResourceId() == "" {
		slog.Warn("validation_failure", "event", "sharing.validation", "field", "user_id", "reason", "empty", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "user_id and resource_id are required")
	}

	return s.database.CheckAccess(ctx, req.GetUserId(), req.GetResourceId())
}

func (s *SharingServer) ListGroupMembers(ctx context.Context, req *pb.ListGroupMembersRequest) (*pb.ListGroupMembersResponse, error) {
	if req.GetGroupId() == "" {
		slog.Warn("validation_failure", "event", "sharing.validation", "field", "user_id", "reason", "empty", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "group_id is required")
	}

	return s.database.ListGroupMembers(ctx, req.GetGroupId())
}

func (s *SharingServer) ListUserGroups(ctx context.Context, req *pb.ListUserGroupsRequest) (*pb.ListUserGroupsResponse, error) {
	if req.GetUserId() == "" {
		slog.Warn("validation_failure", "event", "sharing.validation", "field", "user_id", "reason", "empty", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}

	return s.database.ListUserGroups(ctx, req.GetUserId())
}

func (s *SharingServer) ListResourceAccessors(ctx context.Context, req *pb.ListResourceAccessorsRequest) (*pb.ListResourceAccessorsResponse, error) {
	if req.GetResourceId() == "" {
		slog.Warn("validation_failure", "event", "sharing.validation", "field", "user_id", "reason", "empty", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "resource_id is required")
	}

	return s.database.ListResourceAccessors(ctx, req.GetResourceId())
}

func (s *SharingServer) ListResourceAccessorNames(ctx context.Context, req *pb.ListResourceAccessorsRequest) (*pb.ListResourceAccessorNamesResponse, error) {
	if req.GetResourceId() == "" {
		return nil, status.Error(codes.InvalidArgument, "resource_id is required")
	}

	return s.database.ListResourceAccessorNames(ctx, req.GetResourceId())
}

func (s *SharingServer) RevokeAccess(ctx context.Context, req *pb.RevokeAccessRequest) (*pb.RevokeAccessResponse, error) {
	if req.GetFileId() == "" || req.GetTargetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "file is required")
	}

	token, err := extractToken(ctx)
	if err != nil {
		log.Printf("Error extracting token: %v", err)
		return nil, err
	}

	callerID, err := s.authenticate(ctx, token)
	if err != nil {
		log.Printf("Error authenticating: %v", err)
		return nil, err
	}

	return s.database.RevokeAccess(ctx, req.GetFileId(), req.GetTargetId(), callerID)
}
