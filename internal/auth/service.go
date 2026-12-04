package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

type PlatformLoginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type LoginInput struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	TenantCode string `json:"tenant_code"`
}

type LoginResult struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

type loginState struct {
	userID, tenantID, passwordHash string
	eligible                       bool
}

type session struct {
	id, refreshHash string
	expiresAt       time.Time
}

type loginRepository interface {
	login(ctx context.Context, email, tenantCode, scope string, authenticate func(loginState) (*session, error)) error
}

type Service struct {
	repo      loginRepository
	tokens    Tokens
	dummyHash []byte
}

func NewService(repo loginRepository, tokens Tokens) (*Service, error) {
	dummyHash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Service{repo: repo, tokens: tokens, dummyHash: dummyHash}, nil
}

func (s *Service) Login(ctx context.Context, input LoginInput) (LoginResult, error) {
	return s.login(ctx, input.Email, input.Password, input.TenantCode, "tenant")
}

func (s *Service) PlatformLogin(ctx context.Context, input PlatformLoginInput) (LoginResult, error) {
	return s.login(ctx, input.Email, input.Password, "", "platform")
}

func (s *Service) login(ctx context.Context, email, password, tenantCode, scope string) (LoginResult, error) {
	var result LoginResult
	err := s.repo.login(ctx, email, tenantCode, scope, func(state loginState) (*session, error) {
		hash := s.dummyHash
		if state.passwordHash != "" {
			hash = []byte(state.passwordHash)
		}
		if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || !state.eligible {
			return nil, nil
		}
		id := newSessionID()
		refresh := newRefreshToken()
		now := time.Now()
		access, err := s.tokens.issue(state.userID, state.tenantID, id, scope, now)
		if err != nil {
			return nil, err
		}
		result = LoginResult{AccessToken: access, RefreshToken: refresh, TokenType: "Bearer", ExpiresIn: int(accessLifetime.Seconds())}
		return &session{id: id, refreshHash: refreshHash(refresh), expiresAt: now.Add(7 * 24 * time.Hour)}, nil
	})
	if err != nil {
		return LoginResult{}, err
	}
	if result.AccessToken == "" {
		return LoginResult{}, ErrInvalidCredentials
	}
	return result, nil
}

func randomBytes(size int) []byte {
	b := make([]byte, size)
	rand.Read(b)
	return b
}

func newSessionID() string {
	b := randomBytes(16)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
