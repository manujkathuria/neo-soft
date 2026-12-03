# Backend architecture

Design baseline from our discussions. See [discovery](../discovery/discovery.md) for scope and [API design](api-design.md) for endpoints and response conventions.

## Architecture

A modular monolith exposes a JSON REST API. One application and PostgreSQL run as separate containers through Docker Compose. Application modules share the database while owning their behavior and persistence queries.

Protected request flow:

```text
Client → Authentication → Authorization → Handler → Service → Repository → PostgreSQL
```

- Authentication validates token scope and current access eligibility.
- Authorization checks required permissions in the token's tenant, reflecting access changes on the next request.
- Handlers validate HTTP input and format consistent responses.
- Services enforce business rules and coordinate database transactions.
- Repositories execute queries with explicit tenant scope for tenant-owned data.
- Business behavior does not depend on HTTP handlers. Transactional changes and their audit records commit together.

## Module ownership

| Module | Responsibility |
|---|---|
| Tenants | Organization lifecycle and provisioning the first administrator |
| Users | Global identity, self-service profile changes, and tenant memberships |
| Authentication | Tenant/platform login, password verification, tokens, refresh, and logout |
| RBAC | Tenant roles, permission mappings, role assignments, and permission checks |
| Audit | Activity recording and scoped audit queries |

Platform administration is an API boundary using platform-scoped tokens; its operations delegate to the relevant modules.

Services coordinate cross-module operations through explicit dependencies. Modules do not call one another's HTTP handlers. Detailed interfaces and transaction ownership will follow the agreed workflows rather than an empty package template.

## Data model

| Table | Purpose and constraints |
|---|---|
| users | Global identity: name, unique immutable email, password hash, is_platform_admin flag |
| tenants | Organization name, unique code, active/suspended status |
| tenant_memberships | Links a user to a tenant; stores soft-deletion state; unique (tenant_id, user_id) |

Deleting a membership does not delete the global user or memberships in other tenants. Restoring deleted memberships is outside the initial scope.

Platform administrator status is separate from tenant roles. The is_platform_admin flag gates platform login and platform APIs; it does not grant tenant access. It is not editable through profile or tenant-user APIs.

### Roles and permissions

| Table | Purpose and constraints |
|---|---|
| roles | Tenant-owned roles; name unique within a tenant |
| permissions | Global seeded catalog; unique resource:action code |
| role_permissions | Maps permissions to roles; each mapping is unique |
| membership_roles | Assigns multiple roles to a membership; each assignment is unique |

Tenant-aware foreign keys enforce that a membership and its assigned role belong to the same tenant. Permissions from a membership's assigned roles are combined within that tenant.

## Authentication and sessions

Access JWTs contain user ID, session ID, platform/tenant scope, tenant ID for tenant tokens only, issuer, audience, issued-at, and expiry. Roles and permissions are not embedded; authorization uses current backend state.

The sessions table stores the user, platform/tenant scope, tenant for tenant sessions, refresh-token hash, expiry, and revocation state. Raw refresh tokens are never persisted. Tenant sessions require a tenant; platform sessions have no tenant.

Refreshing rotates the refresh token and invalidates the previous token. Logout revokes the session. Protected requests check session revocation in PostgreSQL.

Access tokens last 15 minutes. Sessions and refresh tokens expire 7 days after login; rotation does not extend that deadline. Users sign in again after session expiry. Revocation can block access before expiry.

Changing a password revokes all of the user's sessions across tenant and platform scopes, including the current session. The password update and session revocation commit atomically. The user must sign in again with the new password.

## Authorization and caching

Every protected request checks current session, tenant, and membership eligibility in PostgreSQL as applicable to its scope. Tenant requests also read a tenant-level permission version. Role, role-permission, and assignment changes increment that version in the same transaction as the change.

An in-memory cache stores calculated permissions keyed by tenant, membership, and permission version. A request after an access change commits cannot reuse permissions from the old version. Cache size and entry lifetime must be bounded.

Trade-off: a small indexed database query per protected request provides reliable immediate enforcement across application instances. Caching avoids repeated role-permission joins rather than eliminating all database reads. Changes apply to subsequent requests; already authorized, in-flight requests are not cancelled.

## Audit

One audit_logs table stores actor user ID, action, target type/ID, timestamp, platform/tenant scope, tenant ID, and structured change details. Tenant events require a tenant ID; platform events have no tenant ID. Passwords and tokens are excluded from audit details.

For database changes, the audit record commits in the same transaction as the change. Audit queries enforce the agreed platform/tenant visibility boundaries.

## Remaining design work

- Schema columns, indexes, administrator protection, and concurrency rules are defined in the [PostgreSQL schema design](database-schema.md); migrations and database verification follow separately.
- Finalize authentication endpoint paths, request/response schemas, and permission mappings in OpenAPI.
- Agree on libraries, tooling, test strategy, and implementation milestones.

The database ER diagram and final 1–2 page assessment design summary will follow the implementation.
