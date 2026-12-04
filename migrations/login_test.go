package migrations_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/auth"
	"github.com/manujkathuria/neo-soft/internal/seed"
)

func checkLoginEligibility(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	const password = "integration-test-password"
	created, err := seed.Run(ctx, db, seed.Config{
		PlatformAdminPassword: password, PriyaPassword: password, RohanPassword: password,
	})
	if err != nil || !created {
		t.Fatalf("seed login fixtures: created=%v, err=%v", created, err)
	}

	tokens, err := auth.NewTokens(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	service, err := auth.NewService(auth.NewRepository(db), tokens)
	if err != nil {
		t.Fatal(err)
	}
	router := echo.New()
	router.POST("/api/v1/auth/tenant/login", auth.NewHandler(service).TenantLogin)

	for _, tc := range []struct {
		name, code, setup string
	}{
		{"suspended tenant", "sahyadri-tech",
			`UPDATE user_management.tenants SET status='suspended' WHERE code='sahyadri-tech'`},
		{"soft-deleted membership", "narmada-services",
			`UPDATE user_management.tenant_memberships SET deleted_at=now()
			WHERE tenant_id=(SELECT id FROM user_management.tenants WHERE code='narmada-services')
			AND user_id=(SELECT id FROM user_management.users WHERE email='priya@example.com')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.ExecContext(ctx, tc.setup); err != nil {
				t.Fatal(err)
			}
			body := strings.NewReader(`{"email":"priya@example.com","password":"` + password + `","tenant_code":"` + tc.code + `"}`)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/tenant/login", body).WithContext(ctx)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusUnauthorized || strings.TrimSpace(response.Body.String()) !=
				`{"error":{"code":"INVALID_CREDENTIALS","message":"Invalid credentials."}}` {
				t.Fatalf("expected generic 401, got %d", response.Code)
			}
			var sessions, failures int
			err := db.QueryRowContext(ctx, `SELECT
				(SELECT count(*) FROM user_management.sessions),
				(SELECT count(*) FROM user_management.audit_logs a JOIN user_management.tenants t ON a.tenant_id=t.id
				 WHERE t.code=$1 AND a.action='login:failed' AND a.scope='tenant' AND a.actor_user_id IS NULL)`, tc.code).
				Scan(&sessions, &failures)
			if err != nil || sessions != 0 || failures != 1 {
				t.Fatalf("expected zero sessions and one scoped audit failure, got %d and %d: %v", sessions, failures, err)
			}
		})
	}
}
