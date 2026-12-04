package httpapi

import (
	"net/http"

	"github.com/labstack/echo/v5"
)

func NewRouter() *echo.Echo {
	router := echo.New()
	router.GET("/healthz", health)
	return router
}

func health(c *echo.Context) error {
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}
