package memberships

import (
	"context"
	"database/sql"
	"strconv"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) List(ctx context.Context, tenantID string, filter Filter) (Page, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return Page{}, err
	}
	defer tx.Rollback()

	const base = ` FROM user_management.tenant_memberships m
		JOIN user_management.users u ON u.id=m.user_id
		WHERE m.tenant_id=$1 AND m.deleted_at IS NULL`
	query := base
	args := []any{tenantID}
	if filter.RoleID != "" {
		var exists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM user_management.roles WHERE tenant_id=$1 AND id=$2
		)`, tenantID, filter.RoleID).Scan(&exists)
		if err != nil {
			return Page{}, err
		}
		if !exists {
			return Page{}, ErrRoleNotFound
		}
	}

	if filter.Email != "" {
		query += " AND u.email=$2"
		args = append(args, filter.Email)
	}
	if filter.RoleID != "" {
		query += ` AND EXISTS (
			SELECT 1 FROM user_management.membership_roles mr
			WHERE mr.tenant_id=m.tenant_id AND mr.membership_id=m.id AND mr.role_id=` + placeholder(len(args)+1) + ")"
		args = append(args, filter.RoleID)
	}

	page := Page{Items: make([]Member, 0), Limit: filter.Limit, Offset: filter.Offset}
	if err := tx.QueryRowContext(ctx, "SELECT count(*)"+query, args...).Scan(&page.Total); err != nil {
		return Page{}, err
	}

	pagination := " ORDER BY m.created_at DESC,m.id DESC LIMIT " + placeholder(len(args)+1) + " OFFSET " + placeholder(len(args)+2)
	rows, err := tx.QueryContext(ctx, "SELECT m.id,u.id,u.name,u.email,m.created_at"+query+pagination,
		append(args, filter.Limit, filter.Offset)...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var member Member
		if err := rows.Scan(&member.ID, &member.UserID, &member.Name, &member.Email, &member.CreatedAt); err != nil {
			return Page{}, err
		}
		page.Items = append(page.Items, member)
	}
	return page, rows.Err()
}

func placeholder(position int) string { return "$" + strconv.Itoa(position) }
