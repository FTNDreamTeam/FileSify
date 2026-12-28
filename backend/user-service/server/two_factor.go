package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"github.com/FTNDreamTeam/FileSify/backend/user-service/db"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type TwoFactorService struct {
	rdb        *redis.Client
	hmacSecret []byte
}

func NewTFAService(rdb *redis.Client, hmacSecret []byte) *TwoFactorService {
	return &TwoFactorService{
		rdb:        rdb,
		hmacSecret: hmacSecret,
	}
}

type PendingSession struct {
	UserID string  `json:"user_id"`
	Email  string  `json:"email"`
	Role   db.Role `json:"role"`
}

func (s *TwoFactorService) GenerateOTP(ctx context.Context, userId string) (string, error) {
	coolDownKey := fmt.Sprintf("otp:cooldown:%s", userId)
	ok, err := s.rdb.SetNX(ctx, coolDownKey, "1", 60*time.Second).Result()
	if err != nil {
		return "", status.Errorf(codes.Internal, "[user-service/two-factor] Failed to set Redis cooldown: %s", err)
	}
	if !ok {
		slog.Warn("2fa_cooldown", "event", "auth.2fa.failed", "reason", "cooldown", "user_id", userId, "status", "failure")
		return "", status.Errorf(codes.PermissionDenied, "[user-service/two-factor] Please wait 60 seconds before requesting a new code %s", err)
	}

	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", status.Errorf(codes.Internal, "[user-service/two-factor] Failed random: %s", err)
	}
	code := fmt.Sprintf("%06d", n.Int64())

	hashedCode := s.hashOTP(userId, code)

	pipe := s.rdb.Pipeline()
	pipe.Set(ctx, fmt.Sprintf("otp:code:%s", userId), hashedCode, 5*time.Minute)
	pipe.Del(ctx, fmt.Sprintf("otp:attempts:%s", userId))
	if _, err := pipe.Exec(ctx); err != nil {
		return "", status.Error(codes.Internal, "[user-service/two-factor] Failed saving otp")
	}

	return code, nil
}

func (s *TwoFactorService) hashOTP(userId string, code string) string {
	mac := hmac.New(sha256.New, s.hmacSecret)
	mac.Write([]byte(userId + ":" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *TwoFactorService) VerifyOTP(ctx context.Context, userId string, submittedCode string) (bool, error) {
	codeKey := fmt.Sprintf("otp:code:%s", userId)
	attemptsKey := fmt.Sprintf("otp:attempts:%s", userId)

	attempts, err := s.rdb.Incr(ctx, attemptsKey).Result()
	if err != nil {
		return false, status.Errorf(codes.Internal, "[user-service/two-factor] Error loading failed attempts:%s", err)
	}
	if attempts == 1 {
		s.rdb.Expire(ctx, attemptsKey, 5*time.Minute)
	}
	if attempts > 5 {
		slog.Warn("2fa_bruteforce", "event", "auth.2fa.failed", "reason", "too_many_attempts", "user_id", userId, "attempts", attempts, "status", "failure")
		s.rdb.Del(ctx, codeKey) // Invalidate OTP immediately on brute-force
		return false, status.Errorf(codes.PermissionDenied, "[user-service/two-factor] Too many failed attempts, request a new codes:%s", err)
	}

	storedHash, err := s.rdb.Get(ctx, codeKey).Result()
	if err == redis.Nil {
		slog.Warn("2fa_expired", "event", "auth.2fa.failed", "reason", "code_expired", "user_id", userId, "status", "failure")
		return false, status.Errorf(codes.Internal, "[user-service/two-factor] Code expired or not found:%s", err)
	}
	if err != nil {
		return false, err
	}

	submittedHash := s.hashOTP(userId, submittedCode)
	if subtle.ConstantTimeCompare([]byte(storedHash), []byte(submittedHash)) != 1 {
		slog.Warn("2fa_wrong_code", "event", "auth.2fa.failed", "reason", "wrong_code", "user_id", userId, "status", "failure")
		return false, status.Errorf(codes.PermissionDenied, "[user-service/two-factor] Codes do not match:%s", err)
	}

	s.rdb.Del(ctx, codeKey, attemptsKey)
	return true, nil
}

func (s *TwoFactorService) StartChallenge(ctx context.Context, userId string, email string, role db.Role) (pendingToken string, otpCode string, err error) {
	otpCode, err = s.GenerateOTP(ctx, userId)
	if err != nil {
		return "", "", status.Errorf(codes.Internal, "[user-service/two-factor] Failed to generate OTP:%s", err)
	}

	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		return "", "", status.Errorf(codes.Internal, "[user-service/two-factor] Failed to generate pending token:%s", err)
	}
	pendingToken = hex.EncodeToString(rawToken)

	payload, err := json.Marshal(PendingSession{
		UserID: userId,
		Email:  email,
		Role:   role,
	})
	if err != nil {
		return "", "", status.Errorf(codes.Internal, "[user-service/two-factor] Failed to marshal:%s", err)
	}

	pendingKey := fmt.Sprintf("auth:pending:%s", pendingToken)
	if err := s.rdb.Set(ctx, pendingKey, payload, 5*time.Minute).Err(); err != nil {
		return "", "", status.Errorf(codes.Internal, "[user-service/two-factor] Failed to save pending token to Redis:%s", err)
	}

	return pendingToken, otpCode, nil
}

func (s *TwoFactorService) CompleteChallenge(ctx context.Context, pendingToken string, submittedCode string) (*PendingSession, error) {
	pendingKey := fmt.Sprintf("auth:pending:%s", pendingToken)

	rawSession, err := s.rdb.Get(ctx, pendingKey).Result()
	if err == redis.Nil {
		slog.Warn("2fa_session_expired", "event", "auth.token.invalid", "reason", "session_expired", "token_prefix", pendingToken[:min(8, len(pendingToken))], "status", "failure")
		return nil, status.Errorf(codes.NotFound, "[user-service/two-factor] Login session expired please login again:%s", err)
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "[user-service/two-factor] Error validating login session:%s", err)
	}

	var session PendingSession
	if err := json.Unmarshal([]byte(rawSession), &session); err != nil {
		return nil, status.Errorf(codes.Internal, "[user-service/two-factor] Error unmarshaling session:%s", err)
	}
	coolDownKey := fmt.Sprintf("otp:cooldown:%s", session.UserID)

	valid, err := s.VerifyOTP(ctx, session.UserID, submittedCode)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "[user-service/two-factor] Error verifying OTP:%s", err)
	}
	if !valid {
		return nil, status.Errorf(codes.PermissionDenied, "[user-service/two-factor] Invalid verification code:%s", err)
	}

	s.rdb.Del(ctx, pendingKey)
	s.rdb.Del(ctx, coolDownKey)

	return &session, nil
}
