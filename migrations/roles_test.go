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
	"github.com/manujkathuria/neo-soft/internal/rbac"
)

func checkRoleManagement(t *testing.T, ctx context.Context, db *sql.DB, router *echo.Echo, password string) {
	t.Helper()
	call := func(method, path, token, body string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body)).WithContext(ctx)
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
	login := func(email, tenant, secret string) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"email": email, "tenant_code": tenant, "password": secret})
		var result auth.LoginResult
		if err := json.Unmarshal(call("POST", "auth/tenant/login", "", string(body), 200), &result); err != nil || result.AccessToken == "" {
			t.Fatal("expected login token")
		}
		return result.AccessToken
	}
	admin := login("rohan@example.com", "narmada-services", password)
	foreign := login("priya@example.com", "sahyadri-tech", password)
	member := login("ananya@example.com", "narmada-services", "another-test-password")
	var role rbac.Role
	if err := json.Unmarshal(call("POST", "tenant/roles", admin, `{"name":"Member reader"}`, 201), &role); err != nil || role.ID == "" || role.IsAdmin {
		t.Fatal("expected custom role")
	}
	path := "tenant/roles/" + role.ID
	call("POST", "tenant/roles", admin, `{"name":"member READER"}`, 409)
	call("GET", path, foreign, "", 404)
	call("PATCH", path, admin, `{"name":"Directory reader"}`, 200)
	var page rbac.Page[rbac.Role]
	if err := json.Unmarshal(call("GET", "tenant/roles?name=DIRECTORY%20READER&limit=1", admin, "", 200), &page); err != nil ||
		page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != role.ID {
		t.Fatalf("unexpected filtered page: %+v", page)
	}
	var catalog rbac.Page[rbac.Permission]
	if err := json.Unmarshal(call("GET", "tenant/permissions", admin, "", 200), &catalog); err != nil || catalog.Total != 11 {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}
	var readID string
	for _, p := range catalog.Items {
		if p.Code == "user:read" {
			readID = p.ID
		}
	}
	if readID == "" {
		t.Fatal("catalog missing user:read")
	}

	var memberID, adminID, adminRoleID, foreignRoleID string
	err := db.QueryRowContext(ctx, `SELECT
		(SELECT m.id FROM user_management.tenant_memberships m JOIN user_management.users u ON u.id=m.user_id
		 JOIN user_management.tenants t ON t.id=m.tenant_id WHERE u.email='ananya@example.com' AND t.code='narmada-services'),
		(SELECT m.id FROM user_management.tenant_memberships m JOIN user_management.users u ON u.id=m.user_id
		 JOIN user_management.tenants t ON t.id=m.tenant_id WHERE u.email='rohan@example.com' AND t.code='narmada-services'),
		(SELECT r.id FROM user_management.roles r JOIN user_management.tenants t ON t.id=r.tenant_id WHERE r.is_admin AND t.code='narmada-services'),
		(SELECT r.id FROM user_management.roles r JOIN user_management.tenants t ON t.id=r.tenant_id WHERE r.is_admin AND t.code='sahyadri-tech')`).
		Scan(&memberID, &adminID, &adminRoleID, &foreignRoleID)
	if err != nil {
		t.Fatal(err)
	}

	assignment := "tenant/memberships/" + memberID + "/roles"
	call("PUT", assignment, admin, `{"role_ids":["`+foreignRoleID+`"]}`, 404)
	call("PUT", assignment, foreign, `{"role_ids":[]}`, 404)
	call("PUT", "tenant/memberships/"+adminID+"/roles", admin, `{"role_ids":[]}`, 409)
	call("PUT", "tenant/roles/"+adminRoleID+"/permissions", admin, `{"permission_ids":[]}`, 409)
	call("GET", "tenant/memberships", member, "", 403)

	call("PUT", path+"/permissions", admin, `{"permission_ids":["`+readID+`"]}`, 204)
	var detail rbac.RoleDetail
	if err := json.Unmarshal(call("GET", path, admin, "", 200), &detail); err != nil || len(detail.Permissions) != 1 || detail.Permissions[0].ID != readID {
		t.Fatalf("unexpected role details: %+v", detail)
	}
	call("PUT", assignment, admin, `{"role_ids":["`+role.ID+`"]}`, 204)
	call("GET", "tenant/memberships", member, "", 200)
	call("DELETE", path, admin, "", 409)
	call("PUT", path+"/permissions", admin, `{"permission_ids":[]}`, 204)
	call("GET", "tenant/memberships", member, "", 403)
	call("PUT", assignment, admin, `{"role_ids":[]}`, 204)
	call("DELETE", path, admin, "", 204)
	call("GET", path, admin, "", 404)

	var auditCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM user_management.audit_logs
		WHERE (target_id=$1 AND action IN ('role:created','role:renamed','role:permissions_replaced','role:deleted'))
		OR (target_id=$2 AND action='membership:roles_replaced')`, role.ID, memberID).Scan(&auditCount); err != nil || auditCount != 7 {
		t.Fatalf("expected seven successful mutation events, got %d: %v", auditCount, err)
	}
}
