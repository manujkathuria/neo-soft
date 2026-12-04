package auth

import (
	"context"
	"database/sql"
	"errors"
)

// Shared eligibility predicates for access checks and refresh rotation.
const eligibleTenantSession = `
	s.scope='tenant' AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
	AND EXISTS (
		SELECT 1 FROM user_management.tenants t
		JOIN user_management.tenant_memberships m ON m.tenant_id=t.id
		WHERE t.id=s.tenant_id AND t.status='active'
		AND m.user_id=s.user_id AND m.deleted_at IS NULL
	)`

func (r *Repository) active(ctx context.Context, claims Claims) (bool, error) {
	var active bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM user_management.sessions s
		WHERE s.id=$1 AND s.user_id=$2 AND s.tenant_id=$3 AND `+eligibleTenantSession+`
	)`, claims.SessionID, claims.Subject, claims.TenantID).Scan(&active)
	return active, err
}

func (r *Repository) rotate(ctx context.Context, previousHash, nextHash string) (Claims, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Claims{}, err
	}
	defer tx.Rollback()

	var claims Claims
	// Take the tenant lock before updating the session, in the same order as login.
	err = tx.QueryRowContext(ctx, `SELECT t.id
		FROM user_management.sessions s JOIN user_management.tenants t ON t.id=s.tenant_id
		WHERE s.refresh_token_hash=$1 AND s.scope='tenant'
		FOR UPDATE OF t`, previousHash).Scan(&claims.TenantID)
	if errors.Is(err, sql.ErrNoRows) {
		return Claims{}, ErrInvalidCredentials
	}
	if err != nil {
		return Claims{}, err
	}

	err = tx.QueryRowContext(ctx, `UPDATE user_management.sessions s
		SET refresh_token_hash=$2, updated_at=clock_timestamp()
		WHERE s.refresh_token_hash=$1 AND s.tenant_id=$3 AND `+eligibleTenantSession+`
		RETURNING s.id,s.user_id`, previousHash, nextHash, claims.TenantID).
		Scan(&claims.SessionID, &claims.Subject)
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
		WHERE id=$1 AND user_id=$2 AND tenant_id=$3 AND scope='tenant' AND revoked_at IS NULL`,
		claims.SessionID, claims.Subject, claims.TenantID)
	return err
}
