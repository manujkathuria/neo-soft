package audit

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/manujkathuria/neo-soft/internal/auth"
)

var ErrForbidden = errors.New("permission denied")

type Filter struct {
	ActorID, Action, TargetType, TargetID string
	From, To                              *time.Time
	Limit, Offset                         int
}

type Event struct {
	ID         string          `json:"id"`
	Scope      string          `json:"scope"`
	TenantID   *string         `json:"tenant_id"`
	ActorID    *string         `json:"actor_user_id"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   *string         `json:"target_id"`
	Details    json.RawMessage `json:"details"`
	CreatedAt  time.Time       `json:"created_at"`
}

type Page struct {
	Items  []Event `json:"items"`
	Limit  int     `json:"limit"`
	Offset int     `json:"offset"`
	Total  int64   `json:"total"`
}

type repository interface {
	list(context.Context, string, string, Filter) (Page, error)
}

type authorizer interface {
	Allows(context.Context, string, string, string) (bool, error)
}

type Service struct {
	repo   repository
	access authorizer
}

func NewService(repo repository, access authorizer) *Service {
	return &Service{repo: repo, access: access}
}

func (s *Service) List(ctx context.Context, claims auth.Claims, filter Filter) (Page, error) {
	switch claims.Scope {
	case "tenant":
		allowed, err := s.access.Allows(ctx, claims.TenantID, claims.Subject, "audit:read")
		if err != nil {
			return Page{}, err
		}
		if !allowed {
			return Page{}, ErrForbidden
		}
	case "platform":
		// The platform session guard has verified current administrator status.
	default:
		return Page{}, ErrForbidden
	}
	return s.repo.list(ctx, claims.Scope, claims.TenantID, filter)
}
