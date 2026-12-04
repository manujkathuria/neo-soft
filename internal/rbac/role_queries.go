package rbac

import (
	"context"
	"database/sql"
	"errors"
)

type scanner interface{ Scan(...any) error }

const roleColumns = "id,name,is_admin,created_at,updated_at"

func scanRole(row scanner) (Role, error) {
	var role Role
	err := row.Scan(&role.ID, &role.Name, &role.IsAdmin, &role.CreatedAt, &role.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Role{}, ErrNotFound
	}
	return role, err
}

func scanPermission(row scanner) (Permission, error) {
	var permission Permission
	err := row.Scan(&permission.ID, &permission.Code, &permission.Description)
	return permission, err
}

func (r *Repository) ListRoles(ctx context.Context, tenant string, q ListQuery) (Page[Role], error) {
	const base = ` FROM user_management.roles WHERE tenant_id=$1 AND ($2='' OR lower(name)=lower($2))`
	return queryPage(ctx, r.db, q, "SELECT count(*)"+base,
		"SELECT "+roleColumns+base+" ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $4",
		[]any{tenant, q.Name}, scanRole)
}

func (r *Repository) ListCatalog(ctx context.Context, q ListQuery) (Page[Permission], error) {
	const base = " FROM user_management.permissions"
	return queryPage(ctx, r.db, q, "SELECT count(*)"+base,
		"SELECT id,code,description"+base+" ORDER BY created_at DESC,id DESC LIMIT $1 OFFSET $2",
		nil, scanPermission)
}

func queryPage[T any](ctx context.Context, db *sql.DB, q ListQuery, countSQL, listSQL string, args []any, scan func(scanner) (T, error)) (Page[T], error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return Page[T]{}, err
	}
	defer tx.Rollback()
	page := Page[T]{Items: make([]T, 0), Limit: q.Limit, Offset: q.Offset}
	if err := tx.QueryRowContext(ctx, countSQL, args...).Scan(&page.Total); err != nil {
		return Page[T]{}, err
	}
	rows, err := tx.QueryContext(ctx, listSQL, append(args, q.Limit, q.Offset)...)
	if err != nil {
		return Page[T]{}, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return Page[T]{}, err
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

func (r *Repository) GetRole(ctx context.Context, tenant, id string) (RoleDetail, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return RoleDetail{}, err
	}
	defer tx.Rollback()
	role, err := scanRole(tx.QueryRowContext(ctx, "SELECT "+roleColumns+" FROM user_management.roles WHERE tenant_id=$1 AND id=$2", tenant, id))
	if err != nil {
		return RoleDetail{}, err
	}
	result := RoleDetail{Role: role, Permissions: make([]Permission, 0)}
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.code,p.description FROM user_management.role_permissions rp
		JOIN user_management.permissions p ON p.id=rp.permission_id WHERE rp.tenant_id=$1 AND rp.role_id=$2 ORDER BY p.code`, tenant, id)
	if err != nil {
		return RoleDetail{}, err
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanPermission(rows)
		if err != nil {
			return RoleDetail{}, err
		}
		result.Permissions = append(result.Permissions, p)
	}
	return result, rows.Err()
}
