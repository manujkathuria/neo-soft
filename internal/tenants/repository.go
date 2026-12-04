package tenants

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const tenantColumns = "id,name,code,status,created_at,updated_at"

func scanTenant(row interface{ Scan(...any) error }) (Tenant, error) {
	var result Tenant
	err := row.Scan(&result.ID, &result.Name, &result.Code, &result.Status, &result.CreatedAt, &result.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "tenants_code_key" {
		return Tenant{}, ErrCodeExists
	}
	return result, err
}

func (r *Repository) Get(ctx context.Context, id string) (Tenant, error) {
	return scanTenant(r.db.QueryRowContext(ctx, "SELECT "+tenantColumns+" FROM user_management.tenants WHERE id=$1", id))
}

func (r *Repository) List(ctx context.Context, f Filter) (Page, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return Page{}, err
	}
	defer tx.Rollback()
	const filter = " FROM user_management.tenants WHERE ($1='' OR code=$1) AND ($2='' OR status=$2)"
	page := Page{Items: make([]Tenant, 0), Limit: f.Limit, Offset: f.Offset}
	if err := tx.QueryRowContext(ctx, "SELECT count(*)"+filter, f.Code, f.Status).Scan(&page.Total); err != nil {
		return Page{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+tenantColumns+filter+" ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $4", f.Code, f.Status, f.Limit, f.Offset)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	for rows.Next() {
		tenant, err := scanTenant(rows)
		if err != nil {
			return Page{}, err
		}
		page.Items = append(page.Items, tenant)
	}
	return page, rows.Err()
}

func (r *Repository) Create(ctx context.Context, actor string, p provisioning) (Tenant, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Tenant{}, err
	}
	defer tx.Rollback()
	tenant, err := scanTenant(tx.QueryRowContext(ctx, `INSERT INTO user_management.tenants (id,name,code,status,updated_at)
		VALUES ($1,$2,$3,'active',CURRENT_TIMESTAMP) RETURNING `+tenantColumns, newID(), p.name, p.code))
	if err != nil {
		return Tenant{}, err
	}

	admin, err := initialAdmin(ctx, tx, p)
	if err != nil {
		return Tenant{}, err
	}
	role, membership := newID(), newID()
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_management.roles (id,tenant_id,name,is_admin,updated_at)
		VALUES ($1,$2,'Admin',true,CURRENT_TIMESTAMP)`, role, tenant.ID); err != nil {
		return Tenant{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_management.role_permissions (tenant_id,role_id,permission_id)
		SELECT $1,$2,id FROM user_management.permissions`, tenant.ID, role); err != nil {
		return Tenant{}, err
	}

	var baseline int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM user_management.role_permissions rp
		JOIN user_management.permissions p ON p.id=rp.permission_id
		WHERE rp.tenant_id=$1 AND rp.role_id=$2 AND p.code IN ('user:create','user:read','user:delete',
			'membership:create','role:assign','role:create','role:read','role:update','role:delete','permission:read','audit:read')`,
		tenant.ID, role).Scan(&baseline)
	if err != nil {
		return Tenant{}, err
	}
	if baseline != 11 {
		return Tenant{}, ErrPermissionCatalog
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO user_management.tenant_memberships (id,tenant_id,user_id,updated_at)
		VALUES ($1,$2,$3,CURRENT_TIMESTAMP)`, membership, tenant.ID, admin); err != nil {
		return Tenant{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_management.membership_roles (tenant_id,membership_id,role_id)
		VALUES ($1,$2,$3)`, tenant.ID, membership, role); err != nil {
		return Tenant{}, err
	}

	details, _ := json.Marshal(map[string]string{"code": tenant.Code, "admin_user_id": admin})
	if err := writeAudit(ctx, tx, actor, tenant.ID, "tenant:created", details); err != nil {
		return Tenant{}, err
	}
	if err := tx.Commit(); err != nil {
		return Tenant{}, err
	}
	return tenant, nil
}

func initialAdmin(ctx context.Context, tx *sql.Tx, p provisioning) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT id FROM user_management.users WHERE email=$1", p.adminEmail).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	if p.passwordHash == "" {
		return "", ErrAdminDetails
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO user_management.users (id,name,email,password_hash,updated_at)
		VALUES ($1,$2,$3,$4,CURRENT_TIMESTAMP) ON CONFLICT (email) DO NOTHING RETURNING id`,
		newID(), p.adminName, p.adminEmail, p.passwordHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, "SELECT id FROM user_management.users WHERE email=$1", p.adminEmail).Scan(&id)
	}
	return id, err
}

func (r *Repository) Update(ctx context.Context, actor, id string, update UpdateInput) (Tenant, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Tenant{}, err
	}
	defer tx.Rollback()
	before, err := scanTenant(tx.QueryRowContext(ctx, "SELECT "+tenantColumns+" FROM user_management.tenants WHERE id=$1 FOR UPDATE", id))
	if err != nil {
		return Tenant{}, err
	}
	name, code, status := before.Name, before.Code, before.Status
	if update.Name != nil {
		name = *update.Name
	}
	if update.Code != nil {
		code = *update.Code
	}
	if update.Status != nil {
		status = *update.Status
	}
	if name == before.Name && code == before.Code && status == before.Status {
		return before, nil
	}

	if before.Status == "suspended" && status == "active" {
		var hasAdmin bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM user_management.tenant_memberships m
			JOIN user_management.membership_roles mr ON mr.tenant_id=m.tenant_id AND mr.membership_id=m.id
			JOIN user_management.roles r ON r.tenant_id=mr.tenant_id AND r.id=mr.role_id
			WHERE m.tenant_id=$1 AND m.deleted_at IS NULL AND r.is_admin
		)`, id).Scan(&hasAdmin)
		if err != nil {
			return Tenant{}, err
		}
		if !hasAdmin {
			return Tenant{}, ErrNoAdmin
		}
	}

	tenant, err := scanTenant(tx.QueryRowContext(ctx, `UPDATE user_management.tenants
		SET name=$2,code=$3,status=$4,updated_at=CURRENT_TIMESTAMP WHERE id=$1 RETURNING `+tenantColumns, id, name, code, status))
	if err != nil {
		return Tenant{}, err
	}
	action := "tenant:updated"
	if before.Status != status {
		action = "tenant:reactivated"
		if status == "suspended" {
			action = "tenant:suspended"
			_, err = tx.ExecContext(ctx, `UPDATE user_management.sessions SET revoked_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP
				WHERE tenant_id=$1 AND scope='tenant' AND revoked_at IS NULL AND expires_at>clock_timestamp()`, id)
			if err != nil {
				return Tenant{}, err
			}
		}
	}
	details, _ := json.Marshal(map[string]any{
		"before": map[string]string{"name": before.Name, "code": before.Code, "status": before.Status},
		"after":  map[string]string{"name": name, "code": code, "status": status},
	})
	if err := writeAudit(ctx, tx, actor, id, action, details); err != nil {
		return Tenant{}, err
	}
	if err := tx.Commit(); err != nil {
		return Tenant{}, err
	}
	return tenant, nil
}

func writeAudit(ctx context.Context, tx *sql.Tx, actor, tenant, action string, details []byte) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO user_management.audit_logs
		(id,scope,actor_user_id,action,target_type,target_id,details)
		VALUES ($1,'platform',$2,$3,'tenant',$4,$5::jsonb)`, newID(), actor, action, tenant, string(details))
	return err
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
