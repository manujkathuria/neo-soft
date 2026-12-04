package migrations_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/auth"
	"github.com/manujkathuria/neo-soft/internal/tenants"
)

func checkPlatformTenants(t *testing.T, ctx context.Context, db *sql.DB, router *echo.Echo, password string) {
	t.Helper()
	call := func(method, path, token string, input any, want int) []byte {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(string(body))).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	login := func(scope, email, secret, code string) auth.LoginResult {
		t.Helper()
		input := map[string]string{"email": email, "password": secret}
		if code != "" {
			input["tenant_code"] = code
		}
		var tokens auth.LoginResult
		if err := json.Unmarshal(call("POST", "auth/"+scope+"/login", "", input, 200), &tokens); err != nil || tokens.AccessToken == "" {
			t.Fatal("expected a token response")
		}
		return tokens
	}
	readTenant := func(body []byte) tenants.Tenant {
		t.Helper()
		var tenant tenants.Tenant
		if err := json.Unmarshal(body, &tenant); err != nil || tenant.ID == "" {
			t.Fatal("expected a tenant response")
		}
		return tenant
	}
	const path = "platform/tenants"
	platform := login("platform", "platform.admin@example.com", password, "").AccessToken
	member := login("tenant", "rohan@example.com", password, "narmada-services").AccessToken
	call("GET", path, "", nil, 401)
	call("GET", path, member, nil, 401)

	const secret = "new-tenant-admin-password"
	input := tenants.CreateInput{Name: "Kaveri Networks", Code: "KAVERI-NET", Admin: tenants.AdminInput{
		Email: "meenakshi@example.com", Name: "Meenakshi Rao", Password: secret,
	}}
	created := readTenant(call("POST", path, platform, input, 201))
	if created.Code != "kaveri-net" || created.Status != "active" {
		t.Fatalf("unexpected provisioned tenant: %+v", created)
	}
	route := path + "/" + created.ID
	call("GET", route, platform, nil, 200)
	call("PATCH", route, platform, map[string]string{"name": "Kaveri Communications", "code": "kaveri-comms"}, 200)
	call("PATCH", route, platform, map[string]string{"code": "narmada-services"}, 409)
	call("GET", path+"/00000000-0000-4000-8000-ffffffffffff", platform, nil, 404)

	admin := login("tenant", "meenakshi@example.com", secret, "kaveri-comms")
	call("GET", "tenant/permissions", admin.AccessToken, nil, 200)
	call("PATCH", route, platform, map[string]string{"status": "suspended"}, 200)
	call("GET", "tenant/memberships", admin.AccessToken, nil, 401)
	call("POST", "auth/refresh", "", map[string]string{"refresh_token": admin.RefreshToken}, 401)
	var page tenants.Page
	err := json.Unmarshal(call("GET", path+"?code=kaveri-comms&status=suspended&limit=1", platform, nil, 200), &page)
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("unexpected tenant page: %+v, %v", page, err)
	}
	call("PATCH", route, platform, map[string]string{"status": "active"}, 200)
	call("POST", "auth/refresh", "", map[string]string{"refresh_token": admin.RefreshToken}, 401)
	login("tenant", "meenakshi@example.com", secret, "kaveri-comms")

	existing := tenants.CreateInput{Name: "Godavari Systems", Code: "godavari", Admin: tenants.AdminInput{Email: "priya@example.com"}}
	reused := readTenant(call("POST", path, platform, existing, 201))
	login("tenant", "priya@example.com", password, reused.Code)
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM user_management.tenant_memberships m JOIN user_management.users u ON u.id=m.user_id
		WHERE m.tenant_id=$1 AND u.email='priya@example.com'`, reused.ID).Scan(&page.Total); err != nil || page.Total != 1 {
		t.Fatal("existing identity was not reused")
	}
	call("POST", path, platform, existing, 409)
	call("PATCH", path+"/"+reused.ID, platform, map[string]string{"status": "suspended"}, 200)
	if _, err := db.ExecContext(ctx, "UPDATE user_management.tenant_memberships SET deleted_at=now() WHERE tenant_id=$1", reused.ID); err != nil {
		t.Fatal(err)
	}
	call("PATCH", path+"/"+reused.ID, platform, map[string]string{"status": "active"}, 409)

	// Fail late in provisioning to verify the tenant and its new user both roll back.
	_, err = db.ExecContext(ctx, `CREATE FUNCTION user_management.reject_test_tenant_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.action='tenant:created' AND NEW.details->>'code'='rollback-tenant' THEN
				RAISE EXCEPTION 'fixture rejects late audit insert';
			END IF;
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER reject_test_tenant_audit BEFORE INSERT ON user_management.audit_logs
		FOR EACH ROW EXECUTE FUNCTION user_management.reject_test_tenant_audit();`)
	if err != nil {
		t.Fatal(err)
	}
	rollback := tenants.CreateInput{Name: "Rollback", Code: "rollback-tenant", Admin: tenants.AdminInput{
		Email: "rollback@example.com", Name: "Rollback Admin", Password: secret,
	}}
	call("POST", path, platform, rollback, 500)
	var tenantExists, userExists bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM user_management.tenants WHERE code='rollback-tenant'),
		EXISTS (SELECT 1 FROM user_management.users WHERE email='rollback@example.com')`).Scan(&tenantExists, &userExists)
	if err != nil || tenantExists || userExists {
		t.Fatalf("provisioning did not roll back: %v", err)
	}

	var audits int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM user_management.audit_logs
		WHERE target_id=$1 AND target_type='tenant' AND scope='platform' AND tenant_id IS NULL`, created.ID).Scan(&audits)
	if err != nil || audits != 4 {
		t.Fatalf("expected four successful platform audit events, got %d: %v", audits, err)
	}
}
