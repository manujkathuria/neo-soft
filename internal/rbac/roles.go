package rbac

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound       = errors.New("resource not found")
	ErrRoleNameExists = errors.New("role name already exists")
	ErrRoleAssigned   = errors.New("role is assigned")
	ErrAdminBaseline  = errors.New("administrator permissions are required")
	ErrLastAdmin      = errors.New("tenant requires an administrator")
	ErrForbidden      = errors.New("permission denied")
)

type Role struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	IsAdmin   bool      `json:"is_admin"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Permission struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Description string `json:"description"`
}

type RoleDetail struct {
	Role
	Permissions []Permission `json:"permissions"`
}

type ListQuery struct {
	Limit, Offset int
	Name          string
}

type Page[T any] struct {
	Items  []T   `json:"items"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
	Total  int64 `json:"total"`
}

type Actor struct{ TenantID, UserID string }

type roleStore interface {
	ListRoles(context.Context, string, ListQuery) (Page[Role], error)
	ListCatalog(context.Context, ListQuery) (Page[Permission], error)
	GetRole(context.Context, string, string) (RoleDetail, error)
	CreateRole(context.Context, Actor, string) (Role, error)
	RenameRole(context.Context, Actor, string, string) (Role, error)
	DeleteRole(context.Context, Actor, string) error
	ReplacePermissions(context.Context, Actor, string, []string) error
	ReplaceAssignments(context.Context, Actor, string, []string) error
}

type RoleService struct {
	store  roleStore
	access *Service
}

func NewRoleService(store roleStore, access *Service) *RoleService {
	return &RoleService{store: store, access: access}
}

func (s *RoleService) authorize(ctx context.Context, actor Actor, permission string) error {
	allowed, err := s.access.Allows(ctx, actor.TenantID, actor.UserID, permission)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func (s *RoleService) ListRoles(ctx context.Context, actor Actor, q ListQuery) (Page[Role], error) {
	if err := s.authorize(ctx, actor, "role:read"); err != nil {
		return Page[Role]{}, err
	}
	return s.store.ListRoles(ctx, actor.TenantID, q)
}

func (s *RoleService) ListCatalog(ctx context.Context, actor Actor, q ListQuery) (Page[Permission], error) {
	if err := s.authorize(ctx, actor, "permission:read"); err != nil {
		return Page[Permission]{}, err
	}
	return s.store.ListCatalog(ctx, q)
}

func (s *RoleService) GetRole(ctx context.Context, actor Actor, id string) (RoleDetail, error) {
	if err := s.authorize(ctx, actor, "role:read"); err != nil {
		return RoleDetail{}, err
	}
	return s.store.GetRole(ctx, actor.TenantID, id)
}

func (s *RoleService) CreateRole(ctx context.Context, actor Actor, name string) (Role, error) {
	if err := s.authorize(ctx, actor, "role:create"); err != nil {
		return Role{}, err
	}
	return s.store.CreateRole(ctx, actor, name)
}

func (s *RoleService) RenameRole(ctx context.Context, actor Actor, id, name string) (Role, error) {
	if err := s.authorize(ctx, actor, "role:update"); err != nil {
		return Role{}, err
	}
	return s.store.RenameRole(ctx, actor, id, name)
}

func (s *RoleService) DeleteRole(ctx context.Context, actor Actor, id string) error {
	if err := s.authorize(ctx, actor, "role:delete"); err != nil {
		return err
	}
	return s.store.DeleteRole(ctx, actor, id)
}

func (s *RoleService) ReplacePermissions(ctx context.Context, actor Actor, id string, ids []string) error {
	if err := s.authorize(ctx, actor, "role:update"); err != nil {
		return err
	}
	return s.store.ReplacePermissions(ctx, actor, id, ids)
}

func (s *RoleService) ReplaceAssignments(ctx context.Context, actor Actor, id string, ids []string) error {
	if err := s.authorize(ctx, actor, "role:assign"); err != nil {
		return err
	}
	return s.store.ReplaceAssignments(ctx, actor, id, ids)
}
