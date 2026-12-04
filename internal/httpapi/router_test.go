package httpapi_test

import (
	"database/sql"

	_ "github.com/jackc/pgx/v5/stdlib"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/manujkathuria/neo-soft/internal/audit"
	"github.com/manujkathuria/neo-soft/internal/auth"
	"github.com/manujkathuria/neo-soft/internal/health"
	"github.com/manujkathuria/neo-soft/internal/httpapi"
	"github.com/manujkathuria/neo-soft/internal/memberships"
	"github.com/manujkathuria/neo-soft/internal/rbac"
	"github.com/manujkathuria/neo-soft/internal/tenants"
)

func TestHealthRouteRegistration(t *testing.T) {
	// A closed pool makes readiness deterministic without a database connection.
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	router := httpapi.NewRouter(health.NewHandler(db), auth.Handler{}, auth.SessionHandler{}, memberships.Handler{}, rbac.RoleHandler{}, tenants.Handler{}, auth.ProfileHandler{}, audit.Handler{})
	for path, want := range map[string]int{"/healthz": http.StatusOK, "/readyz": http.StatusServiceUnavailable} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != want {
			t.Errorf("GET %s returned %d, want %d", path, response.Code, want)
		}
	}
}
