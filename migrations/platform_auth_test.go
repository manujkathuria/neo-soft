package migrations_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/auth"
)

func checkPlatformAuth(t *testing.T, ctx context.Context, db *sql.DB, router *echo.Echo, sessions auth.SessionHandler, tokens auth.Tokens, password string) {
	t.Helper()
	const admin = "platform.admin@example.com"
	router.GET("/test/platform", sessions.RequirePlatformSession(func(c *echo.Context, claims auth.Claims) error {
		return c.NoContent(http.StatusNoContent)
	}))
	call := func(method, path, token, body string, want int) string {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, want, response.Body.String())
		}
		return response.Body.String()
	}
	credentials := func(email, secret string) string {
		b, _ := json.Marshal(map[string]string{"email": email, "password": secret})
		return string(b)
	}
	readTokens := func(body string) auth.LoginResult {
		t.Helper()
		var result auth.LoginResult
		if err := json.Unmarshal([]byte(body), &result); err != nil || result.AccessToken == "" || result.RefreshToken == "" {
			t.Fatal("expected token response")
		}
		return result
	}
	platformLogin := "/api/v1/auth/platform/login"
	failure := call("POST", platformLogin, "", credentials("rohan@example.com", password), 401)
	if wrong := call("POST", platformLogin, "", credentials(admin, "wrong-password"), 401); wrong != failure {
		t.Fatal("denial responses should match")
	}
	issued := readTokens(call("POST", platformLogin, "", credentials(admin, password), 200))
	claims, err := tokens.Validate(issued.AccessToken)
	if err != nil || claims.Scope != "platform" || claims.TenantID != "" {
		t.Fatalf("invalid platform claims: %+v, %v", claims, err)
	}
	var deadline string
	if err := db.QueryRowContext(ctx, `SELECT expires_at::text FROM user_management.sessions
		WHERE id=$1 AND scope='platform' AND tenant_id IS NULL`, claims.SessionID).Scan(&deadline); err != nil {
		t.Fatal(err)
	}

	tenant := readTokens(call("POST", "/api/v1/auth/tenant/login", "",
		`{"email":"rohan@example.com","tenant_code":"narmada-services","password":"`+password+`"}`, 200))
	call("GET", "/api/v1/tenant/memberships", issued.AccessToken, "", 401)
	call("GET", "/test/platform", tenant.AccessToken, "", 401)
	call("GET", "/test/platform", issued.AccessToken, "", 204)

	refresh := func(raw string, want int) string {
		t.Helper()
		return call("POST", "/api/v1/auth/refresh", "", `{"refresh_token":"`+raw+`"}`, want)
	}
	rotated := readTokens(refresh(issued.RefreshToken, 200))
	refresh(issued.RefreshToken, 401)
	next, err := tokens.Validate(rotated.AccessToken)
	if err != nil || next.Scope != "platform" || next.TenantID != "" || next.SessionID != claims.SessionID || next.Subject != claims.Subject {
		t.Fatal("refresh changed platform session identity or scope")
	}
	var currentDeadline string
	if err := db.QueryRowContext(ctx, "SELECT expires_at::text FROM user_management.sessions WHERE id=$1", claims.SessionID).Scan(&currentDeadline); err != nil || currentDeadline != deadline {
		t.Fatal("refresh changed session deadline")
	}
	if _, err := db.ExecContext(ctx, "UPDATE user_management.users SET is_platform_admin=false WHERE email=$1", admin); err != nil {
		t.Fatal(err)
	}
	call("GET", "/test/platform", rotated.AccessToken, "", 401)
	refresh(rotated.RefreshToken, 401)
	if _, err := db.ExecContext(ctx, "UPDATE user_management.users SET is_platform_admin=true WHERE email=$1", admin); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/v1/auth/logout", rotated.AccessToken, "", 204)
	call("GET", "/test/platform", rotated.AccessToken, "", 401)
	refresh(rotated.RefreshToken, 401)

	var successes, denials int
	err = db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE action='login:succeeded' AND target_id=$1),
		count(*) FILTER (WHERE action='login:failed' AND actor_user_id IS NULL)
		FROM user_management.audit_logs WHERE scope='platform' AND tenant_id IS NULL`, claims.SessionID).Scan(&successes, &denials)
	if err != nil || successes != 1 || denials != 2 {
		t.Fatalf("unexpected platform audit counts: %d, %d, %v", successes, denials, err)
	}
}
