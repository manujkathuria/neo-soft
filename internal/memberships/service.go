package memberships

import (
	"context"
	"errors"
	"time"
)

var ErrRoleNotFound = errors.New("role not found")

type Filter struct {
	Email, RoleID string
	Limit, Offset int
}

type Member struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

type Page struct {
	Items  []Member `json:"items"`
	Limit  int      `json:"limit"`
	Offset int      `json:"offset"`
	Total  int64    `json:"total"`
}

type repository interface {
	List(context.Context, string, Filter) (Page, error)
	Get(context.Context, string, string) (Member, error)
	CreateUser(context.Context, actor, string, string, string) (Member, error)
	AddExisting(context.Context, actor, string) (Member, error)
	Delete(context.Context, actor, string) error
}

type authorizer interface {
	Allows(context.Context, string, string, string) (bool, error)
}

var ErrForbidden = errors.New("permission denied")

type Service struct {
	repo        repository
	permissions authorizer
}

func NewService(repo repository, permissions authorizer) *Service {
	return &Service{repo: repo, permissions: permissions}
}

func (s *Service) List(ctx context.Context, tenantID, userID string, filter Filter) (Page, error) {
	if err := s.authorize(ctx, actor{tenantID: tenantID, userID: userID}, "user:read"); err != nil {
		return Page{}, err
	}
	return s.repo.List(ctx, tenantID, filter)
}
