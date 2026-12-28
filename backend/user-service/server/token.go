package server

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/FTNDreamTeam/FileSify/backend/user-service/db"
	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

const tokenTTL = 24 * time.Hour

func jwtSecret() []byte {
	s := os.Getenv("JWT_SECRET")
	if s == "" {
		panic("JWT_SECRET is not set")
	}
	return []byte(s)
}

func GenerateToken(userID, email string, role db.Role) (string, error) {
	claims := jwt.MapClaims{
		"sub":   userID,
		"email": email,
		"role":  role.String(),
		"iat":   time.Now().Unix(),
		"exp":   time.Now().Add(tokenTTL).Unix(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString(jwtSecret())
	if err != nil {
		slog.Error("token_sign_failed", "event", "auth.token.sign_failed", "reason", err.Error(), "status", "failure")
		return "", fmt.Errorf("sign jwt: %w", err)
	}
	return signed, nil
}

func ParseAndValidateToken(tokenString string) (string, db.Role, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("Unexpected signing method: %v", t.Header["alg"])
		}
		return jwtSecret(), nil
	})

	if err != nil {
		// Classify the failure for the audit log
		reason := "malformed"
		switch {
		case errors.Is(err, jwt.ErrTokenExpired):
			reason = "expired"
		case errors.Is(err, jwt.ErrTokenSignatureInvalid):
			reason = "signature_invalid"
		case errors.Is(err, jwt.ErrTokenMalformed):
			reason = "malformed"
		case errors.Is(err, jwt.ErrTokenNotValidYet):
			reason = "not_yet_valid"
		}
		slog.Warn("token_invalid", "event", "auth.token.invalid", "reason", reason, "status", "failure")
		return "", db.UKNOWN, fmt.Errorf("Invalid token: %v", err)
	}

	if !token.Valid {
		slog.Warn("token_invalid", "event", "auth.token.invalid", "reason", "not_valid", "status", "failure")
		return "", db.UKNOWN, errors.New("Token is not valid")
	}

	userID := claims.UserID
	if userID == "" {
		userID = claims.Subject
	}
	if userID == "" {
		slog.Warn("token_invalid", "event", "auth.token.invalid", "reason", "missing_subject", "status", "failure")
		return "", db.UKNOWN, errors.New("UserId not found in token claims")
	}
	role, _ := db.RoleFromString(claims.Role)
	if !role.IsValid() {
		slog.Warn("token_invalid", "event", "auth.token.invalid", "reason", "invalid_role", "status", "failure")
		return userID, db.UKNOWN, errors.New("Invalid or missing role in token claims")
	}
	return userID, role, nil
}
