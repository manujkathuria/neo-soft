# NeoSOFT user management

Multi-tenant user management backend in Go and PostgreSQL. The API covers tenant and platform authentication, tenant management, memberships, RBAC, self-service profiles, and scoped audit logs.

Read the [assessment design summary](docs/design/design-summary.md) for the architecture, security model, and trade-offs.

## Run the showcase with Docker Compose

Requires Docker Engine with the Compose plugin and OpenSSL. From a fresh checkout:

```sh
sh scripts/compose-env.sh
docker compose --env-file .env.compose up --build -d
curl --fail http://127.0.0.1:8080/readyz
```

Open [Swagger UI](http://127.0.0.1:8080/docs/) to call the API. The generated `.env.compose` holds the showcase passwords. Compose starts PostgreSQL, then a one-time service provisions the database accounts, migrates, applies app grants, and seeds the database. The API starts after setup succeeds and connects as `neo_soft_app`.

| Login endpoint | Email | Password variable | Tenant code |
|---|---|---|---|
| `/api/v1/auth/tenant/login` | priya@example.com | `SEED_PRIYA_PASSWORD` | `sahyadri-tech` or `narmada-services` |
| `/api/v1/auth/platform/login` | platform.admin@example.com | `SEED_PLATFORM_ADMIN_PASSWORD` | Omit |

In Swagger UI, use **Try it out** on the relevant login operation. Copy the returned `access_token` into **Authorize** under `tenantBearer` or `platformBearer`. Swagger adds the Bearer prefix. Try `GET /api/v1/tenant/memberships` or `GET /api/v1/platform/tenants` to confirm the scope.

The API and Swagger UI share a loopback port. If 8080 is in use, set `NEO_SOFT_PORT` when starting Compose. For a remote VM, forward the chosen port through SSH, for example `ssh -N -L 8080:127.0.0.1:18080 user@vm` for a stack started with `NEO_SOFT_PORT=18080`.

```sh
docker compose --env-file .env.compose ps -a
docker compose --env-file .env.compose logs setup
docker compose --env-file .env.compose down
```

`down` preserves database data in the named volume. Keep `.env.compose` with that volume so PostgreSQL retains its original administrator credentials. For a disposable showcase reset, `down -v` deletes the database volume and all its data.

## Run the API

After local database setup, export `APP_DATABASE_URL` and `AUTH_JWT_KEY` from `.env.local` and start the server from the repository root with `go run ./cmd/api`.

- `GET http://127.0.0.1:8080/healthz` returns HTTP 200 when the HTTP server is alive.
- `GET http://127.0.0.1:8080/readyz` returns HTTP 200 when PostgreSQL responds or HTTP 503 when it is unavailable.

`API_ADDR` defaults to `127.0.0.1:8080`. SIGINT and SIGTERM allow up to 10 seconds for HTTP requests to drain before the database pool closes.

`cmd/api` wires dependencies and manages startup and shutdown. `internal/httpapi` registers routes. Endpoint handlers live in their domain packages, starting with `internal/health`. For business endpoints, handlers call services and services use repository interfaces defined by their consumers. Handlers pass the request context through to downstream work.

Generate a local signing key with `openssl rand -base64 32` and store it in `.env.local` as `AUTH_JWT_KEY`.

`POST /api/v1/auth/tenant/login` accepts JSON with `email`, `password`, and `tenant_code`. A successful login returns a 15-minute access JWT and a refresh token associated with a seven-day session. Keep both tokens private. Priya can use either seeded tenant code with her seed password.

`POST /api/v1/auth/platform/login` accepts `email` and `password` for a platform administrator and returns platform-scoped tokens. Both session scopes use the refresh and logout endpoints.

Send the current refresh token to `POST /api/v1/auth/refresh` as JSON. Replace your stored tokens with the response. The old refresh token is invalid after rotation. Send the access JWT as an Authorization bearer token to `POST /api/v1/auth/logout` to revoke the session.

The [OpenAPI spec](openapi.yaml) describes the available endpoints and their responses.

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

The bootstrap revokes PUBLIC database access and PUBLIC schema creation in this project database. Your local database administrator retains ownership. Roles are cluster-wide and dedicated to this project. Re-running bootstrap reapplies the passwords supplied in the environment. New tables require explicit grants after migration; there are no blanket default table grants. Rerun app_privileges.sql after rollback/reapplication. Use APP_DATABASE_URL for the API runtime and MIGRATOR_DATABASE_URL for migrations and seeds.

Local credentials are ignored by Git; this setup generates no application-user seed data.

For password enforcement, locate the server configuration with SHOW hba_file, back it up, and place the rules in [scripts/db/pg_hba.conf.example](scripts/db/pg_hba.conf.example) before broader trust rules. Reload with SELECT pg_reload_conf() and check pg_hba_file_rules for errors. These rules cover only neo_soft and its two service accounts on Unix socket and loopback connections; other database and administrator rules remain unchanged. Provisioning roles does not itself edit the shared server configuration.

The Compose database requires SCRAM for network connections. For a native installation, verify that the matching rules require a password.

For another installation, supply its PostgreSQL connection string through DATABASE_URL. Keep credentials out of source control.

Migrations are SQL files under migrations/, applied transactionally by Goose. Add new versioned files for future schema changes rather than editing migrations already shared with others. The initial migration creates nine application tables plus Goose's version-tracking table, all in the dedicated user_management schema. The administrator bootstrap creates that schema before running Goose; migrations use explicitly qualified table names and do not depend on search_path. Rollback retains the namespace and Goose version history. It does not create sample users or passwords.

Rollback removes the latest migration's tables and their data. Use only with a disposable database:

```sh
DATABASE_URL='postgres:///your_disposable_database?host=/tmp' GOWORK=off go run ./cmd/migrate down
```

## Showcase seed data

After migrations and role setup, supply SEED_PLATFORM_ADMIN_PASSWORD, SEED_PRIYA_PASSWORD, and SEED_ROHAN_PASSWORD through your ignored .env.local (12–72 bytes each). Then run with the migrator connection:

```sh
set -a
. ./.env.local
set +a
DATABASE_URL="$MIGRATOR_DATABASE_URL" GOWORK=off go run ./cmd/seed
```

| Person | Email | Access |
|---|---|---|
| Arun Deshmukh | platform.admin@example.com | Platform administrator; no tenant membership |
| Priya Sharma | priya@example.com | Admin in sahyadri-tech; Viewer in narmada-services |
| Rohan Patil | rohan@example.com | Admin in narmada-services |

The active organizations are Sahyadri Technologies (sahyadri-tech) and Narmada Services (narmada-services). Each has Admin and Viewer roles. Admin receives all 11 tenant permissions; Viewer receives user:read and role:read. Permissions follow the schema design catalog. Passwords use bcrypt at its default cost and are never printed. These are showcase email addresses, not real accounts.

Seed v1 runs in one transaction, serialized by a database advisory lock. It writes a seed:completed platform audit event as its version marker. Subsequent runs return without writing—even after users change their profiles/passwords, role mappings, assignments, or membership state. It is bootstrap data, not a reconciliation tool. Changing seed password environment values does not reset existing accounts. Do not remove the completion event to force a rerun.

Before first completion, any conflicting identity, tenant code, permission, or fixture ID aborts and rolls back the entire seed. It never adopts or overwrites pre-existing records. Resolve conflicts explicitly rather than deleting application data. Future seed versions require a separate version and marker. No sessions are created by seeding; login endpoints follow separately.

## Checks

```sh
GOWORK=off go vet ./...
make test
TEST_DATABASE_URL='postgres:///postgres?host=/tmp' GOWORK=off go test -v ./...
```

Integration tests require a PostgreSQL role with CREATEDB. They create a uniquely named disposable database, test constraints, seed behavior, and migration rollback/reapplication, then drop that database. They do not migrate or erase the database in TEST_DATABASE_URL. Without that variable, integration tests explicitly skip. Privilege checks also require the two service roles to have been bootstrapped; they use SET ROLE only inside the disposable test database and otherwise explicitly skip.

Last-administrator protection, permission-version updates, soft-deletion cleanup, and credential/session concurrency are service transaction rules described in the design. Foreign keys alone do not implement those behaviors; their application tests follow with those services.

## Navigation

- cmd/migrate/: migration command and connection lifecycle.
- migrations/: versioned SQL and PostgreSQL integration tests.
- cmd/seed/ and internal/seed/: seed command, dataset transaction, and integration tests.
- [Discovery](docs/discovery/discovery.md): agreed behavior and scope.
- [Architecture](docs/design/backend-design.md), [API design](docs/design/api-design.md), and [schema / ER diagram](docs/design/database-schema.md).
