package memberships

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
	"github.com/manujkathuria/neo-soft/internal/auth"
)

func (h Handler) Get(c *echo.Context, claims auth.Claims) error {
	id := c.Param("id")
	if !validMemberID(id) {
		return respondError(c, 400, "INVALID_INPUT", "Membership ID must be a UUID.")
	}
	member, err := h.service.Get(c.Request().Context(), actorFor(claims), id)
	return memberResponse(c, http.StatusOK, member, err)
}

func (h Handler) CreateUser(c *echo.Context, claims auth.Claims) error {
	var input newUser
	if err := decodeMemberInput(c, &input); err != nil {
		return respondError(c, 400, "INVALID_INPUT", "Provide name, email, and password as JSON.")
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 200 || strings.ContainsRune(input.Name, 0) ||
		!validEmail(input.Email) || len(input.Password) < 12 || len(input.Password) > 72 {
		return respondError(c, 400, "INVALID_INPUT", "Provide a valid name, email, and password of 12–72 bytes.")
	}
	member, err := h.service.CreateUser(c.Request().Context(), actorFor(claims), input)
	return memberResponse(c, http.StatusCreated, member, err)
}

func (h Handler) AddExisting(c *echo.Context, claims auth.Claims) error {
	var input struct {
		Email string `json:"email"`
	}
	if err := decodeMemberInput(c, &input); err != nil {
		return respondError(c, 400, "INVALID_INPUT", "Provide email as JSON.")
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if !validEmail(input.Email) {
		return respondError(c, 400, "INVALID_INPUT", "Provide a valid email.")
	}
	member, err := h.service.AddExisting(c.Request().Context(), actorFor(claims), input.Email)
	return memberResponse(c, http.StatusCreated, member, err)
}

func (h Handler) Delete(c *echo.Context, claims auth.Claims) error {
	id := c.Param("id")
	if !validMemberID(id) {
		return respondError(c, 400, "INVALID_INPUT", "Membership ID must be a UUID.")
	}
	if err := h.service.Delete(c.Request().Context(), actorFor(claims), id); err != nil {
		return memberError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func actorFor(claims auth.Claims) actor {
	return actor{tenantID: claims.TenantID, userID: claims.Subject}
}

func validMemberID(value string) bool {
	var id pgtype.UUID
	return len(value) == 36 && value[8] == '-' && value[13] == '-' &&
		value[18] == '-' && value[23] == '-' && id.Scan(value) == nil
}

func validEmail(email string) bool {
	address, err := mail.ParseAddress(email)
	return len(email) <= 254 && err == nil && address.Address == email
}

func decodeMemberInput(c *echo.Context, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response(), c.Request().Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

func memberResponse(c *echo.Context, status int, member Member, err error) error {
	if err != nil {
		return memberError(c, err)
	}
	return c.JSON(status, member)
}

func memberError(c *echo.Context, err error) error {
	switch {
	case errors.Is(err, ErrForbidden):
		return respondError(c, 403, "FORBIDDEN", "Permission denied.")
	case errors.Is(err, ErrMemberNotFound):
		return respondError(c, 404, "MEMBERSHIP_NOT_FOUND", "Membership not found.")
	case errors.Is(err, ErrUserNotFound):
		return respondError(c, 404, "USER_NOT_FOUND", "User not found.")
	case errors.Is(err, ErrEmailExists):
		return respondError(c, 409, "EMAIL_EXISTS", "Email already exists. Use the add-member endpoint.")
	case errors.Is(err, ErrMembershipExists):
		return respondError(c, 409, "MEMBERSHIP_EXISTS", "User already has a membership in this tenant.")
	case errors.Is(err, ErrLastAdmin):
		return respondError(c, 409, "LAST_ADMIN", "Cannot remove the last tenant administrator.")
	default:
		return respondError(c, 500, "INTERNAL_ERROR", "Unable to complete member operation.")
	}
}
