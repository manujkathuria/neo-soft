package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// The configured database is only used to create an isolated disposable database.
func TestSchema(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for PostgreSQL integration tests (requires CREATEDB)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { admin.Close() })
	name := fmt.Sprintf("neo_soft_migration_test_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.ExecContext(cleanupCtx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Errorf("clean up disposable database %s: %v", name, err)
		}
	})
	config.Database = name
	db := stdlib.OpenDB(*config)
	defer db.Close()
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS user_management"); err != nil {
		t.Fatal(err)
	}
	goose.SetTableName("user_management.goose_db_version")
	if err := goose.UpContext(ctx, db, "."); err != nil {
		t.Fatal(err)
	}
	var publicTables int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Scan(&publicTables); err != nil || publicTables != 0 {
		t.Fatalf("expected no tables in public, got %d: %v", publicTables, err)
	}
	t.Run("constraints", func(t *testing.T) { checkConstraints(t, ctx, db) })
	if err := goose.DownContext(ctx, db, "."); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema='user_management' AND table_name <> 'goose_db_version'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("rollback left %d tables: %v", count, err)
	}
	if err := goose.UpContext(ctx, db, "."); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema='user_management' AND table_name <> 'goose_db_version'").Scan(&count); err != nil || count != 9 {
		t.Fatalf("expected nine tables after reapply, got %d: %v", count, err)
	}
	if err := goose.UpContext(ctx, db, "."); err != nil {
		t.Fatalf("repeated up must be a no-op: %v", err)
	}
	t.Run("database privileges", func(t *testing.T) { checkPrivileges(t, ctx, db) })
	t.Run("tenant login eligibility", func(t *testing.T) { checkLoginEligibility(t, ctx, db) })
}

func checkPrivileges(t *testing.T, ctx context.Context, db *sql.DB) {
	var rolesExist bool
	if err := db.QueryRowContext(ctx, "SELECT count(*) = 2 FROM pg_roles WHERE rolname IN ('neo_soft_app','neo_soft_migrator')").Scan(&rolesExist); err != nil {
		t.Fatal(err)
	}
	if !rolesExist {
		t.Skip("bootstrap the service roles to run privilege integration checks")
	}
	grants, err := os.ReadFile("../scripts/db/app_privileges.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, string(grants)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "ALTER SCHEMA user_management OWNER TO neo_soft_migrator; GRANT USAGE ON SCHEMA user_management TO neo_soft_app"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SET LOCAL ROLE neo_soft_app"); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO user_management.users (id,name,email,password_hash,updated_at) VALUES ('00000000-0000-0000-0000-000000000001','Priya','priya@example.com','test-hash',now())`,
		`UPDATE user_management.users SET name='Priya Sharma', updated_at=now()`,
		`SELECT name FROM user_management.users`,
		`INSERT INTO user_management.audit_logs (id,scope,action,target_type) VALUES ('00000000-0000-0000-0000-000000000061','platform','login:failed','authentication')`,
		`SELECT action FROM user_management.audit_logs`,
		`SELECT code FROM user_management.permissions`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	for _, stmt := range []string{
		`CREATE TABLE user_management.forbidden (id integer)`,
		`ALTER TABLE user_management.users ADD COLUMN forbidden integer`,
		`UPDATE user_management.audit_logs SET action='tampered'`,
		`DELETE FROM user_management.audit_logs`,
		`TRUNCATE user_management.audit_logs`,
		`SELECT * FROM user_management.goose_db_version`,
		`UPDATE user_management.permissions SET description='tampered'`,
		`UPDATE user_management.users SET is_platform_admin=true`,
		`UPDATE user_management.users SET email='changed@example.com'`,
		`DELETE FROM user_management.users`,
	} {
		if _, err := tx.ExecContext(ctx, "SAVEPOINT denied_operation"); err != nil {
			t.Fatal(err)
		}
		_, err := tx.ExecContext(ctx, stmt)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("expected insufficient privilege for %s, got %v", stmt, err)
		}
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT denied_operation"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL ROLE neo_soft_migrator; CREATE TABLE user_management.migrator_check (id integer); DROP TABLE user_management.migrator_check"); err != nil {
		t.Fatalf("migrator must be able to perform schema changes: %v", err)
	}
}

func checkConstraints(t *testing.T, ctx context.Context, db *sql.DB) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	fixtures := []string{
		`INSERT INTO user_management.users (id,name,email,password_hash,updated_at) VALUES ('00000000-0000-0000-0000-000000000001','Priya','priya@example.com','test-hash',now())`,
		`INSERT INTO user_management.tenants (id,name,code,status,updated_at) VALUES ('00000000-0000-0000-0000-000000000011','Sahyadri','sahyadri','active',now()), ('00000000-0000-0000-0000-000000000012','Narmada','narmada','active',now())`,
		`INSERT INTO user_management.tenant_memberships (id,tenant_id,user_id,updated_at) VALUES ('00000000-0000-0000-0000-000000000021','00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000001',now())`,
		`INSERT INTO user_management.roles (id,tenant_id,name,updated_at) VALUES ('00000000-0000-0000-0000-000000000031','00000000-0000-0000-0000-000000000011','Viewer',now()), ('00000000-0000-0000-0000-000000000032','00000000-0000-0000-0000-000000000012','Viewer',now())`,
		`INSERT INTO user_management.permissions (id,code,description) VALUES ('00000000-0000-0000-0000-000000000041','user:read','Read members')`,
		`INSERT INTO user_management.role_permissions (tenant_id,role_id,permission_id) VALUES ('00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000031','00000000-0000-0000-0000-000000000041')`,
		`INSERT INTO user_management.membership_roles (tenant_id,membership_id,role_id) VALUES ('00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000021','00000000-0000-0000-0000-000000000031')`,
		`INSERT INTO user_management.sessions (id,user_id,scope,tenant_id,refresh_token_hash,expires_at,updated_at) VALUES ('00000000-0000-0000-0000-000000000051','00000000-0000-0000-0000-000000000001','tenant','00000000-0000-0000-0000-000000000011','hash',now()+interval '7 days',now())`,
		`INSERT INTO user_management.audit_logs (id,scope,action,target_type) VALUES ('00000000-0000-0000-0000-000000000061','platform','login:failed','authentication')`,
	}
	for _, stmt := range fixtures {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct{ name, statement, code string }{
		{"email uniqueness", `INSERT INTO user_management.users (id,name,email,password_hash,updated_at) VALUES ('00000000-0000-0000-0000-000000000002','Other','priya@example.com','hash',now())`, "23505"},
		{"normalized email", `UPDATE user_management.users SET email='Priya@example.com'`, "23514"},
		{"tenant code", `UPDATE user_management.tenants SET code='Bad Code'`, "23514"},
		{"tenant status", `UPDATE user_management.tenants SET status='unknown'`, "23514"},
		{"permission version", `UPDATE user_management.tenants SET permission_version=0`, "23514"},
		{"duplicate membership", `INSERT INTO user_management.tenant_memberships (id,tenant_id,user_id,updated_at) SELECT '00000000-0000-0000-0000-000000000022',tenant_id,user_id,now() FROM user_management.tenant_memberships`, "23505"},
		{"case insensitive role", `INSERT INTO user_management.roles (id,tenant_id,name,updated_at) VALUES ('00000000-0000-0000-0000-000000000033','00000000-0000-0000-0000-000000000011','viewer',now())`, "23505"},
		{"cross tenant role", `UPDATE user_management.membership_roles SET role_id='00000000-0000-0000-0000-000000000032'`, "23503"},
		{"cross tenant membership", `UPDATE user_management.membership_roles SET tenant_id='00000000-0000-0000-0000-000000000012',role_id='00000000-0000-0000-0000-000000000032'`, "23503"},
		{"cross tenant permission mapping", `UPDATE user_management.role_permissions SET tenant_id='00000000-0000-0000-0000-000000000012'`, "23503"},
		{"assigned role deletion", `DELETE FROM user_management.roles WHERE id='00000000-0000-0000-0000-000000000031'`, "23503"},
		{"referenced user deletion", `DELETE FROM user_management.users`, "23503"},
		{"session scope", `UPDATE user_management.sessions SET scope='platform'`, "23514"},
		{"session expiry", `UPDATE user_management.sessions SET expires_at=created_at`, "23514"},
		{"session membership", `UPDATE user_management.sessions SET tenant_id='00000000-0000-0000-0000-000000000012'`, "23503"},
		{"audit scope", `UPDATE user_management.audit_logs SET scope='tenant'`, "23514"},
		{"audit object", `UPDATE user_management.audit_logs SET details='[]'`, "23514"},
		{"permission format", `UPDATE user_management.permissions SET code='invalid'`, "23514"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tx.ExecContext(ctx, "SAVEPOINT constraint_case"); err != nil {
				t.Fatal(err)
			}
			_, err := tx.ExecContext(ctx, tc.statement)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tc.code {
				t.Errorf("expected SQLSTATE %s, got %v", tc.code, err)
			}
			if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT constraint_case"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
