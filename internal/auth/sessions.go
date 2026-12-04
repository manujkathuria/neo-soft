package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"
)

type sessionRepository interface {
	rotate(ctx context.Context, previousHash, nextHash string) (Claims, error)
	active(ctx context.Context, claims Claims) (bool, error)
	revoke(ctx context.Context, claims Claims) error
}

type SessionService struct {
	repo   sessionRepository
	tokens Tokens
}

func NewSessionService(repo sessionRepository, tokens Tokens) *SessionService {
	return &SessionService{repo: repo, tokens: tokens}
}

func refreshHash(raw string) string {
	hash := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(hash[:])
}

func newRefreshToken() string {
	return base64.RawURLEncoding.EncodeToString(randomBytes(32))
}

func (s *SessionService) Refresh(ctx context.Context, previous string) (LoginResult, error) {
	if len(previous) != base64.RawURLEncoding.EncodedLen(32) {
		return LoginResult{}, ErrInvalidCredentials
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(previous); err != nil {
		return LoginResult{}, ErrInvalidCredentials
	}
	next := newRefreshToken()
	claims, err := s.repo.rotate(ctx, refreshHash(previous), refreshHash(next))
	if err != nil {
		return LoginResult{}, err
	}
	access, err := s.tokens.issue(claims.Subject, claims.TenantID, claims.SessionID, claims.Scope, time.Now())
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{AccessToken: access, RefreshToken: next, TokenType: "Bearer", ExpiresIn: int(accessLifetime.Seconds())}, nil
}

func (s *SessionService) Authenticate(ctx context.Context, raw string) (Claims, error) {
	claims, err := s.tokens.Validate(raw)
	if err != nil {
		return Claims{}, ErrInvalidCredentials
	}
	active, err := s.repo.active(ctx, claims)
	if err != nil {
		return Claims{}, err
	}
	if !active {
		return Claims{}, ErrInvalidCredentials
	}
	return claims, nil
}

func (s *SessionService) Logout(ctx context.Context, claims Claims) error {
	return s.repo.revoke(ctx, claims)
}
