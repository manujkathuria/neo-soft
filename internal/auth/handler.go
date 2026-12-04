package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) Handler { return Handler{service: service} }

func (h Handler) TenantLogin(c *echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	var input LoginInput
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response(), c.Request().Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		return loginError(c, http.StatusBadRequest, "INVALID_INPUT", "Provide email, password, and tenant_code as JSON.")
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	input.TenantCode = strings.ToLower(strings.TrimSpace(input.TenantCode))
	if input.Email == "" || len(input.Email) > 254 || len(input.Password) > 72 ||
		strings.ContainsRune(input.Email, 0) || strings.ContainsRune(input.TenantCode, 0) {
		return loginError(c, http.StatusBadRequest, "INVALID_INPUT", "Provide valid login fields.")
	}
	result, err := h.service.Login(c.Request().Context(), input)
	if errors.Is(err, ErrInvalidCredentials) {
		return loginError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Invalid credentials.")
	}
	if err != nil {
		return loginError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to sign in.")
	}
	return c.JSON(http.StatusOK, result)
}

func loginError(c *echo.Context, status int, code, message string) error {
	return c.JSON(status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
