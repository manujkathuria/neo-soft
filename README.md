# NeoSOFT User Management

A multi-tenant REST API built with Go, Echo, and PostgreSQL. It supports tenant and platform authentication, member and role management, and scoped audit logs.

## What the project demonstrates

- Tenant and platform login, refresh token rotation, and session revocation.
- Shared user identities with tenant-specific memberships, roles, and permissions.
- Platform tenant provisioning, self-service profiles, and scoped audit history.

## Quick start

From the repository root, with Docker Compose and OpenSSL installed:

```sh
sh scripts/compose-env.sh
docker compose --env-file .env.compose up --build -d
```

Compose starts PostgreSQL and runs a one-time setup service. That service provisions the database roles, applies Goose migrations, and loads the demo data. The API starts after setup succeeds and connects using the restricted runtime role. Open [Swagger UI](http://127.0.0.1:8080/docs/) to try it. Check [readiness](http://127.0.0.1:8080/readyz) if startup is still in progress.

## Try the API

Use **Try it out** on a login endpoint. Find the password in the generated `.env.compose` file.

| Login endpoint | Email | Password variable | Tenant code |
|---|---|---|---|
| `POST /api/v1/auth/tenant/login` | `priya@example.com` | `SEED_PRIYA_PASSWORD` | `sahyadri-tech` or `narmada-services` |
| `POST /api/v1/auth/platform/login` | `platform.admin@example.com` | `SEED_PLATFORM_ADMIN_PASSWORD` | Omit |

Paste the returned `access_token` into Swagger's **Authorize** dialog under the matching scheme. Use `tenantBearer` for `GET /api/v1/tenant/memberships` or `platformBearer` for `GET /api/v1/platform/tenants`.

### Suggested walkthrough

1. Sign in as Priya with `sahyadri-tech`. Call `GET /api/v1/auth/me` and `GET /api/v1/tenant/memberships` to see her profile and that tenant's members.
2. Sign in again with `narmada-services` and replace the tenant token in Swagger. Priya uses the same account but has the Viewer role here. Listing memberships succeeds, while `GET /api/v1/tenant/audit-logs` returns `403`.
3. Sign in as the platform administrator. Call `GET /api/v1/platform/tenants` to see both organizations. Calling it with a tenant token returns `401`.

## Manage the Compose stack

To check startup or diagnose a setup failure:

```sh
docker compose --env-file .env.compose ps -a
docker compose --env-file .env.compose logs setup
```

The setup container exits after successful initialization. If port 8080 is occupied, start with `NEO_SOFT_PORT=8081 docker compose --env-file .env.compose up --build -d` and open `http://127.0.0.1:8081/docs/`.

Stop the stack with `docker compose --env-file .env.compose down`. This keeps the database volume. Keep `.env.compose` for future runs with that volume. For a fresh demo, add `-v` to the stop command to delete the database volume and its data.

## Project layout

| Path | Contents |
|---|---|
| `cmd/api` | Server startup, database pool, and dependency wiring |
| `internal/` | HTTP routing and domain handlers, services, and repositories |
| `migrations/` | Versioned SQL and PostgreSQL integration tests |
| `docker/` | Compose initialization and Swagger UI configuration |

## Assessment deliverables

- [Design summary](docs/design/design-summary.md) and [database ER diagram](docs/design/database-schema.md#entity-relationships)
- [OpenAPI spec](openapi.yaml)
- [Database migrations](migrations/) and [demo seed data](internal/seed/)
- [Unit tests](internal/auth/auth_test.go), [PostgreSQL integration tests](migrations/schema_test.go), and [GitHub CI workflow](.github/workflows/ci.yml)
