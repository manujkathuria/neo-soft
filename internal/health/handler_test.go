package health_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/health"
)

type fakeDB struct {
	err   error
	calls int
}

func (f *fakeDB) PingContext(ctx context.Context) error {
	f.calls++
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("missing ping deadline")
	}
	return f.err
}

func TestHealthHandlers(t *testing.T) {
	dbFailure := errors.New("private database error")
	for _, tc := range []struct {
		name, path string
		dbError    error
		status     int
		calls      int
	}{
		{"liveness skips database", "/healthz", dbFailure, http.StatusOK, 0},
		{"readiness succeeds", "/readyz", nil, http.StatusOK, 1},
		{"readiness fails", "/readyz", dbFailure, http.StatusServiceUnavailable, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &fakeDB{err: tc.dbError}
			handler := health.NewHandler(db)
			router := echo.New()
			router.GET("/healthz", handler.Live)
			router.GET("/readyz", handler.Ready)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.path, nil))

			if response.Code != tc.status || db.calls != tc.calls {
				t.Fatalf("got HTTP %d and %d pings, want HTTP %d and %d pings", response.Code, db.calls, tc.status, tc.calls)
			}
			var body struct {
				Status string
				Error  struct {
					Code    string
					Message string
				}
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tc.status == http.StatusOK && body.Status != "ok" {
				t.Errorf("expected ok status, got %q", body.Status)
			}
			if tc.status == http.StatusServiceUnavailable && (body.Error.Code != "DATABASE_UNAVAILABLE" || body.Error.Message != "Database is unavailable.") {
				t.Error("expected a generic database-unavailable error")
			}
		})
	}
}
