package httpapi

import (
	"net/http"

	"github.com/labstack/echo/v5"
)

// RegisterDocs serves the packaged Swagger assets on the API origin.
func RegisterDocs(router *echo.Echo, dir string) {
	router.GET("/docs", func(c *echo.Context) error {
		return c.Redirect(http.StatusMovedPermanently, "/docs/")
	})
	router.Static("/docs/", dir)
}
