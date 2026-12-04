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
	"github.com/manujkathuria/neo-soft/internal/memberships"
	"golang.org/x/crypto/bcrypt"
)

func checkMemberManagement(t *testing.T, ctx context.Context, db *sql.DB, router *echo.Echo, password string) {
	t.Helper()
	const members = "/api/v1/tenant/memberships"
	const users = "/api/v1/tenant/users"
	request := func(method, path, token, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: expected %d, got %d: %s", method, path, want, rec.Code, rec.Body.String())
		}
		return rec
	}
	login := func(email, code, secret string) string {
		t.Helper()
		body, err := json.Marshal(map[string]string{"email": email, "tenant_code": code, "password": secret})
		if err != nil {
			t.Fatal(err)
		}
		rec := request("POST", "/api/v1/auth/tenant/login", "", string(body), 200)
		var result auth.LoginResult
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.AccessToken == "" {
			t.Fatal("expected a valid token response")
		}
		return result.AccessToken
	}
	read := func(rec *httptest.ResponseRecorder) memberships.Member {
		t.Helper()
		var member memberships.Member
		if err := json.Unmarshal(rec.Body.Bytes(), &member); err != nil || member.ID == "" {
			t.Fatal("expected a valid membership response")
		}
		return member
	}

	sahyadri := login("priya@example.com", "sahyadri-tech", password)
	narmada := login("rohan@example.com", "narmada-services", password)
	viewer := login("priya@example.com", "narmada-services", password)
	userBody := `{"name":" Ananya Rao ","email":"ANANYA@example.com","password":"another-test-password"}`
	request("POST", users, viewer, userBody, 403)
	created := read(request("POST", users, sahyadri, userBody, 201))
	if created.Email != "ananya@example.com" || created.Name != "Ananya Rao" {
		t.Fatalf("unexpected normalized profile: %+v", created)
	}
	request("POST", users, narmada, userBody, 409)
	request("GET", members+"/"+created.ID, sahyadri, "", 200)
	request("GET", members+"/"+created.ID, narmada, "", 404)
	request("DELETE", members+"/"+created.ID, narmada, "", 404)

	existing := `{"email":"ananya@example.com"}`
	added := read(request("POST", members, narmada, existing, 201))
	if added.UserID != created.UserID || added.ID == created.ID {
		t.Fatal("expected distinct memberships linked to the same user")
	}
	request("POST", members, narmada, existing, 409)
	request("POST", members, narmada, `{"email":"unknown@example.com"}`, 404)
	var hash string
	if err := db.QueryRowContext(ctx, "SELECT password_hash FROM user_management.users WHERE id=$1", created.UserID).Scan(&hash); err != nil ||
		bcrypt.CompareHashAndPassword([]byte(hash), []byte("another-test-password")) != nil {
		t.Fatal("original password hash was not preserved")
	}

	var priyaID string
	if err := db.QueryRowContext(ctx, `SELECT m.id FROM user_management.tenant_memberships m
		JOIN user_management.users u ON u.id=m.user_id JOIN user_management.tenants t ON t.id=m.tenant_id
		WHERE u.email='priya@example.com' AND t.code='sahyadri-tech'`).Scan(&priyaID); err != nil {
		t.Fatal(err)
	}
	request("DELETE", members+"/"+priyaID, sahyadri, "", 409)
	request("GET", members+"/"+priyaID, sahyadri, "", 200)

	ananya := login("ananya@example.com", "sahyadri-tech", "another-test-password")
	request("DELETE", members+"/"+created.ID, sahyadri, "", 204)
	request("GET", members+"/"+created.ID, sahyadri, "", 404)
	request("POST", "/api/v1/auth/logout", ananya, "", 401)
	request("GET", members+"/"+added.ID, narmada, "", 200)

	var viewerID string
	if err := db.QueryRowContext(ctx, `SELECT m.id FROM user_management.tenant_memberships m
		JOIN user_management.users u ON u.id=m.user_id JOIN user_management.tenants t ON t.id=m.tenant_id
		WHERE u.email='priya@example.com' AND t.code='narmada-services'`).Scan(&viewerID); err != nil {
		t.Fatal(err)
	}
	request("DELETE", members+"/"+viewerID, narmada, "", 204)
	var assignments, auditCount int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM user_management.membership_roles WHERE membership_id=$1),
		(SELECT count(*) FROM user_management.audit_logs WHERE action IN ('user:created','membership:added','membership:deleted'))`,
		viewerID).Scan(&assignments, &auditCount); err != nil || assignments != 0 || auditCount != 4 {
		t.Fatalf("expected no assignments and four audit events, got %d and %d: %v", assignments, auditCount, err)
	}
}
