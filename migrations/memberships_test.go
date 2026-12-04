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
	"github.com/manujkathuria/neo-soft/internal/memberships"
)

func checkMembershipListing(t *testing.T, ctx context.Context, db *sql.DB, router *echo.Echo, password string) {
	t.Helper()
	_, err := db.ExecContext(ctx, `UPDATE user_management.tenants SET status='active' WHERE code='sahyadri-tech';
		UPDATE user_management.tenant_memberships SET deleted_at=NULL WHERE deleted_at IS NOT NULL;`)
	if err != nil {
		t.Fatal(err)
	}

	login := func(code string) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/tenant/login",
			strings.NewReader(`{"email":"priya@example.com","password":"`+password+`","tenant_code":"`+code+`"}`)).WithContext(ctx)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		var tokens auth.LoginResult
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &tokens) != nil || tokens.AccessToken == "" {
			t.Fatalf("login for %s returned %d", code, response.Code)
		}
		return tokens.AccessToken
	}
	get := func(token, query string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/tenant/memberships"+query, nil).WithContext(ctx)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	expect := func(response *httptest.ResponseRecorder, status int) {
		t.Helper()
		if response.Code != status {
			t.Fatalf("expected %d, got %d: %s", status, response.Code, response.Body.String())
		}
	}
	expect(get("", ""), 401)
	sahyadri := login("sahyadri-tech")
	narmada := login("narmada-services")
	response := get(sahyadri, "")
	expect(response, 200)
	var page memberships.Page
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || page.Total != 1 ||
		len(page.Items) != 1 || page.Items[0].Email != "priya@example.com" {
		t.Fatalf("Sahyadri list returned unexpected data: %+v (%v)", page, err)
	}

	var roleID string
	err = db.QueryRowContext(ctx, `SELECT r.id FROM user_management.roles r
		JOIN user_management.tenants t ON t.id=r.tenant_id
		WHERE t.code='narmada-services' AND r.name='Admin'`).Scan(&roleID)
	if err != nil {
		t.Fatal(err)
	}
	expect(get(sahyadri, "?role_id="+roleID), 404)
	response = get(narmada, "?role_id="+roleID+"&email=ROHAN%40EXAMPLE.COM&limit=1&offset=1")
	expect(response, 200)
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || page.Total != 1 ||
		len(page.Items) != 0 || page.Offset != 1 || page.Limit != 1 {
		t.Fatalf("filtered page returned unexpected data: %+v (%v)", page, err)
	}
	expect(get(narmada, "?limit=101"), 400)

	// The allowed request above populated the Narmada Viewer permission cache.
	_, err = db.ExecContext(ctx, `BEGIN;
		DELETE FROM user_management.role_permissions rp USING user_management.roles r,
			user_management.tenants t, user_management.permissions p
		WHERE rp.role_id=r.id AND r.tenant_id=t.id AND rp.permission_id=p.id
		AND t.code='narmada-services' AND r.name='Viewer' AND p.code='user:read';
		UPDATE user_management.tenants SET permission_version=permission_version+1 WHERE code='narmada-services';
		COMMIT;`)
	if err != nil {
		t.Fatal(err)
	}
	expect(get(narmada, ""), 403)
	expect(get(sahyadri, ""), 200)
}
