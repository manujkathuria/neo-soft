package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
)

type SessionHandler struct{ service *SessionService }

func NewSessionHandler(service *SessionService) SessionHandler {
	return SessionHandler{service: service}
}

func (h SessionHandler) Refresh(c *echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	var input struct {
		RefreshToken string `json:"refresh_token"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response(), c.Request().Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF || input.RefreshToken == "" {
		return loginError(c, http.StatusBadRequest, "INVALID_INPUT", "Provide refresh_token as JSON.")
	}
	result, err := h.service.Refresh(c.Request().Context(), input.RefreshToken)
	if err != nil {
		return sessionError(c, err)
	}
	return c.JSON(http.StatusOK, result)
}

func (h SessionHandler) Logout(c *echo.Context, claims Claims) error {
	if err := h.service.Logout(c.Request().Context(), claims); err != nil {
		return sessionError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// RequireTenantSession supplies verified claims after checking live session state.
func (h SessionHandler) RequireTenantSession(next func(*echo.Context, Claims) error) echo.HandlerFunc {
	return h.requireScope("tenant", next)
}

func (h SessionHandler) RequirePlatformSession(next func(*echo.Context, Claims) error) echo.HandlerFunc {
	return h.requireScope("platform", next)
}

func (h SessionHandler) RequireSession(next func(*echo.Context, Claims) error) echo.HandlerFunc {
	return h.requireScope("", next)
}

func (h SessionHandler) requireScope(scope string, next func(*echo.Context, Claims) error) echo.HandlerFunc {
	return func(c *echo.Context) error {
		scheme, raw, ok := strings.Cut(c.Request().Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || raw == "" {
			return sessionError(c, ErrInvalidCredentials)
		}
		claims, err := h.service.Authenticate(c.Request().Context(), raw)
		if err != nil {
			return sessionError(c, err)
		}
		if scope != "" && claims.Scope != scope {
			return sessionError(c, ErrInvalidCredentials)
		}
		return next(c, claims)
	}
}

func sessionError(c *echo.Context, err error) error {
	if errors.Is(err, ErrInvalidCredentials) {
		return loginError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Invalid credentials.")
	}
	return loginError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to complete session operation.")
}
