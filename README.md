# NeoSOFT user management

Multi-tenant user management backend in Go and PostgreSQL. Implementation is in progress; the current code provides schema migrations and database constraint tests. Seed data, REST endpoints, and Docker Compose follow separately.

## Local database setup

Requires Go 1.27.1+ and PostgreSQL 16+. Goose v3.30.2 and pgx v5.13.0 are pinned in go.mod; no global Goose installation is needed.

Run from the repository root. A local administrator provisions the database roles once; the application never uses that administrator connection.

```sh
# Once, if the database does not exist:
createdb neo_soft

# Copy the template, supply distinct random passwords and matching connection URLs.
cp .env.example .env.local
chmod 600 .env.local
# Edit .env.local, then load it without printing the credentials:
set -a
. ./.env.local
set +a

# Local database administrator, using the Homebrew Unix socket:
psql -X -d neo_soft -v ON_ERROR_STOP=1 -f scripts/db/bootstrap_roles.sql

# Migration account owns the schema and tables:
DATABASE_URL="$MIGRATOR_DATABASE_URL" GOWORK=off go run ./cmd/migrate up
DATABASE_URL="$MIGRATOR_DATABASE_URL" GOWORK=off go run ./cmd/migrate status

# Administrator applies explicit per-table application grants:
psql -X -d neo_soft -v ON_ERROR_STOP=1 -f scripts/db/app_privileges.sql
```

The two login roles are neo_soft_migrator and neo_soft_app. Neither is a superuser or can create databases or roles. The migrator owns user_management. The app has schema USAGE and explicit table/column grants, without DDL or Goose-history access. Permissions are read-only; audit logs allow SELECT and INSERT only. Global user email and platform-admin status cannot be updated by the app database role. Passwords are stored as SCRAM verifiers; server authentication policy is controlled separately by pg_hba.conf.

The bootstrap revokes PUBLIC database access and PUBLIC schema creation in this project database. Your local database administrator retains ownership. Roles are cluster-wide and dedicated to this project. Re-running bootstrap reapplies the passwords supplied in the environment. New tables require explicit grants after migration; there are no blanket default table grants. Rerun app_privileges.sql after rollback/reapplication. Use APP_DATABASE_URL only for the future runtime, never MIGRATOR_DATABASE_URL.

Local credentials are ignored by Git; this setup generates no application-user seed data.

For password enforcement, locate the server configuration with SHOW hba_file, back it up, and place the rules in [scripts/db/pg_hba.conf.example](scripts/db/pg_hba.conf.example) before broader trust rules. Reload with SELECT pg_reload_conf() and check pg_hba_file_rules for errors. These rules cover only neo_soft and its two service accounts on Unix socket and loopback connections; other database and administrator rules remain unchanged. Provisioning roles does not itself edit the shared server configuration.

The local Mac installation now has these project-specific SCRAM rules. Both accounts have been checked over Unix socket, IPv4, and IPv6: valid passwords succeed and invalid passwords fail. Remote access and transport security require separate deployment configuration.

For another installation, supply its PostgreSQL connection string through DATABASE_URL. Keep credentials out of source control.

Migrations are SQL files under migrations/, applied transactionally by Goose. Add new versioned files for future schema changes rather than editing migrations already shared with others. The initial migration creates nine application tables plus Goose's version-tracking table, all in the dedicated user_management schema. The administrator bootstrap creates that schema before running Goose; migrations use explicitly qualified table names and do not depend on search_path. Rollback retains the namespace and Goose version history. It does not create sample users or passwords.

Rollback removes the latest migration's tables and their data. Use only with a disposable database:

```sh
DATABASE_URL='postgres:///your_disposable_database?host=/tmp' GOWORK=off go run ./cmd/migrate down
```

## Checks

```sh
GOWORK=off go vet ./...
GOWORK=off go test ./...
TEST_DATABASE_URL='postgres:///postgres?host=/tmp' GOWORK=off go test -v ./migrations
```

Integration tests require a PostgreSQL role with CREATEDB. They create a uniquely named disposable database, test constraints and migration rollback/reapplication, then drop that database. They do not migrate or erase the database in TEST_DATABASE_URL. Without that variable, integration tests explicitly skip. Privilege checks also require the two service roles to have been bootstrapped; they use SET ROLE only inside the disposable test database and otherwise explicitly skip.

Last-administrator protection, permission-version updates, soft-deletion cleanup, and credential/session concurrency are service transaction rules described in the design. Foreign keys alone do not implement those behaviors; their application tests follow with those services.

## Navigation

- cmd/migrate/: migration command and connection lifecycle.
- migrations/: versioned SQL and PostgreSQL integration tests.
- [Discovery](docs/discovery/discovery.md): agreed behavior and scope.
- [Architecture](docs/design/backend-design.md), [API design](docs/design/api-design.md), and [schema / ER diagram](docs/design/database-schema.md).
