package memberships

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
)

const activeMemberByID = `SELECT m.id,u.id,u.name,u.email,m.created_at
	FROM user_management.tenant_memberships m JOIN user_management.users u ON u.id=m.user_id
	WHERE m.tenant_id=$1 AND m.id=$2 AND m.deleted_at IS NULL`

func loadMember(row *sql.Row) (Member, error) {
	var m Member
	err := row.Scan(&m.ID, &m.UserID, &m.Name, &m.Email, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, ErrMemberNotFound
	}
	return m, err
}

func (r *Repository) Get(ctx context.Context, tenantID, id string) (Member, error) {
	return loadMember(r.db.QueryRowContext(ctx, activeMemberByID, tenantID, id))
}

func (r *Repository) CreateUser(ctx context.Context, by actor, name, email, hash string) (Member, error) {
	return r.add(ctx, by, "user:created", func(tx *sql.Tx) (string, error) {
		var id string
		err := tx.QueryRowContext(ctx, `INSERT INTO user_management.users (id,name,email,password_hash,updated_at)
			VALUES ($1,$2,$3,$4,CURRENT_TIMESTAMP) ON CONFLICT (email) DO NOTHING RETURNING id`,
			newID(), name, email, hash).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrEmailExists
		}
		return id, err
	})
}

func (r *Repository) AddExisting(ctx context.Context, by actor, email string) (Member, error) {
	return r.add(ctx, by, "membership:added", func(tx *sql.Tx) (string, error) {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM user_management.users WHERE email=$1`, email).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrUserNotFound
		}
		return id, err
	})
}

func (r *Repository) add(ctx context.Context, by actor, action string, userID func(*sql.Tx) (string, error)) (Member, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Member{}, err
	}
	defer tx.Rollback()
	if err := lockActiveTenant(ctx, tx, by.tenantID); err != nil {
		return Member{}, err
	}

	uid, err := userID(tx)
	if err != nil {
		return Member{}, err
	}
	var id string
	err = tx.QueryRowContext(ctx, `INSERT INTO user_management.tenant_memberships (id,tenant_id,user_id,updated_at)
		VALUES ($1,$2,$3,CURRENT_TIMESTAMP) ON CONFLICT (tenant_id,user_id) DO NOTHING RETURNING id`,
		newID(), by.tenantID, uid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, ErrMembershipExists
	}
	if err != nil {
		return Member{}, err
	}

	member, err := loadMember(tx.QueryRowContext(ctx, activeMemberByID, by.tenantID, id))
	if err != nil {
		return Member{}, err
	}
	targetType, targetID := "membership", id
	if action == "user:created" {
		targetType, targetID = "user", uid
	}
	if err := auditMembership(ctx, tx, by, action, targetType, targetID, id); err != nil {
		return Member{}, err
	}
	return member, tx.Commit()
}

func (r *Repository) Delete(ctx context.Context, by actor, id string) error {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := lockActiveTenant(ctx, tx, by.tenantID); err != nil {
		return err
	}

	var found string
	err = tx.QueryRowContext(ctx, `UPDATE user_management.tenant_memberships
		SET deleted_at=CURRENT_TIMESTAMP, updated_at=CURRENT_TIMESTAMP
		WHERE tenant_id=$1 AND id=$2 AND deleted_at IS NULL RETURNING id`, by.tenantID, id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMemberNotFound
	}
	if err != nil {
		return err
	}

	var hasAdmin bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM user_management.tenant_memberships m
		JOIN user_management.membership_roles mr ON mr.tenant_id=m.tenant_id AND mr.membership_id=m.id
		JOIN user_management.roles r ON r.tenant_id=mr.tenant_id AND r.id=mr.role_id
		WHERE m.tenant_id=$1 AND m.deleted_at IS NULL AND r.is_admin
	)`, by.tenantID).Scan(&hasAdmin)
	if err != nil {
		return err
	}
	if !hasAdmin {
		return ErrLastAdmin
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM user_management.membership_roles
		WHERE tenant_id=$1 AND membership_id=$2`, by.tenantID, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user_management.tenants
		SET permission_version=permission_version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, by.tenantID); err != nil {
		return err
	}
	if err := auditMembership(ctx, tx, by, "membership:deleted", "membership", id, id); err != nil {
		return err
	}
	return tx.Commit()
}

func lockActiveTenant(ctx context.Context, tx *sql.Tx, id string) error {
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM user_management.tenants WHERE id=$1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) || err == nil && status != "active" {
		return ErrForbidden
	}
	return err
}

func auditMembership(ctx context.Context, tx *sql.Tx, by actor, action, targetType, targetID, memberID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO user_management.audit_logs
		(id,scope,tenant_id,actor_user_id,action,target_type,target_id,details)
		VALUES ($1,'tenant',$2,$3,$4,$5,$6,jsonb_build_object('membership_id',$7::text))`,
		newID(), by.tenantID, by.userID, action, targetType, targetID, memberID)
	return err
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
