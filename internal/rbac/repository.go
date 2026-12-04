package rbac

import (
	"context"
	"database/sql"
	"errors"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) permissions(ctx context.Context, tenantID, userID string, cached func(permissionKey) (cacheEntry, bool)) (permissionKey, cacheEntry, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return permissionKey{}, cacheEntry{}, err
	}
	defer tx.Rollback()

	key := permissionKey{tenantID: tenantID}
	err = tx.QueryRowContext(ctx, `SELECT m.id, t.permission_version
		FROM user_management.tenant_memberships m
		JOIN user_management.tenants t ON t.id=m.tenant_id
		WHERE m.tenant_id=$1 AND m.user_id=$2 AND m.deleted_at IS NULL AND t.status='active'`,
		tenantID, userID).Scan(&key.membershipID, &key.version)
	if errors.Is(err, sql.ErrNoRows) {
		return key, cacheEntry{}, nil
	}
	if err != nil {
		return key, cacheEntry{}, err
	}
	if entry, ok := cached(key); ok {
		return key, entry, nil
	}

	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT p.code
		FROM user_management.membership_roles mr
		JOIN user_management.role_permissions rp ON rp.tenant_id=mr.tenant_id AND rp.role_id=mr.role_id
		JOIN user_management.permissions p ON p.id=rp.permission_id
		WHERE mr.tenant_id=$1 AND mr.membership_id=$2`, tenantID, key.membershipID)
	if err != nil {
		return key, cacheEntry{}, err
	}
	defer rows.Close()

	entry := cacheEntry{codes: make(map[string]struct{})}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return key, cacheEntry{}, err
		}
		entry.codes[code] = struct{}{}
	}
	return key, entry, rows.Err()
}
