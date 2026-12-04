package tenants

import (
	"context"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrNotFound          = errors.New("tenant not found")
	ErrCodeExists        = errors.New("tenant code already exists")
	ErrAdminDetails      = errors.New("initial administrator name and password required")
	ErrNoAdmin           = errors.New("tenant has no active administrator")
	ErrPermissionCatalog = errors.New("administrator permission catalog is incomplete")
)

type Tenant struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Code      string    `json:"code"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Filter struct {
	Code, Status  string
	Limit, Offset int
}

type Page struct {
	Items  []Tenant `json:"items"`
	Limit  int      `json:"limit"`
	Offset int      `json:"offset"`
	Total  int64    `json:"total"`
}

type CreateInput struct {
	Name  string     `json:"name"`
	Code  string     `json:"code"`
	Admin AdminInput `json:"admin"`
}

type AdminInput struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

type UpdateInput struct {
	Name   *string `json:"name"`
	Code   *string `json:"code"`
	Status *string `json:"status"`
}

type provisioning struct {
	name, code, adminEmail, adminName, passwordHash string
}

type repository interface {
	List(context.Context, Filter) (Page, error)
	Get(context.Context, string) (Tenant, error)
	Create(context.Context, string, provisioning) (Tenant, error)
	Update(context.Context, string, string, UpdateInput) (Tenant, error)
}

type Service struct{ repo repository }

func NewService(repo repository) *Service { return &Service{repo: repo} }

func (s *Service) Create(ctx context.Context, actor string, input CreateInput) (Tenant, error) {
	p := provisioning{name: input.Name, code: input.Code, adminEmail: input.Admin.Email, adminName: input.Admin.Name}
	if input.Admin.Name != "" && input.Admin.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(input.Admin.Password), bcrypt.DefaultCost)
		if err != nil {
			return Tenant{}, err
		}
		p.passwordHash = string(hash)
	}
	return s.repo.Create(ctx, actor, p)
}

func (s *Service) List(ctx context.Context, filter Filter) (Page, error) {
	return s.repo.List(ctx, filter)
}

func (s *Service) Get(ctx context.Context, id string) (Tenant, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) Update(ctx context.Context, actor, id string, input UpdateInput) (Tenant, error) {
	return s.repo.Update(ctx, actor, id, input)
}
