package auth

import (
	"context"
	"database/sql"
	"errors"
)

func (r *Repository) getProfile(ctx context.Context, claims Claims) (Profile, error) {
	return readProfile(r.db.QueryRowContext(ctx, `SELECT id,name,email FROM user_management.users WHERE id=$1`, claims.Subject), claims)
}

func readProfile(row *sql.Row, claims Claims) (Profile, error) {
	result := Profile{Scope: claims.Scope, TenantID: claims.TenantID}
	err := row.Scan(&result.ID, &result.Name, &result.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, ErrInvalidCredentials
	}
	return result, err
}

func (r *Repository) updateProfile(ctx context.Context, claims Claims, name string) (Profile, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, err
	}
	defer tx.Rollback()

	result, err := readProfile(tx.QueryRowContext(ctx, `UPDATE user_management.users
		SET name=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 RETURNING id,name,email`, claims.Subject, name), claims)
	if err != nil {
		return Profile{}, err
	}
	if err := writeProfileAudit(ctx, tx, claims, "user:profile_updated"); err != nil {
		return Profile{}, err
	}
	if err := tx.Commit(); err != nil {
		return Profile{}, err
	}
	return result, nil
}

func (r *Repository) changePassword(ctx context.Context, claims Claims, verify func(string) (string, error)) error {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var current string
	err = tx.QueryRowContext(ctx, `SELECT password_hash FROM user_management.users WHERE id=$1 FOR UPDATE`,
		claims.Subject).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidCredentials
	}
	if err != nil {
		return err
	}

	// A competing password change can revoke this session while this request waits for the user lock.
	active, err := sessionActive(ctx, tx, claims)
	if err != nil {
		return err
	}
	if !active {
		return ErrInvalidCredentials
	}
	replacement, err := verify(current)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user_management.users SET password_hash=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1`,
		claims.Subject, replacement); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user_management.sessions SET revoked_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP
		WHERE user_id=$1 AND revoked_at IS NULL`, claims.Subject); err != nil {
		return err
	}
	if err := writeProfileAudit(ctx, tx, claims, "user:password_changed"); err != nil {
		return err
	}
	return tx.Commit()
}

func writeProfileAudit(ctx context.Context, tx *sql.Tx, claims Claims, action string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO user_management.audit_logs
		(id,scope,tenant_id,actor_user_id,action,target_type,target_id)
		VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,'user',$4)`, newSessionID(), claims.Scope, claims.TenantID, claims.Subject, action)
	return err
}
