package migrations_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/audit"
	"github.com/manujkathuria/neo-soft/internal/auth"
)

func checkProfileAndAudit(t *testing.T, ctx context.Context, db *sql.DB, router *echo.Echo, password string) {
	t.Helper()
	const email = "platform.admin@example.com"
	const replacement = "replacement-test-password"
	_, err := db.ExecContext(ctx, `INSERT INTO user_management.tenant_memberships (id,tenant_id,user_id,updated_at)
		SELECT 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',t.id,u.id,CURRENT_TIMESTAMP
		FROM user_management.tenants t, user_management.users u
		WHERE t.code='narmada-services' AND u.email=$1`, email)
	if err != nil {
		t.Fatal(err)
	}

	send := func(method, path, token string, input any) *httptest.ResponseRecorder {
		body, _ := json.Marshal(input)
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(string(body))).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	call := func(method, path, token string, input any, want int) []byte {
		t.Helper()
		rec := send(method, path, token, input)
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	login := func(account, secret, code string) auth.LoginResult {
		t.Helper()
		path := "auth/platform/login"
		payload := map[string]string{"email": account, "password": secret}
		if code != "" {
			path = "auth/tenant/login"
			payload["tenant_code"] = code
		}
		var tokens auth.LoginResult
		if err := json.Unmarshal(call("POST", path, "", payload, 200), &tokens); err != nil || tokens.AccessToken == "" {
			t.Fatal("expected login tokens")
		}
		return tokens
	}
	profile := func(raw []byte) auth.Profile {
		t.Helper()
		var p auth.Profile
		if err := json.Unmarshal(raw, &p); err != nil || p.ID == "" || strings.Contains(string(raw), "password") {
			t.Fatal("expected a profile without credentials")
		}
		return p
	}
	platform := login(email, password, "")
	tenant := login(email, password, "narmada-services")
	admin := login("rohan@example.com", password, "narmada-services").AccessToken
	sahyadriAdmin := login("priya@example.com", password, "sahyadri-tech").AccessToken
	call("GET", "auth/me", "", nil, 401)
	self := profile(call("GET", "auth/me", platform.AccessToken, nil, 200))
	if self.Scope != "platform" || self.TenantID != "" {
		t.Fatal("invalid platform profile scope")
	}
	call("PATCH", "auth/me", tenant.AccessToken, map[string]string{"name": "Arun Updated", "email": "changed@example.com"}, 400)
	updated := profile(call("PATCH", "auth/me", tenant.AccessToken, map[string]string{"name": "Arun Updated"}, 200))
	if updated.Scope != "tenant" || updated.TenantID == "" || updated.Email != email || updated.ID != self.ID {
		t.Fatal("invalid tenant profile or identity change")
	}
	if current := profile(call("GET", "auth/me", platform.AccessToken, nil, 200)); current.Name != "Arun Updated" {
		t.Fatal("name was not shared across scopes")
	}
	call("PUT", "auth/me/password", tenant.AccessToken, map[string]string{"current_password": "wrong", "new_password": replacement}, 401)
	call("GET", "auth/me", tenant.AccessToken, nil, 200)

	results := make(chan int, 2)
	for _, token := range []string{tenant.AccessToken, platform.AccessToken} {
		go func(token string) {
			results <- send("PUT", "auth/me/password", token, map[string]string{"current_password": password, "new_password": replacement}).Code
		}(token)
	}
	outcomes := map[int]int{}
	for range 2 {
		outcomes[<-results]++
	}
	if outcomes[204] != 1 || outcomes[401] != 1 {
		t.Fatalf("unexpected concurrent password changes: %v", outcomes)
	}
	for _, pair := range []auth.LoginResult{tenant, platform} {
		call("GET", "auth/me", pair.AccessToken, nil, 401)
		call("POST", "auth/refresh", "", map[string]string{"refresh_token": pair.RefreshToken}, 401)
	}
	call("POST", "auth/platform/login", "", map[string]string{"email": email, "password": password}, 401)
	fresh := login(email, replacement, "").AccessToken
	ordinary := login(email, replacement, "narmada-services").AccessToken
	call("GET", "tenant/audit-logs", ordinary, nil, 403)
	call("GET", "tenant/audit-logs", fresh, nil, 401)
	call("GET", "platform/audit-logs", admin, nil, 401)
	call("GET", "platform/audit-logs?from=nope", fresh, nil, 400)

	query := url.Values{"actor_user_id": {self.ID}, "action": {"user:profile_updated"}, "target_type": {"user"},
		"target_id": {self.ID}, "from": {time.Now().Add(-time.Hour).Format(time.RFC3339)},
		"to": {time.Now().Add(time.Hour).Format(time.RFC3339)}, "limit": {"1"}}
	readPage := func(path, token string) audit.Page {
		t.Helper()
		raw := call("GET", path, token, nil, 200)
		var page audit.Page
		if err := json.Unmarshal(raw, &page); err != nil || strings.Contains(string(raw), replacement) || strings.Contains(string(raw), password) {
			t.Fatal("invalid audit response or credentials disclosed")
		}
		return page
	}
	visible := readPage("tenant/audit-logs?"+query.Encode(), admin)
	if visible.Total != 1 || len(visible.Items) != 1 || visible.Items[0].Scope != "tenant" ||
		visible.Items[0].TenantID == nil || *visible.Items[0].TenantID != updated.TenantID {
		t.Fatalf("unexpected tenant audit results: %+v", visible)
	}
	if other := readPage("tenant/audit-logs?"+query.Encode(), sahyadriAdmin); other.Total != 0 {
		t.Fatal("tenant audit leaked across tenants")
	}
	if global := readPage("platform/audit-logs?"+query.Encode(), fresh); global.Total != 0 {
		t.Fatal("tenant audit leaked to platform history")
	}
	query.Set("offset", "1")
	if empty := readPage("tenant/audit-logs?"+query.Encode(), admin); len(empty.Items) != 0 || empty.Total != 1 {
		t.Fatal("incorrect audit pagination")
	}
	global := readPage("platform/audit-logs?action=tenant%3Acreated", fresh)
	if global.Total < 1 || len(global.Items) < 1 || global.Items[0].Scope != "platform" || global.Items[0].TenantID != nil {
		t.Fatal("expected platform-only tenant creation events")
	}
	var changes int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM user_management.audit_logs
		WHERE actor_user_id=$1 AND action='user:password_changed' AND details='{}'::jsonb`, self.ID).Scan(&changes)
	if err != nil || changes != 1 {
		t.Fatalf("expected one password audit event without details, got %d: %v", changes, err)
	}
}
