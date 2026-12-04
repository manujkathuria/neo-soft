package tenants

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/auth"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) Handler { return Handler{service: service} }

var codePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (h Handler) Create(c *echo.Context, claims auth.Claims) error {
	var input CreateInput
	if !decode(c, &input) {
		return invalid(c, "Provide name, code, and admin as JSON.")
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Code = normalize(input.Code)
	input.Admin.Email = normalize(input.Admin.Email)
	input.Admin.Name = strings.TrimSpace(input.Admin.Name)
	address, err := mail.ParseAddress(input.Admin.Email)
	if !validName(input.Name) || !validCode(input.Code) ||
		len(input.Admin.Email) > 254 || err != nil || address.Address != input.Admin.Email ||
		(input.Admin.Name != "" && !validName(input.Admin.Name)) ||
		(input.Admin.Password != "" && (len(input.Admin.Password) < 12 || len(input.Admin.Password) > 72)) {
		return invalid(c, "Provide a valid tenant name, code, admin email, and optional initial admin details.")
	}
	result, err := h.service.Create(c.Request().Context(), claims.Subject, input)
	return respond(c, http.StatusCreated, result, err)
}

func (h Handler) Get(c *echo.Context, _ auth.Claims) error {
	id := c.Param("id")
	if !validID(id) {
		return invalid(c, "Tenant ID must be a UUID.")
	}
	result, err := h.service.Get(c.Request().Context(), id)
	return respond(c, http.StatusOK, result, err)
}

func (h Handler) Update(c *echo.Context, claims auth.Claims) error {
	id := c.Param("id")
	if !validID(id) {
		return invalid(c, "Tenant ID must be a UUID.")
	}
	var input UpdateInput
	if !decode(c, &input) || input.Name == nil && input.Code == nil && input.Status == nil {
		return invalid(c, "Provide at least one of name, code, or status.")
	}
	if input.Name != nil {
		*input.Name = strings.TrimSpace(*input.Name)
		if !validName(*input.Name) {
			return invalid(c, "Invalid tenant name.")
		}
	}
	if input.Code != nil {
		*input.Code = normalize(*input.Code)
		if !validCode(*input.Code) {
			return invalid(c, "Invalid tenant code.")
		}
	}
	if input.Status != nil && !validStatus(*input.Status) {
		return invalid(c, "Status must be active or suspended.")
	}
	result, err := h.service.Update(c.Request().Context(), claims.Subject, id, input)
	return respond(c, http.StatusOK, result, err)
}

func (h Handler) List(c *echo.Context, _ auth.Claims) error {
	query := c.Request().URL.Query()
	filter := Filter{Code: normalize(query.Get("code")), Status: query.Get("status"), Limit: 20}
	if query.Has("code") && !validCode(filter.Code) {
		return invalid(c, "Invalid tenant code filter.")
	}
	if query.Has("status") && !validStatus(filter.Status) {
		return invalid(c, "Invalid status filter.")
	}
	var err error
	if query.Has("limit") {
		filter.Limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || filter.Limit < 1 || filter.Limit > 100 {
			return invalid(c, "Limit must be between 1 and 100.")
		}
	}
	if query.Has("offset") {
		filter.Offset, err = strconv.Atoi(query.Get("offset"))
		if err != nil || filter.Offset < 0 {
			return invalid(c, "Offset must be a nonnegative integer.")
		}
	}
	result, err := h.service.List(c.Request().Context(), filter)
	return respond(c, http.StatusOK, result, err)
}

func normalize(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func validCode(s string) bool   { return len(s) <= 100 && codePattern.MatchString(s) }
func validName(s string) bool   { return s != "" && len(s) <= 200 && !strings.ContainsRune(s, 0) }
func validStatus(s string) bool { return s == "active" || s == "suspended" }
func validID(s string) bool {
	var id pgtype.UUID
	return len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' && id.Scan(s) == nil
}

func decode(c *echo.Context, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response(), c.Request().Body, 4096))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value) == nil && decoder.Decode(new(any)) == io.EOF
}

func respond(c *echo.Context, status int, result any, err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return failure(c, 404, "TENANT_NOT_FOUND", "Tenant not found.")
	case errors.Is(err, ErrCodeExists):
		return failure(c, 409, "TENANT_CODE_EXISTS", "Tenant code already exists.")
	case errors.Is(err, ErrAdminDetails):
		return invalid(c, "A name and initial password are required for a new administrator.")
	case errors.Is(err, ErrNoAdmin):
		return failure(c, 409, "NO_ACTIVE_ADMIN", "Tenant must have an active administrator before reactivation.")
	case err != nil:
		return failure(c, 500, "INTERNAL_ERROR", "Unable to complete tenant operation.")
	default:
		return c.JSON(status, result)
	}
}

func invalid(c *echo.Context, message string) error { return failure(c, 400, "INVALID_INPUT", message) }
func failure(c *echo.Context, status int, code, message string) error {
	return c.JSON(status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
