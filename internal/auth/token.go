package auth

import (
	"encoding/base64"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	tokenIssuer    = "neo-soft"
	tokenAudience  = "neo-soft-api"
	accessLifetime = 15 * time.Minute
)

type Claims struct {
	jwt.RegisteredClaims
	SessionID string `json:"sid"`
	TenantID  string `json:"tenant_id,omitempty"`
	Scope     string `json:"scope"`
}

type Tokens struct{ key []byte }

func NewTokens(encodedKey string) (Tokens, error) {
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) < 32 {
		return Tokens{}, errors.New("AUTH_JWT_KEY must be base64 encoding of at least 32 random bytes")
	}
	return Tokens{key: key}, nil
}

func (t Tokens) issue(user, tenant, session, scope string, now time.Time) (string, error) {
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: user, Issuer: tokenIssuer, Audience: jwt.ClaimStrings{tokenAudience},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(accessLifetime)),
		},
		SessionID: session, TenantID: tenant, Scope: scope,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.key)
}

func (t Tokens) Validate(raw string) (Claims, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return t.key, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(tokenIssuer),
		jwt.WithAudience(tokenAudience), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	validScope := claims.Scope == "tenant" && validID(claims.TenantID) ||
		claims.Scope == "platform" && claims.TenantID == ""
	if err != nil || !validScope || claims.IssuedAt == nil || claims.ExpiresAt == nil ||
		!claims.ExpiresAt.After(claims.IssuedAt.Time) ||
		!validID(claims.Subject) || !validID(claims.SessionID) {
		return Claims{}, errors.New("invalid access token")
	}
	return claims, nil
}

func validID(value string) bool {
	var id pgtype.UUID
	return len(value) == 36 && id.Scan(value) == nil && id.Valid && id.Bytes != [16]byte{}
}
