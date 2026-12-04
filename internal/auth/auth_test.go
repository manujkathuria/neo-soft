package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

func testTokens(t *testing.T) Tokens {
	t.Helper()
	tokens, err := NewTokens(base64.StdEncoding.EncodeToString(randomBytes(32)))
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func TestValidate(t *testing.T) {
	tokens := testTokens(t)
	now := time.Now()
	user, tenant, sessionID := newSessionID(), newSessionID(), newSessionID()
	raw, err := tokens.issue(user, tenant, sessionID, "tenant", now)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := tokens.Validate(raw)
	if err != nil || claims.Subject != user || claims.TenantID != tenant || claims.SessionID != sessionID {
		t.Fatalf("unexpected validated claims: %+v, %v", claims, err)
	}
	if _, err := testTokens(t).Validate(raw); err == nil {
		t.Error("accepted invalid signature")
	}
	expired, err := tokens.issue(user, tenant, sessionID, "tenant", now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Validate(expired); err == nil {
		t.Error("accepted expired token")
	}
	for name, mutate := range map[string]func(*Claims){
		"platform scope with tenant": func(c *Claims) { c.Scope = "platform" },
		"missing tenant":             func(c *Claims) { c.TenantID = "" },
		"wrong audience":             func(c *Claims) { c.Audience = jwt.ClaimStrings{"other"} },
		"missing issued-at":          func(c *Claims) { c.IssuedAt = nil },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := claims
			mutate(&invalid)
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, invalid).SignedString(tokens.key)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tokens.Validate(raw); err == nil {
				t.Error("accepted invalid claims")
			}
		})
	}
}

type fakeRepository struct {
	state loginState
	saved *session
}

func (r *fakeRepository) login(_ context.Context, _, _, _ string, callback func(loginState) (*session, error)) error {
	var err error
	r.saved, err = callback(r.state)
	return err
}

func TestLogin(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, password string
		eligible       bool
		wantSuccess    bool
	}{
		{"active membership", "test-password", true, true},
		{"wrong password", "wrong-password", true, false},
		{"inactive membership", "test-password", false, false},
		{"suspended tenant", "test-password", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{state: loginState{userID: newSessionID(), tenantID: newSessionID(), passwordHash: string(hash), eligible: tc.eligible}}
			tokens := testTokens(t)
			service := &Service{repo: repo, tokens: tokens, dummyHash: hash}
			result, err := service.Login(context.Background(), LoginInput{Password: tc.password})
			if !tc.wantSuccess {
				if !errors.Is(err, ErrInvalidCredentials) || repo.saved != nil || result.AccessToken != "" {
					t.Fatal("expected generic denial without a session or token")
				}
				return
			}
			if err != nil || repo.saved == nil {
				t.Fatalf("expected session: %v", err)
			}
			claims, err := tokens.Validate(result.AccessToken)
			digest := sha256.Sum256([]byte(result.RefreshToken))
			if err != nil || claims.TenantID != repo.state.tenantID || claims.SessionID != repo.saved.id ||
				repo.saved.refreshHash != hex.EncodeToString(digest[:]) {
				t.Fatal("token claims or stored refresh hash do not match")
			}
		})
	}
}
