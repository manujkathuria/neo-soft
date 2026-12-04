package auth

import (
	"context"
	"database/sql"
	"errors"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) login(ctx context.Context, email, code, scope string, authenticate func(loginState) (*session, error)) error {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var state loginState
	if scope == "platform" {
		err = tx.QueryRowContext(ctx, `SELECT id,password_hash,is_platform_admin
			FROM user_management.users WHERE email=$1 FOR UPDATE`, email).
			Scan(&state.userID, &state.passwordHash, &state.eligible)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	} else {
		state, err = tenantLoginState(ctx, tx, email, code)
		if err != nil {
			return err
		}
	}
	s, err := authenticate(state)
	if err != nil {
		return err
	}
	if s == nil {
		if err := tx.Rollback(); err != nil {
			return err
		}
		auditScope := "platform"
		if state.tenantID != "" {
			auditScope = "tenant"
		}
		_, err := r.db.ExecContext(ctx, `INSERT INTO user_management.audit_logs
			(id,scope,tenant_id,action,target_type,details)
			VALUES ($1,$2,NULLIF($3,'')::uuid,'login:failed','authentication','{"reason":"invalid_credentials"}')`,
			newSessionID(), auditScope, state.tenantID)
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO user_management.sessions
		(id,user_id,scope,tenant_id,refresh_token_hash,expires_at,updated_at)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,CURRENT_TIMESTAMP)`,
		s.id, state.userID, scope, state.tenantID, s.refreshHash, s.expiresAt)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO user_management.audit_logs
		(id,scope,tenant_id,actor_user_id,action,target_type,target_id)
		VALUES ($1,$2,NULLIF($3,'')::uuid,$4,'login:succeeded','session',$5)`,
		newSessionID(), scope, state.tenantID, state.userID, s.id)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func tenantLoginState(ctx context.Context, tx *sql.Tx, email, code string) (loginState, error) {
	var state loginState
	var status string
	// Use the same tenant-then-user ordering as other access mutations.
	err := tx.QueryRowContext(ctx, `SELECT id, status FROM user_management.tenants WHERE code=$1 FOR UPDATE`, code).
		Scan(&state.tenantID, &status)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return loginState{}, err
	}
	if status == "active" {
		err = tx.QueryRowContext(ctx, `SELECT id, password_hash FROM user_management.users WHERE email=$1 FOR UPDATE`, email).
			Scan(&state.userID, &state.passwordHash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return loginState{}, err
		}
		if state.userID != "" {
			err = tx.QueryRowContext(ctx, `SELECT EXISTS (
				SELECT 1 FROM user_management.tenant_memberships
				WHERE tenant_id=$1 AND user_id=$2 AND deleted_at IS NULL
			)`, state.tenantID, state.userID).Scan(&state.eligible)
			if err != nil {
				return loginState{}, err
			}
		}
	}
	return state, nil
}
