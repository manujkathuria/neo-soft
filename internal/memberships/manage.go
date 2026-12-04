package memberships

import (
	"context"
	"errors"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrMemberNotFound   = errors.New("member not found")
	ErrUserNotFound     = errors.New("user not found")
	ErrEmailExists      = errors.New("email already exists")
	ErrMembershipExists = errors.New("membership already exists")
	ErrLastAdmin        = errors.New("cannot remove the last tenant administrator")
)

type actor struct {
	tenantID string
	userID   string
}

type newUser struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Service) authorize(ctx context.Context, by actor, permission string) error {
	allowed, err := s.permissions.Allows(ctx, by.tenantID, by.userID, permission)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func (s *Service) Get(ctx context.Context, by actor, id string) (Member, error) {
	if err := s.authorize(ctx, by, "user:read"); err != nil {
		return Member{}, err
	}
	return s.repo.Get(ctx, by.tenantID, id)
}

func (s *Service) CreateUser(ctx context.Context, by actor, input newUser) (Member, error) {
	if err := s.authorize(ctx, by, "user:create"); err != nil {
		return Member{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return Member{}, err
	}
	return s.repo.CreateUser(ctx, by, input.Name, input.Email, string(hash))
}

func (s *Service) AddExisting(ctx context.Context, by actor, email string) (Member, error) {
	if err := s.authorize(ctx, by, "membership:create"); err != nil {
		return Member{}, err
	}
	return s.repo.AddExisting(ctx, by, email)
}

func (s *Service) Delete(ctx context.Context, by actor, id string) error {
	if err := s.authorize(ctx, by, "user:delete"); err != nil {
		return err
	}
	return s.repo.Delete(ctx, by, id)
}
