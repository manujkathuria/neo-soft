package seed_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/manujkathuria/neo-soft/internal/seed"
	"github.com/pressly/goose/v3"
	"golang.org/x/crypto/bcrypt"
)

func TestRun(t *testing.T) {
	t.Run("initial showcase and password hashes", func(t *testing.T) {
		db, ctx := seedDatabase(t)
		config := validConfig()
		created, err := seed.Run(ctx, db, config)
		if err != nil || !created {
			t.Fatalf("initial seed = %v, %v", created, err)
		}
		counts := map[string]int{"users": 3, "tenants": 2, "tenant_memberships": 3, "roles": 4, "permissions": 11, "role_permissions": 26, "membership_roles": 3, "sessions": 0}
		for table, want := range counts {
			assertCount(t, ctx, db, table, want)
		}
		var marker int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM user_management.audit_logs WHERE action='seed:completed' AND scope='platform' AND tenant_id IS NULL AND target_type='seed'`).Scan(&marker); err != nil || marker != 1 {
			t.Fatalf("completion marker count = %d, %v", marker, err)
		}
		accounts := []struct {
			email, password string
			platform        bool
		}{
			{"platform.admin@example.com", config.PlatformAdminPassword, true},
			{"priya@example.com", config.PriyaPassword, false},
			{"rohan@example.com", config.RohanPassword, false},
		}
		for _, account := range accounts {
			var hash string
			var platform bool
			if err := db.QueryRowContext(ctx, `SELECT password_hash,is_platform_admin FROM user_management.users WHERE email=$1`, account.email).Scan(&hash, &platform); err != nil {
				t.Fatal(err)
			}
			if platform != account.platform {
				t.Errorf("unexpected platform flag for %s", account.email)
			}
			if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(account.password)); err != nil {
				t.Errorf("invalid bcrypt hash for %s: %v", account.email, err)
			}
		}
		rows, err := db.QueryContext(ctx, `SELECT t.code,r.name FROM user_management.users u JOIN user_management.tenant_memberships m ON m.user_id=u.id JOIN user_management.tenants t ON t.id=m.tenant_id JOIN user_management.membership_roles mr ON mr.tenant_id=m.tenant_id AND mr.membership_id=m.id JOIN user_management.roles r ON r.tenant_id=mr.tenant_id AND r.id=mr.role_id WHERE u.email='priya@example.com' ORDER BY t.code`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		actual := map[string]string{}
		for rows.Next() {
			var code, role string
			if err := rows.Scan(&code, &role); err != nil {
				t.Fatal(err)
			}
			actual[code] = role
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if len(actual) != 2 || actual["sahyadri-tech"] != "Admin" || actual["narmada-services"] != "Viewer" {
			t.Fatalf("Priya tenant roles = %v", actual)
		}
		var noAdmin int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM user_management.tenants t WHERE t.status='active' AND NOT EXISTS (SELECT 1 FROM user_management.tenant_memberships m JOIN user_management.membership_roles mr ON mr.tenant_id=m.tenant_id AND mr.membership_id=m.id JOIN user_management.roles r ON r.tenant_id=mr.tenant_id AND r.id=mr.role_id WHERE m.tenant_id=t.id AND m.deleted_at IS NULL AND r.is_admin)`).Scan(&noAdmin); err != nil || noAdmin != 0 {
			t.Fatalf("active tenants without admin = %d, %v", noAdmin, err)
		}
	})
	t.Run("rerun preserves changed data", func(t *testing.T) {
		db, ctx := seedDatabase(t)
		if _, err := seed.Run(ctx, db, validConfig()); err != nil {
			t.Fatal(err)
		}
		newHash, err := bcrypt.GenerateFromPassword([]byte("a-new-password-for-priya"), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE user_management.users SET password_hash=$1,name='Priya Updated',updated_at=now() WHERE email='priya@example.com'`, string(newHash)); err != nil {
			t.Fatal(err)
		}
		for _, stmt := range []string{
			`UPDATE user_management.roles SET name='Read Only',updated_at=now() WHERE name='Viewer'`,
			`DELETE FROM user_management.role_permissions WHERE role_id IN (SELECT id FROM user_management.roles WHERE name='Read Only')`,
			`DELETE FROM user_management.membership_roles WHERE role_id IN (SELECT id FROM user_management.roles WHERE name='Read Only')`,
			`UPDATE user_management.tenant_memberships SET deleted_at=now(),updated_at=now() WHERE tenant_id=(SELECT id FROM user_management.tenants WHERE code='narmada-services') AND user_id=(SELECT id FROM user_management.users WHERE email='priya@example.com')`,
			`UPDATE user_management.tenants SET status='suspended',permission_version=9,updated_at=now() WHERE code='narmada-services'`,
		} {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				t.Fatal(err)
			}
		}
		before := databaseSnapshot(t, ctx, db)
		changed := validConfig()
		changed.PriyaPassword = "different-valid-seed-password"
		created, err := seed.Run(ctx, db, changed)
		if err != nil || created {
			t.Fatalf("rerun = %v, %v", created, err)
		}
		if after := databaseSnapshot(t, ctx, db); after != before {
			t.Fatal("rerun changed existing records")
		}
	})
	t.Run("conflict rolls back all new data", func(t *testing.T) {
		db, ctx := seedDatabase(t)
		if _, err := db.ExecContext(ctx, `INSERT INTO user_management.tenants (id,name,code,status,updated_at) VALUES ('ffffffff-ffff-ffff-ffff-ffffffffffff','Existing Narmada','narmada-services','active',now())`); err != nil {
			t.Fatal(err)
		}
		before := databaseSnapshot(t, ctx, db)
		created, err := seed.Run(ctx, db, validConfig())
		if err == nil || created {
			t.Fatalf("conflicting seed = %v, %v", created, err)
		}
		if after := databaseSnapshot(t, ctx, db); after != before {
			t.Fatal("failed seed left partial data or modified the conflicting tenant")
		}
	})
	t.Run("existing email remains unchanged", func(t *testing.T) {
		db, ctx := seedDatabase(t)
		if _, err := db.ExecContext(ctx, `INSERT INTO user_management.users (id,name,email,password_hash,updated_at) VALUES ('ffffffff-ffff-ffff-ffff-ffffffffffff','Existing Priya','priya@example.com','existing-hash',now())`); err != nil {
			t.Fatal(err)
		}
		before := databaseSnapshot(t, ctx, db)
		created, err := seed.Run(ctx, db, validConfig())
		if err == nil || created {
			t.Fatalf("existing email seed = %v, %v", created, err)
		}
		if after := databaseSnapshot(t, ctx, db); after != before {
			t.Fatal("failed seed changed existing identity")
		}
	})
	t.Run("concurrent runs complete only once", func(t *testing.T) {
		db, ctx := seedDatabase(t)
		type result struct {
			created bool
			err     error
		}
		results := make(chan result, 2)
		start := make(chan struct{})
		var workers sync.WaitGroup
		for range 2 {
			workers.Add(1)
			go func() {
				defer workers.Done()
				<-start
				created, err := seed.Run(ctx, db, validConfig())
				results <- result{created, err}
			}()
		}
		close(start)
		workers.Wait()
		close(results)
		createdCount := 0
		for r := range results {
			if r.err != nil {
				t.Fatal(r.err)
			}
			if r.created {
				createdCount++
			}
		}
		if createdCount != 1 {
			t.Fatalf("successful initial runs = %d, want 1", createdCount)
		}
		assertCount(t, ctx, db, "users", 3)
		assertCount(t, ctx, db, "tenant_memberships", 3)
	})
	t.Run("invalid passwords do not write data", func(t *testing.T) {
		db, ctx := seedDatabase(t)
		before := databaseSnapshot(t, ctx, db)
		for _, password := range []string{"", "short", strings.Repeat("x", 73)} {
			config := validConfig()
			config.PriyaPassword = password
			created, err := seed.Run(ctx, db, config)
			if err == nil || created {
				t.Fatalf("invalid password seed = %v, %v", created, err)
			}
			if after := databaseSnapshot(t, ctx, db); after != before {
				t.Fatal("invalid config left partial data")
			}
		}
	})
}

func validConfig() seed.Config {
	return seed.Config{PlatformAdminPassword: "platform-admin-test-password", PriyaPassword: "priya-test-password", RohanPassword: "rohan-test-password"}
}

func seedDatabase(t *testing.T) (*sql.DB, context.Context) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run seed integration tests (requires CREATEDB)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { admin.Close() })
	name := fmt.Sprintf("neo_soft_seed_test_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(cleanupCtx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Errorf("clean up %s: %v", name, err)
		}
	})
	config.Database = name
	db := stdlib.OpenDB(*config)
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { db.Close() })
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA user_management"); err != nil {
		t.Fatal(err)
	}
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetTableName("user_management.goose_db_version")
	if err := goose.UpContext(ctx, db, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	return db, ctx
}

func assertCount(t *testing.T, ctx context.Context, db *sql.DB, table string, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM user_management."+pgx.Identifier{table}.Sanitize()).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("%s count = %d, want %d", table, got, want)
	}
}

func databaseSnapshot(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	var snapshot strings.Builder
	for _, table := range []string{"users", "tenants", "tenant_memberships", "roles", "permissions", "role_permissions", "membership_roles", "sessions", "audit_logs"} {
		var data string
		query := "SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb)::text FROM user_management." + pgx.Identifier{table}.Sanitize() + " t"
		if err := db.QueryRowContext(ctx, query).Scan(&data); err != nil {
			t.Fatal(err)
		}
		snapshot.WriteString(table + ":" + data + "\n")
	}
	return snapshot.String()
}
