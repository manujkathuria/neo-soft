package auth

import (
	"context"
	"errors"

	"golang.org/x/crypto/bcrypt"
)

var ErrPasswordMismatch = errors.New("current password does not match")

type Profile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Scope    string `json:"scope"`
	TenantID string `json:"tenant_id,omitempty"`
}

type profileRepository interface {
	getProfile(context.Context, Claims) (Profile, error)
	updateProfile(context.Context, Claims, string) (Profile, error)
	changePassword(context.Context, Claims, func(string) (string, error)) error
}

type ProfileService struct{ repo profileRepository }

func NewProfileService(repo profileRepository) *ProfileService { return &ProfileService{repo: repo} }

func (s *ProfileService) Get(ctx context.Context, claims Claims) (Profile, error) {
	return s.repo.getProfile(ctx, claims)
}

func (s *ProfileService) Update(ctx context.Context, claims Claims, name string) (Profile, error) {
	return s.repo.updateProfile(ctx, claims, name)
}

func (s *ProfileService) ChangePassword(ctx context.Context, claims Claims, current, next string) error {
	// Calculate the replacement before taking the user lock. Verify the current
	// hash while locked so a competing change cannot reuse the old credentials.
	replacement, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.repo.changePassword(ctx, claims, func(hash string) (string, error) {
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(current)) != nil {
			return "", ErrPasswordMismatch
		}
		return string(replacement), nil
	})
}
