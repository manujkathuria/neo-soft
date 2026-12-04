package rbac

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

type roleEvent struct {
	action, targetType, targetID string
	// details is JSON containing only public authorization identifiers.
	details string
}

func (r *Repository) mutate(ctx context.Context, actor Actor, operation func(*sql.Tx) (roleEvent, error)) error {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM user_management.tenants WHERE id=$1 FOR UPDATE`, actor.TenantID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) || err == nil && status != "active" {
		return ErrForbidden
	}
	if err != nil {
		return err
	}

	event, err := operation(tx)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE user_management.tenants
		SET permission_version=permission_version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, actor.TenantID)
	if err != nil {
		return err
	}
	if event.details == "" {
		event.details = "{}"
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO user_management.audit_logs
		(id,scope,tenant_id,actor_user_id,action,target_type,target_id,details)
		VALUES ($1,'tenant',$2,$3,$4,$5,$6,$7::jsonb)`,
		roleID(), actor.TenantID, actor.UserID, event.action, event.targetType, event.targetID, event.details)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) CreateRole(ctx context.Context, actor Actor, name string) (Role, error) {
	var role Role
	err := r.mutate(ctx, actor, func(tx *sql.Tx) (roleEvent, error) {
		var err error
		role, err = scanRole(tx.QueryRowContext(ctx, `INSERT INTO user_management.roles (id,tenant_id,name,updated_at)
			VALUES ($1,$2,$3,CURRENT_TIMESTAMP) RETURNING `+roleColumns, roleID(), actor.TenantID, name))
		return roleEvent{action: "role:created", targetType: "role", targetID: role.ID}, roleNameError(err)
	})
	return role, err
}

func (r *Repository) RenameRole(ctx context.Context, actor Actor, id, name string) (Role, error) {
	var role Role
	err := r.mutate(ctx, actor, func(tx *sql.Tx) (roleEvent, error) {
		var err error
		role, err = scanRole(tx.QueryRowContext(ctx, `UPDATE user_management.roles SET name=$3,updated_at=CURRENT_TIMESTAMP
			WHERE tenant_id=$1 AND id=$2 RETURNING `+roleColumns, actor.TenantID, id, name))
		return roleEvent{action: "role:renamed", targetType: "role", targetID: id}, roleNameError(err)
	})
	return role, err
}

func (r *Repository) DeleteRole(ctx context.Context, actor Actor, id string) error {
	return r.mutate(ctx, actor, func(tx *sql.Tx) (roleEvent, error) {
		var deleted string
		err := tx.QueryRowContext(ctx, `DELETE FROM user_management.roles WHERE tenant_id=$1 AND id=$2 RETURNING id`, actor.TenantID, id).Scan(&deleted)
		var dbErr *pgconn.PgError
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return roleEvent{}, ErrNotFound
		case errors.As(err, &dbErr) && dbErr.Code == "23503":
			return roleEvent{}, ErrRoleAssigned
		default:
			return roleEvent{action: "role:deleted", targetType: "role", targetID: id}, err
		}
	})
}

func (r *Repository) ReplacePermissions(ctx context.Context, actor Actor, id string, ids []string) error {
	return r.mutate(ctx, actor, func(tx *sql.Tx) (roleEvent, error) {
		role, err := scanRole(tx.QueryRowContext(ctx, "SELECT "+roleColumns+" FROM user_management.roles WHERE tenant_id=$1 AND id=$2", actor.TenantID, id))
		if err != nil {
			return roleEvent{}, err
		}

		var matched int
		var missingBaseline bool
		err = tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE id=ANY($1::text[]::uuid[])),
			COALESCE(bool_or(code IN ('user:create','user:read','user:delete','membership:create',
				'role:assign','role:create','role:read','role:update','role:delete','permission:read','audit:read')
				AND NOT (id=ANY($1::text[]::uuid[]))),false)
			FROM user_management.permissions`, ids).Scan(&matched, &missingBaseline)
		if err != nil {
			return roleEvent{}, err
		}
		if matched != len(ids) {
			return roleEvent{}, ErrNotFound
		}
		if role.IsAdmin && missingBaseline {
			return roleEvent{}, ErrAdminBaseline
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM user_management.role_permissions WHERE tenant_id=$1 AND role_id=$2`, actor.TenantID, id); err != nil {
			return roleEvent{}, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO user_management.role_permissions (tenant_id,role_id,permission_id)
			SELECT $1,$2,unnest($3::text[]::uuid[])`, actor.TenantID, id, ids)
		return roleEvent{action: "role:permissions_replaced", targetType: "role", targetID: id, details: idsDetails("permission_ids", ids)}, err
	})
}

func (r *Repository) ReplaceAssignments(ctx context.Context, actor Actor, id string, ids []string) error {
	return r.mutate(ctx, actor, func(tx *sql.Tx) (roleEvent, error) {
		var membershipExists bool
		var count int
		err := tx.QueryRowContext(ctx, `SELECT
			EXISTS (SELECT 1 FROM user_management.tenant_memberships WHERE tenant_id=$1 AND id=$2 AND deleted_at IS NULL),
			(SELECT count(*) FROM user_management.roles WHERE tenant_id=$1 AND id=ANY($3::text[]::uuid[]))`,
			actor.TenantID, id, ids).Scan(&membershipExists, &count)
		if err != nil {
			return roleEvent{}, err
		}
		if !membershipExists || count != len(ids) {
			return roleEvent{}, ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM user_management.membership_roles WHERE tenant_id=$1 AND membership_id=$2`, actor.TenantID, id); err != nil {
			return roleEvent{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_management.membership_roles (tenant_id,membership_id,role_id)
			SELECT $1,$2,unnest($3::text[]::uuid[])`, actor.TenantID, id, ids); err != nil {
			return roleEvent{}, err
		}
		var hasAdmin bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM user_management.membership_roles mr
			JOIN user_management.tenant_memberships m ON m.tenant_id=mr.tenant_id AND m.id=mr.membership_id
			JOIN user_management.roles r ON r.tenant_id=mr.tenant_id AND r.id=mr.role_id
			WHERE mr.tenant_id=$1 AND m.deleted_at IS NULL AND r.is_admin
		)`, actor.TenantID).Scan(&hasAdmin)
		if err != nil {
			return roleEvent{}, err
		}
		if !hasAdmin {
			return roleEvent{}, ErrLastAdmin
		}
		return roleEvent{action: "membership:roles_replaced", targetType: "membership", targetID: id, details: idsDetails("role_ids", ids)}, nil
	})
}

func roleNameError(err error) error {
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) && dbErr.ConstraintName == "roles_tenant_name_idx" {
		return ErrRoleNameExists
	}
	return err
}

func roleID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func idsDetails(key string, ids []string) string {
	data, _ := json.Marshal(map[string][]string{key: ids})
	return string(data)
}
