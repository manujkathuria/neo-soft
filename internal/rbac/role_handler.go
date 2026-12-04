package rbac

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/auth"
)

type RoleHandler struct{ service *RoleService }

func NewRoleHandler(service *RoleService) RoleHandler { return RoleHandler{service: service} }

func (h RoleHandler) ListRoles(c *echo.Context, claims auth.Claims) error {
	q, err := rolePage(c)
	if err != nil {
		return roleError(c, 400, "INVALID_INPUT", err.Error())
	}
	q.Name = strings.TrimSpace(c.QueryParam("name"))
	if len(q.Name) > 200 || strings.ContainsRune(q.Name, 0) {
		return roleError(c, 400, "INVALID_INPUT", "Invalid role name filter.")
	}
	p, err := h.service.ListRoles(c.Request().Context(), roleActor(claims), q)
	return roleResponse(c, 200, p, err)
}

func (h RoleHandler) ListCatalog(c *echo.Context, claims auth.Claims) error {
	q, err := rolePage(c)
	if err != nil {
		return roleError(c, 400, "INVALID_INPUT", err.Error())
	}
	p, err := h.service.ListCatalog(c.Request().Context(), roleActor(claims), q)
	return roleResponse(c, 200, p, err)
}

func (h RoleHandler) GetRole(c *echo.Context, claims auth.Claims) error {
	id, ok := normalizedUUID(c.Param("id"))
	if !ok {
		return invalidRoleID(c)
	}
	role, err := h.service.GetRole(c.Request().Context(), roleActor(claims), id)
	return roleResponse(c, 200, role, err)
}

func (h RoleHandler) CreateRole(c *echo.Context, claims auth.Claims) error {
	name, ok := readRoleName(c)
	if !ok {
		return roleError(c, 400, "INVALID_INPUT", "Provide a valid role name.")
	}
	role, err := h.service.CreateRole(c.Request().Context(), roleActor(claims), name)
	return roleResponse(c, 201, role, err)
}

func (h RoleHandler) RenameRole(c *echo.Context, claims auth.Claims) error {
	id, ok := normalizedUUID(c.Param("id"))
	if !ok {
		return invalidRoleID(c)
	}
	name, ok := readRoleName(c)
	if !ok {
		return roleError(c, 400, "INVALID_INPUT", "Provide a valid role name.")
	}
	role, err := h.service.RenameRole(c.Request().Context(), roleActor(claims), id, name)
	return roleResponse(c, 200, role, err)
}

func (h RoleHandler) DeleteRole(c *echo.Context, claims auth.Claims) error {
	id, ok := normalizedUUID(c.Param("id"))
	if !ok {
		return invalidRoleID(c)
	}
	return roleResponse(c, 204, nil, h.service.DeleteRole(c.Request().Context(), roleActor(claims), id))
}

func (h RoleHandler) ReplacePermissions(c *echo.Context, claims auth.Claims) error {
	id, ok := normalizedUUID(c.Param("id"))
	if !ok {
		return invalidRoleID(c)
	}
	var input struct {
		IDs []string `json:"permission_ids"`
	}
	if !decodeRoleInput(c, &input) || !normalizeIDs(input.IDs) {
		return roleError(c, 400, "INVALID_INPUT", "Provide permission_ids as an array of unique UUIDs.")
	}
	return roleResponse(c, 204, nil, h.service.ReplacePermissions(c.Request().Context(), roleActor(claims), id, input.IDs))
}

func (h RoleHandler) ReplaceAssignments(c *echo.Context, claims auth.Claims) error {
	id, ok := normalizedUUID(c.Param("id"))
	if !ok {
		return invalidRoleID(c)
	}
	var input struct {
		IDs []string `json:"role_ids"`
	}
	if !decodeRoleInput(c, &input) || !normalizeIDs(input.IDs) {
		return roleError(c, 400, "INVALID_INPUT", "Provide role_ids as an array of unique UUIDs.")
	}
	return roleResponse(c, 204, nil, h.service.ReplaceAssignments(c.Request().Context(), roleActor(claims), id, input.IDs))
}

func roleActor(claims auth.Claims) Actor {
	return Actor{TenantID: claims.TenantID, UserID: claims.Subject}
}

func normalizedUUID(value string) (string, bool) {
	var id pgtype.UUID
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' || id.Scan(value) != nil {
		return "", false
	}
	return strings.ToLower(value), true
}

func normalizeIDs(ids []string) bool {
	if ids == nil {
		return false
	}
	seen := make(map[string]struct{}, len(ids))
	for i, value := range ids {
		id, ok := normalizedUUID(value)
		if !ok {
			return false
		}
		if _, exists := seen[id]; exists {
			return false
		}
		seen[id] = struct{}{}
		ids[i] = id
	}
	return true
}

func readRoleName(c *echo.Context) (string, bool) {
	var input struct {
		Name string `json:"name"`
	}
	if !decodeRoleInput(c, &input) {
		return "", false
	}
	name := strings.TrimSpace(input.Name)
	return name, name != "" && len(name) <= 200 && !strings.ContainsRune(name, 0)
}

func decodeRoleInput(c *echo.Context, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response(), c.Request().Body, 32<<10))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && decoder.Decode(new(any)) == io.EOF
}

func rolePage(c *echo.Context) (ListQuery, error) {
	query := c.Request().URL.Query()
	q := ListQuery{Limit: 20}
	var err error
	if query.Has("limit") {
		q.Limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || q.Limit < 1 || q.Limit > 100 {
			return q, errors.New("Limit must be between 1 and 100.")
		}
	}
	if query.Has("offset") {
		q.Offset, err = strconv.Atoi(query.Get("offset"))
		if err != nil || q.Offset < 0 {
			return q, errors.New("Offset must be a nonnegative integer.")
		}
	}
	return q, nil
}

func invalidRoleID(c *echo.Context) error {
	return roleError(c, 400, "INVALID_INPUT", "Resource ID must be a UUID.")
}

func roleResponse(c *echo.Context, status int, result any, err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return roleError(c, 404, "NOT_FOUND", "Resource not found.")
	case errors.Is(err, ErrForbidden):
		return roleError(c, 403, "FORBIDDEN", "Permission denied.")
	case errors.Is(err, ErrRoleNameExists):
		return roleError(c, 409, "ROLE_NAME_EXISTS", "Role name already exists.")
	case errors.Is(err, ErrRoleAssigned):
		return roleError(c, 409, "ROLE_ASSIGNED", "Role is assigned to a member.")
	case errors.Is(err, ErrAdminBaseline):
		return roleError(c, 409, "ADMIN_BASELINE", "Required administrator permissions must be retained.")
	case errors.Is(err, ErrLastAdmin):
		return roleError(c, 409, "LAST_ADMIN", "Cannot remove the last tenant administrator.")
	case err != nil:
		return roleError(c, 500, "INTERNAL_ERROR", "Unable to complete role operation.")
	case status == http.StatusNoContent:
		return c.NoContent(status)
	default:
		return c.JSON(status, result)
	}
}

func roleError(c *echo.Context, status int, code, message string) error {
	return c.JSON(status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
