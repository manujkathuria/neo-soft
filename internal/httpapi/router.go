package httpapi

import (
	"github.com/labstack/echo/v5"

	"github.com/manujkathuria/neo-soft/internal/health"
)

func NewRouter(healthHandler health.Handler) *echo.Echo {
	router := echo.New()
	router.GET("/healthz", healthHandler.Live)
	router.GET("/readyz", healthHandler.Ready)
	return router
}
