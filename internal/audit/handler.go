package audit

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/auth"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) Handler { return Handler{service: service} }

func (h Handler) List(c *echo.Context, claims auth.Claims) error {
	query, err := url.ParseQuery(c.Request().URL.RawQuery)
	if err != nil {
		return auditError(c, 400, "INVALID_INPUT", "Invalid query parameters.")
	}
	filter, err := parseFilter(query)
	if err != nil {
		return auditError(c, 400, "INVALID_INPUT", err.Error())
	}
	page, err := h.service.List(c.Request().Context(), claims, filter)
	if errors.Is(err, ErrForbidden) {
		return auditError(c, 403, "FORBIDDEN", "Permission denied.")
	}
	if err != nil {
		return auditError(c, 500, "INTERNAL_ERROR", "Unable to load audit logs.")
	}
	return c.JSON(200, page)
}

func parseFilter(q url.Values) (Filter, error) {
	f := Filter{ActorID: q.Get("actor_user_id"), Action: q.Get("action"), TargetType: q.Get("target_type"), TargetID: q.Get("target_id"), Limit: 20}
	var err error
	if q.Has("limit") {
		f.Limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || f.Limit < 1 || f.Limit > 100 {
			return f, errors.New("Limit must be between 1 and 100.")
		}
	}
	if q.Has("offset") {
		f.Offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || f.Offset < 0 {
			return f, errors.New("Offset must be a nonnegative integer.")
		}
	}
	for _, field := range []string{"actor_user_id", "target_id"} {
		if q.Has(field) && !validID(q.Get(field)) {
			return f, fmt.Errorf("%s must be a UUID.", field)
		}
	}
	for _, field := range []string{"action", "target_type"} {
		value := q.Get(field)
		if q.Has(field) && (value == "" || len(value) > 200 || strings.ContainsRune(value, 0)) {
			return f, fmt.Errorf("Invalid %s filter.", field)
		}
	}
	for _, bound := range []struct {
		key    string
		target **time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if !q.Has(bound.key) {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, q.Get(bound.key))
		if err != nil {
			return f, fmt.Errorf("%s must be an RFC 3339 timestamp.", bound.key)
		}
		*bound.target = &parsed
	}
	if f.From != nil && f.To != nil && !f.From.Before(*f.To) {
		return f, errors.New("From must be before to.")
	}
	return f, nil
}

func validID(s string) bool {
	var id pgtype.UUID
	return len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' && id.Scan(s) == nil
}

func auditError(c *echo.Context, status int, code, message string) error {
	return c.JSON(status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
