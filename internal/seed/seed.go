// Package seed provisions the versioned showcase dataset without modifying it on reruns.
package seed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

type Config struct {
	PlatformAdminPassword string
	PriyaPassword         string
	RohanPassword         string
}

// Stable IDs and a completion event identify this seed version independently of
// mutable names, passwords, role mappings, and membership state.
func id(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

var catalog = []struct{ code, description string }{
	{"user:create", "Create a user and membership"},
	{"user:read", "List and view tenant members"},
	{"user:delete", "Soft-delete a membership"},
	{"membership:create", "Add an existing user"},
	{"role:assign", "Replace member roles"},
	{"role:create", "Create tenant roles"},
	{"role:read", "List and view tenant roles"},
	{"role:update", "Rename roles and replace permission mappings"},
	{"role:delete", "Delete unassigned roles"},
	{"permission:read", "Read the permission catalog"},
	{"audit:read", "Read tenant audit logs"},
}

// Run returns true only when this invocation creates the dataset. A completed
// version is a no-op, preserving all subsequent application changes.
func Run(ctx context.Context, db *sql.DB, config Config) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin seed: %w", err)
	}
	defer tx.Rollback()
	// The transaction-scoped lock also serializes seed processes across instances.
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(20261204, 1)"); err != nil {
		return false, fmt.Errorf("lock seed: %w", err)
	}
	var completed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM user_management.audit_logs WHERE id=$1 AND action='seed:completed' AND scope='platform' AND target_type='seed' AND details @> '{"version":1}'::jsonb)`, id(901)).Scan(&completed); err != nil {
		return false, fmt.Errorf("check seed version: %w", err)
	}
	if completed {
		return false, nil
	}
	accounts := []struct {
		n                     int
		name, email, password string
		platform              bool
	}{
		{1, "Arun Deshmukh", "platform.admin@example.com", config.PlatformAdminPassword, true},
		{2, "Priya Sharma", "priya@example.com", config.PriyaPassword, false},
		{3, "Rohan Patil", "rohan@example.com", config.RohanPassword, false},
	}
	for _, account := range accounts {
		if len(account.password) < 12 || len(account.password) > 72 {
			return false, fmt.Errorf("initial password for %s must contain 12–72 bytes", account.email)
		}
	}
	exec := func(query string, args ...any) error {
		_, err := tx.ExecContext(ctx, query, args...)
		if err == nil {
			return nil
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			// PostgreSQL detail fields may contain supplied values; never print them.
			return fmt.Errorf("seed conflict or database constraint failure (SQLSTATE %s); no data committed", pgErr.Code)
		}
		return fmt.Errorf("seed database operation failed; no data committed")
	}
	for i, permission := range catalog {
		if err := exec(`INSERT INTO user_management.permissions (id,code,description) VALUES ($1,$2,$3)`, id(401+i), permission.code, permission.description); err != nil {
			return false, err
		}
	}
	for _, account := range accounts {
		hash, err := bcrypt.GenerateFromPassword([]byte(account.password), bcrypt.DefaultCost)
		if err != nil {
			return false, fmt.Errorf("hash seed password: %w", err)
		}
		if err := exec(`INSERT INTO user_management.users (id,name,email,password_hash,is_platform_admin,updated_at) VALUES ($1,$2,$3,$4,$5,CURRENT_TIMESTAMP)`, id(account.n), account.name, account.email, string(hash), account.platform); err != nil {
			return false, err
		}
	}
	for _, tenant := range []struct {
		n          int
		name, code string
	}{
		{101, "Sahyadri Technologies", "sahyadri-tech"}, {102, "Narmada Services", "narmada-services"},
	} {
		if err := exec(`INSERT INTO user_management.tenants (id,name,code,status,updated_at) VALUES ($1,$2,$3,'active',CURRENT_TIMESTAMP)`, id(tenant.n), tenant.name, tenant.code); err != nil {
			return false, err
		}
	}
	for _, role := range []struct {
		n, tenant int
		name      string
		admin     bool
	}{
		{201, 101, "Admin", true}, {202, 101, "Viewer", false}, {203, 102, "Admin", true}, {204, 102, "Viewer", false},
	} {
		if err := exec(`INSERT INTO user_management.roles (id,tenant_id,name,is_admin,updated_at) VALUES ($1,$2,$3,$4,CURRENT_TIMESTAMP)`, id(role.n), id(role.tenant), role.name, role.admin); err != nil {
			return false, err
		}
		for i, permission := range catalog {
			if role.admin || permission.code == "user:read" || permission.code == "role:read" {
				if err := exec(`INSERT INTO user_management.role_permissions (tenant_id,role_id,permission_id) VALUES ($1,$2,$3)`, id(role.tenant), id(role.n), id(401+i)); err != nil {
					return false, err
				}
			}
		}
	}
	for _, member := range []struct{ n, tenant, user, role int }{
		{301, 101, 2, 201}, {302, 102, 2, 204}, {303, 102, 3, 203},
	} {
		if err := exec(`INSERT INTO user_management.tenant_memberships (id,tenant_id,user_id,updated_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP)`, id(member.n), id(member.tenant), id(member.user)); err != nil {
			return false, err
		}
		if err := exec(`INSERT INTO user_management.membership_roles (tenant_id,membership_id,role_id) VALUES ($1,$2,$3)`, id(member.tenant), id(member.n), id(member.role)); err != nil {
			return false, err
		}
	}
	if err := exec(`INSERT INTO user_management.audit_logs (id,scope,actor_user_id,action,target_type,details) VALUES ($1,'platform',$2,'seed:completed','seed','{"version":1}'::jsonb)`, id(901), id(1)); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit seed: %w", err)
	}
	return true, nil
}
