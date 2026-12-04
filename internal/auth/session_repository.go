package auth

import (
	"context"
	"database/sql"
	"errors"
)

// Access checks and rotation use the same eligibility rules.
const eligibleSession = `
	s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
	AND (
		(s.scope='tenant' AND EXISTS (
			SELECT 1 FROM user_management.tenants t
			JOIN user_management.tenant_memberships m ON m.tenant_id=t.id
			WHERE t.id=s.tenant_id AND t.status='active'
			AND m.user_id=s.user_id AND m.deleted_at IS NULL
		))
		OR (s.scope='platform' AND EXISTS (
			SELECT 1 FROM user_management.users u WHERE u.id=s.user_id AND u.is_platform_admin
		))
	)`

func (r *Repository) active(ctx context.Context, claims Claims) (bool, error) {
	return sessionActive(ctx, r.db, claims)
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func sessionActive(ctx context.Context, db rowQuerier, claims Claims) (bool, error) {
	var active bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM user_management.sessions s WHERE s.id=$1 AND s.user_id=$2
		AND s.tenant_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND s.scope=$4 AND `+eligibleSession+`
	)`, claims.SessionID, claims.Subject, claims.TenantID, claims.Scope).Scan(&active)
	return active, err
}

func (r *Repository) rotate(ctx context.Context, previousHash, nextHash string) (Claims, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Claims{}, err
	}
	defer tx.Rollback()

	var claims Claims
	err = tx.QueryRowContext(ctx, `SELECT scope, COALESCE(tenant_id::text,''), user_id
		FROM user_management.sessions WHERE refresh_token_hash=$1`, previousHash).
		Scan(&claims.Scope, &claims.TenantID, &claims.Subject)
	if errors.Is(err, sql.ErrNoRows) {
		return Claims{}, ErrInvalidCredentials
	}
	if err != nil {
		return Claims{}, err
	}

	// Acquire the tenant or platform user lock before touching the session.
	var lockedID string
	if claims.Scope == "tenant" {
		err = tx.QueryRowContext(ctx, `SELECT id FROM user_management.tenants
			WHERE id=$1 FOR UPDATE`, claims.TenantID).Scan(&lockedID)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT id FROM user_management.users
			WHERE id=$1 FOR UPDATE`, claims.Subject).Scan(&lockedID)
	}
	if err != nil {
		return Claims{}, err
	}

	err = tx.QueryRowContext(ctx, `UPDATE user_management.sessions s
		SET refresh_token_hash=$2, updated_at=clock_timestamp()
		WHERE s.refresh_token_hash=$1 AND s.scope=$3 AND s.user_id=$4
		AND s.tenant_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid AND `+eligibleSession+`
		RETURNING s.id`, previousHash, nextHash, claims.Scope, claims.Subject, claims.TenantID).
		Scan(&claims.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return Claims{}, ErrInvalidCredentials
	}
	if err != nil {
		return Claims{}, err
	}
	return claims, tx.Commit()
}

func (r *Repository) revoke(ctx context.Context, claims Claims) error {
	_, err := r.db.ExecContext(ctx, `UPDATE user_management.sessions
		SET revoked_at=clock_timestamp(), updated_at=clock_timestamp()
		WHERE id=$1 AND user_id=$2 AND tenant_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid
		AND scope=$4 AND revoked_at IS NULL`,
		claims.SessionID, claims.Subject, claims.TenantID, claims.Scope)
	return err
}
