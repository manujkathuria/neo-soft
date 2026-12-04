package auth

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
)

type ProfileHandler struct{ service *ProfileService }

func NewProfileHandler(service *ProfileService) ProfileHandler {
	return ProfileHandler{service: service}
}

func (h ProfileHandler) Get(c *echo.Context, claims Claims) error {
	result, err := h.service.Get(c.Request().Context(), claims)
	return profileResponse(c, result, err)
}

func (h ProfileHandler) Update(c *echo.Context, claims Claims) error {
	var input struct {
		Name string `json:"name"`
	}
	if !decodeLogin(c, &input) {
		return loginError(c, 400, "INVALID_INPUT", "Provide name as JSON.")
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 200 || strings.ContainsRune(input.Name, 0) {
		return loginError(c, 400, "INVALID_INPUT", "Provide a valid name.")
	}
	result, err := h.service.Update(c.Request().Context(), claims, input.Name)
	return profileResponse(c, result, err)
}

func (h ProfileHandler) ChangePassword(c *echo.Context, claims Claims) error {
	var input struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !decodeLogin(c, &input) || input.Current == "" || len(input.Current) > 72 || len(input.New) < 12 || len(input.New) > 72 || input.Current == input.New {
		return loginError(c, 400, "INVALID_INPUT", "Provide the current password and a different new password of 12–72 bytes.")
	}
	err := h.service.ChangePassword(c.Request().Context(), claims, input.Current, input.New)
	if errors.Is(err, ErrPasswordMismatch) || errors.Is(err, ErrInvalidCredentials) {
		return sessionError(c, ErrInvalidCredentials)
	}
	if err != nil {
		return loginError(c, 500, "INTERNAL_ERROR", "Unable to change password.")
	}
	return c.NoContent(http.StatusNoContent)
}

func profileResponse(c *echo.Context, result Profile, err error) error {
	if errors.Is(err, ErrInvalidCredentials) {
		return sessionError(c, err)
	}
	if err != nil {
		return loginError(c, 500, "INTERNAL_ERROR", "Unable to complete profile operation.")
	}
	return c.JSON(http.StatusOK, result)
}
