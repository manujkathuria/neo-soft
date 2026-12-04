package httpapi

import (
	"github.com/labstack/echo/v5"

	"github.com/manujkathuria/neo-soft/internal/auth"
	"github.com/manujkathuria/neo-soft/internal/health"
	"github.com/manujkathuria/neo-soft/internal/memberships"
)

func NewRouter(healthHandler health.Handler, authHandler auth.Handler, sessions auth.SessionHandler, members memberships.Handler) *echo.Echo {
	router := echo.New()
	router.GET("/healthz", healthHandler.Live)
	router.GET("/readyz", healthHandler.Ready)
	router.POST("/api/v1/auth/tenant/login", authHandler.TenantLogin)
	router.POST("/api/v1/auth/refresh", sessions.Refresh)
	router.POST("/api/v1/auth/logout", sessions.RequireTenantSession(sessions.Logout))
	router.GET("/api/v1/tenant/memberships", sessions.RequireTenantSession(members.List))
	router.GET("/api/v1/tenant/memberships/:id", sessions.RequireTenantSession(members.Get))
	router.POST("/api/v1/tenant/users", sessions.RequireTenantSession(members.CreateUser))
	router.POST("/api/v1/tenant/memberships", sessions.RequireTenantSession(members.AddExisting))
	router.DELETE("/api/v1/tenant/memberships/:id", sessions.RequireTenantSession(members.Delete))
	return router
}
