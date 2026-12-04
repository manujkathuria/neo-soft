package httpapi

import (
	"github.com/labstack/echo/v5"

	"github.com/manujkathuria/neo-soft/internal/auth"
	"github.com/manujkathuria/neo-soft/internal/health"
)

func NewRouter(healthHandler health.Handler, authHandler auth.Handler) *echo.Echo {
	router := echo.New()
	router.GET("/healthz", healthHandler.Live)
	router.GET("/readyz", healthHandler.Ready)
	router.POST("/api/v1/auth/tenant/login", authHandler.TenantLogin)
	return router
}
