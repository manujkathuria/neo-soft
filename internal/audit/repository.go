package audit

import (
	"context"
	"database/sql"
	"strconv"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) list(ctx context.Context, scope, tenant string, f Filter) (Page, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return Page{}, err
	}
	defer tx.Rollback()

	query := " FROM user_management.audit_logs WHERE scope='platform' AND tenant_id IS NULL"
	var args []any
	if scope == "tenant" {
		query = " FROM user_management.audit_logs WHERE scope='tenant' AND tenant_id=$1"
		args = append(args, tenant)
	}
	add := func(predicate string, value any) {
		args = append(args, value)
		query += " AND " + predicate + param(len(args))
	}
	if f.ActorID != "" {
		add("actor_user_id=", f.ActorID)
	}
	if f.Action != "" {
		add("action=", f.Action)
	}
	if f.TargetType != "" {
		add("target_type=", f.TargetType)
	}
	if f.TargetID != "" {
		add("target_id=", f.TargetID)
	}
	if f.From != nil {
		add("created_at>=", *f.From)
	}
	if f.To != nil {
		add("created_at<", *f.To)
	}

	page := Page{Items: make([]Event, 0), Limit: f.Limit, Offset: f.Offset}
	if err := tx.QueryRowContext(ctx, "SELECT count(*)"+query, args...).Scan(&page.Total); err != nil {
		return Page{}, err
	}
	pagination := " ORDER BY created_at DESC,id DESC LIMIT " + param(len(args)+1) + " OFFSET " + param(len(args)+2)
	rows, err := tx.QueryContext(ctx, `SELECT id,scope,tenant_id,actor_user_id,action,target_type,target_id,details,created_at`+
		query+pagination, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.Scope, &event.TenantID, &event.ActorID, &event.Action, &event.TargetType,
			&event.TargetID, &event.Details, &event.CreatedAt); err != nil {
			return Page{}, err
		}
		page.Items = append(page.Items, event)
	}
	return page, rows.Err()
}

func param(n int) string { return "$" + strconv.Itoa(n) }
