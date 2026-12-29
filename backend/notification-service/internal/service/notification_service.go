package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	notificationpb "gen/notification-service-gen"
	userpb "gen/user-service-gen"

	"github.com/FTNDreamTeam/FileSify/backend/notification-service/internal/repo"
	"github.com/gocql/gocql"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	ErrTokenRequired = errors.New("token is required")
	ErrInvalidToken  = errors.New("invalid or expired token")
)

type NotificationService struct {
	repo       *repo.NotificationRepo
	userClient userpb.UserServiceClient
}

func NewNotificationService(r *repo.NotificationRepo, uc userpb.UserServiceClient) *NotificationService {
	return &NotificationService{repo: r, userClient: uc}
}

func (s *NotificationService) ListNotifications(ctx context.Context, token string) ([]*notificationpb.Notification, error) {
	if token == "" {
		slog.Warn("validation_failure", "event", "notification.list.validation", "field", "token", "reason", "empty", "status", "failure")
		return nil, ErrTokenRequired
	}

	// Validate JWT with User Service
	valResp, err := s.userClient.ValidateToken(ctx, &userpb.ValidateTokenRequest{Token: token})
	if err != nil {
		slog.Warn("token_invalid", "event", "auth.token.invalid", "reason", "user_service_rejected", "endpoint", "ListNotifications", "status", "failure")
		return nil, ErrInvalidToken
	}

	userID := valResp.GetUserId()
	if userID == "" {
		slog.Warn("token_invalid", "event", "auth.token.invalid", "reason", "empty_user_id", "endpoint", "ListNotifications", "status", "failure")
		return nil, ErrInvalidToken
	}

	// Call repo + return notifications
	return s.repo.List(ctx, userID)
}

// CreateNotification validates the request, resolves the actor display name,
// builds the notification from a kind-based template, inserts it into Cassandra,
// and returns the created response. The handler is a pure passthrough.
func (s *NotificationService) CreateNotification(ctx context.Context, req *notificationpb.CreateNotificationRequest) (*notificationpb.CreateNotificationResponse, error) {
	// Validation — service owns it (handler is a passthrough)
	if req.GetRecipientUserId() == "" {
		slog.Warn("validation_failure", "event", "notification.create.validation", "field", "recipient_user_id", "reason", "empty", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "recipient_user_id is required")
	}
	if req.GetKind() == notificationpb.NotificationKind_KIND_UNKNOWN {
		slog.Warn("validation_failure", "event", "notification.create.validation", "field", "kind", "reason", "empty", "status", "failure")
		return nil, status.Error(codes.InvalidArgument, "kind is required")
	}

	// Resolve actor display name via User service
	actorDisplay := s.resolveActorDisplay(ctx, req.GetActorUserId())

	// Build content from kind-based template
	ntype, title, body, resourceType := buildNotificationContent(req, actorDisplay)
	if ntype == "" {
		slog.Warn("validation_failure", "event", "notification.create.validation", "field", "kind", "reason", "unsupported_value", "value", req.GetKind().String(), "status", "failure")
		return nil, status.Errorf(codes.InvalidArgument, "unsupported notification kind: %v", req.GetKind())
	}

	n := &notificationpb.Notification{
		Id:           gocql.TimeUUID().String(),
		Type:         ntype,
		Channel:      "in_app",
		Title:        title,
		Body:         body,
		IsRead:       false,
		ActorUserId:  req.GetActorUserId(),
		ResourceId:   req.GetResourceId(),
		ResourceType: resourceType,
		CreatedAt:    timestamppb.New(time.Now()),
	}

	if err := s.repo.Insert(ctx, req.GetRecipientUserId(), n); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to insert notification: %v", err)
	}
	return &notificationpb.CreateNotificationResponse{Id: n.GetId()}, nil
}

// resolveActorDisplay returns "FirstName LastName (email)" with graceful fallbacks
func (s *NotificationService) resolveActorDisplay(ctx context.Context, actorID string) string {
	if actorID == "" {
		return "Someone"
	}

	lookup, err := s.userClient.GetUserByID(ctx, &userpb.GetUserByIDRequest{UserId: actorID})
	if err != nil || !lookup.GetFound() {
		slog.Warn("resolve_actor_display_failed", "event", "notification.actor_lookup.failed", "actor_id", actorID, "error", err)
		return actorID
	}

	first := strings.TrimSpace(lookup.GetFirstName())
	last := strings.TrimSpace(lookup.GetLastName())
	email := strings.TrimSpace(lookup.GetEmail())
	name := strings.TrimSpace(first + " " + last)

	switch {
	case name != "" && email != "":
		return fmt.Sprintf("%s (%s)", name, email)
	case name != "":
		return name
	case email != "":
		return email
	}
	return actorID
}

// buildNotificationContent returns (type, title, body, resourceType) for a given CreateNotificationRequest
func buildNotificationContent(req *notificationpb.CreateNotificationRequest, actorDisplay string) (string, string, string, string) {
	name := req.GetResourceName()
	parent := req.GetParentFolderName()

	switch req.GetKind() {
	case notificationpb.NotificationKind_KIND_SHARE_FILE:
		return "share", "File shared with you",
			fmt.Sprintf(`%s shared the file "%s" with you.`, actorDisplay, name), "file"

	case notificationpb.NotificationKind_KIND_SHARE_FOLDER:
		return "share", "Folder shared with you",
			fmt.Sprintf(`%s shared the folder "%s" with you.`, actorDisplay, name), "folder"

	case notificationpb.NotificationKind_KIND_NEW_FILE_IN_FOLDER:
		return "new_file", "New file in shared folder",
			fmt.Sprintf(`%s added "%s" to the shared folder "%s".`, actorDisplay, name, parent), "file"

	case notificationpb.NotificationKind_KIND_NEW_VERSION:
		return "new_version", "File updated",
			fmt.Sprintf(`%s uploaded a new version of "%s".`, actorDisplay, name), "file"
	}

	return "", "", "", ""
}
