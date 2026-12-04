package health

import (
	"context"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"
)

type DatabasePinger interface {
	PingContext(context.Context) error
}

type Handler struct {
	db DatabasePinger
}

func NewHandler(db DatabasePinger) Handler {
	return Handler{db: db}
}

func (h Handler) Live(c *echo.Context) error {
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}

func (h Handler) Ready(c *echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), time.Second)
	defer cancel()
	if err := h.db.PingContext(ctx); err != nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "DATABASE_UNAVAILABLE", "message": "Database is unavailable."},
		})
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}
