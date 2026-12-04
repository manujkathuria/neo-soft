package migrations_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/audit"
	"github.com/manujkathuria/neo-soft/internal/auth"
	"github.com/manujkathuria/neo-soft/internal/health"
	"github.com/manujkathuria/neo-soft/internal/httpapi"
	"github.com/manujkathuria/neo-soft/internal/memberships"
	"github.com/manujkathuria/neo-soft/internal/rbac"
	"github.com/manujkathuria/neo-soft/internal/seed"
	"github.com/manujkathuria/neo-soft/internal/tenants"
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
	sessions := auth.NewSessionHandler(auth.NewSessionService(auth.NewRepository(db), tokens))
	rbacRepo := rbac.NewRepository(db)
	access := rbac.NewService(rbacRepo)
	members := memberships.NewHandler(memberships.NewService(memberships.NewRepository(db), access))
	roles := rbac.NewRoleHandler(rbac.NewRoleService(rbacRepo, access))
	router := httpapi.NewRouter(health.NewHandler(db), auth.NewHandler(service), sessions, members, roles, tenants.NewHandler(tenants.NewService(tenants.NewRepository(db))), auth.NewProfileHandler(auth.NewProfileService(auth.NewRepository(db))), audit.NewHandler(audit.NewService(audit.NewRepository(db), access)))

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
	t.Run("refresh and logout", func(t *testing.T) { checkSessionLifecycle(t, ctx, db, router, tokens, password) })
	t.Run("RBAC and member listing", func(t *testing.T) { checkMembershipListing(t, ctx, db, router, password) })
	t.Run("tenant member management", func(t *testing.T) { checkMemberManagement(t, ctx, db, router, password) })
	t.Run("tenant role management", func(t *testing.T) { checkRoleManagement(t, ctx, db, router, password) })
	t.Run("platform authentication", func(t *testing.T) { checkPlatformAuth(t, ctx, db, router, sessions, tokens, password) })
	t.Run("platform tenant management", func(t *testing.T) { checkPlatformTenants(t, ctx, db, router, password) })
	t.Run("self-service profile and audit", func(t *testing.T) { checkProfileAndAudit(t, ctx, db, router, password) })
}

func checkSessionLifecycle(t *testing.T, ctx context.Context, db *sql.DB, router *echo.Echo, tokens auth.Tokens, password string) {
	post := func(path, body, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/"+path, strings.NewReader(body)).WithContext(ctx)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	readTokens := func(response *httptest.ResponseRecorder) auth.LoginResult {
		t.Helper()
		var result auth.LoginResult
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil ||
			result.AccessToken == "" || result.RefreshToken == "" {
			t.Fatalf("expected token response, got HTTP %d", response.Code)
		}
		return result
	}

	login := readTokens(post("tenant/login", `{"email":"rohan@example.com","password":"`+password+`","tenant_code":"narmada-services"}`, ""))
	claims, err := tokens.Validate(login.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	var before, after string
	if err := db.QueryRowContext(ctx, "SELECT expires_at::text FROM user_management.sessions WHERE id=$1", claims.SessionID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	refreshBody := func(raw string) string { return `{"refresh_token":"` + raw + `"}` }
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- post("refresh", refreshBody(login.RefreshToken), "") }()
	}
	successes, denials := 0, 0
	var rotated auth.LoginResult
	for range 2 {
		response := <-results
		switch response.Code {
		case http.StatusOK:
			successes++
			rotated = readTokens(response)
		case http.StatusUnauthorized:
			denials++
		}
	}
	if successes != 1 || denials != 1 || rotated.RefreshToken == login.RefreshToken {
		t.Fatalf("expected one rotation and one denial, got %d and %d", successes, denials)
	}
	if retry := post("refresh", refreshBody(login.RefreshToken), ""); retry.Code != http.StatusUnauthorized {
		t.Fatalf("rotated token returned %d", retry.Code)
	}
	newClaims, err := tokens.Validate(rotated.AccessToken)
	if err != nil || newClaims.SessionID != claims.SessionID ||
		newClaims.TenantID != claims.TenantID || newClaims.Subject != claims.Subject {
		t.Fatal("rotation changed the session identity or scope")
	}
	if err := db.QueryRowContext(ctx, "SELECT expires_at::text FROM user_management.sessions WHERE id=$1", claims.SessionID).Scan(&after); err != nil || after != before {
		t.Fatalf("rotation changed expiration: %v", err)
	}
	if logout := post("logout", "", rotated.AccessToken); logout.Code != http.StatusNoContent {
		t.Fatalf("logout returned %d", logout.Code)
	}
	if logout := post("logout", "", rotated.AccessToken); logout.Code != http.StatusUnauthorized {
		t.Fatalf("revoked access token returned %d", logout.Code)
	}
	if refresh := post("refresh", refreshBody(rotated.RefreshToken), ""); refresh.Code != http.StatusUnauthorized {
		t.Fatalf("revoked refresh token returned %d", refresh.Code)
	}
}
