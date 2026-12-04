package memberships

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/auth"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) Handler { return Handler{service: service} }

func (h Handler) List(c *echo.Context, claims auth.Claims) error {
	query := c.Request().URL.Query()
	filter := Filter{Limit: 20, Email: strings.ToLower(strings.TrimSpace(query.Get("email"))), RoleID: query.Get("role_id")}
	var err error
	if query.Has("limit") {
		filter.Limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || filter.Limit < 1 || filter.Limit > 100 {
			return respondError(c, 400, "INVALID_INPUT", "Limit must be between 1 and 100.")
		}
	}
	if query.Has("offset") {
		filter.Offset, err = strconv.Atoi(query.Get("offset"))
		if err != nil || filter.Offset < 0 {
			return respondError(c, 400, "INVALID_INPUT", "Offset must be a nonnegative integer.")
		}
	}
	if query.Has("email") && (filter.Email == "" || len(filter.Email) > 254 || strings.ContainsRune(filter.Email, 0)) {
		return respondError(c, 400, "INVALID_INPUT", "Email filter is invalid.")
	}
	if query.Has("role_id") {
		var id pgtype.UUID
		if len(filter.RoleID) != 36 || id.Scan(filter.RoleID) != nil {
			return respondError(c, 400, "INVALID_INPUT", "Role ID must be a UUID.")
		}
	}
	page, err := h.service.List(c.Request().Context(), claims.TenantID, claims.Subject, filter)
	switch {
	case errors.Is(err, ErrForbidden):
		return respondError(c, 403, "FORBIDDEN", "Permission denied.")
	case errors.Is(err, ErrRoleNotFound):
		return respondError(c, 404, "ROLE_NOT_FOUND", "Role not found.")
	case err != nil:
		return respondError(c, 500, "INTERNAL_ERROR", "Unable to list members.")
	default:
		return c.JSON(http.StatusOK, page)
	}
}

func respondError(c *echo.Context, status int, code, message string) error {
	return c.JSON(status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
