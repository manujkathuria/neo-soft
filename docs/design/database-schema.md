# PostgreSQL schema

Working design for [issue #1](https://github.com/manujkathuria/neo-soft/issues/1). Tables are recorded as we agree on them. See [backend architecture](backend-design.md) for application boundaries. SQL migrations follow separately.

## Conventions

- All application tables and Goose migration history live in the dedicated user_management schema, not public. The administrator bootstrap creates the namespace first; SQL explicitly qualifies table names. This is one shared application schema, not a separate schema per tenant.
- Generate UUID identifiers in Go.
- Store timestamps as timestamptz. Set created_at on insertion and maintain updated_at explicitly in update queries.
- Foreign keys use ON DELETE RESTRICT unless explicitly stated otherwise. Referenced users, tenants, and memberships cannot be hard-deleted. The only cascade is from a deleted, unassigned role to its role_permissions mappings.

### Exact validation checks

- Required human-readable text uses CHECK (length(btrim(column)) > 0).
- Email uses CHECK (email = lower(btrim(email)) AND length(email) > 0). Email syntax is validated by the application.
- Password hashes use CHECK (length(btrim(password_hash)) > 0); refresh-token hashes use the equivalent check. Hash algorithm validation belongs to the application.
- Tenant codes match ^[a-z0-9]+(-[a-z0-9]+)*$.
- Permission codes match ^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$.
- Session expiry uses CHECK (expires_at > created_at).
- Audit details use CHECK (jsonb_typeof(details) = 'object').
- Scope checks explicitly allow only platform with NULL tenant_id or tenant with non-NULL tenant_id. Both scope columns are NOT NULL.

## users

Global identity shared across tenant memberships.

| Column | Type | Constraints |
|---|---|---|
| id | uuid | Primary key |
| name | text | NOT NULL; non-empty after trimming |
| email | text | NOT NULL; UNIQUE; stored lowercase |
| password_hash | text | NOT NULL |
| is_platform_admin | boolean | NOT NULL; default false |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |
| updated_at | timestamptz | NOT NULL; explicitly maintained |

Normalize email before storage and enforce lowercase with a database check. Email is immutable through the API. The unique constraint supplies the email lookup index.

There is no tenant_id or soft-deletion column: membership owns tenant association and deletion. Tenant APIs cannot change platform administrator status.

## tenants

| Column | Type | Constraints |
|---|---|---|
| id | uuid | Primary key |
| name | text | NOT NULL; non-empty after trimming |
| code | text | NOT NULL; UNIQUE; lowercase letters, numbers, and hyphens |
| status | text | NOT NULL; CHECK value is active or suspended |
| permission_version | bigint | NOT NULL; default 1; CHECK greater than zero |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |
| updated_at | timestamptz | NOT NULL; explicitly maintained |

The unique code constraint supplies the tenant-code lookup index. Validate code format in the API and enforce it with a database check. Permission-affecting RBAC changes increment permission_version atomically with the change.

## tenant_memberships

| Column | Type | Constraints |
|---|---|---|
| id | uuid | Primary key |
| tenant_id | uuid | NOT NULL; references tenants(id) |
| user_id | uuid | NOT NULL; references users(id) |
| deleted_at | timestamptz | Nullable; NULL means active |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |
| updated_at | timestamptz | NOT NULL; explicitly maintained |

- UNIQUE (tenant_id, user_id) prevents duplicate memberships, including soft-deleted ones. Restoration is outside scope.
- UNIQUE (tenant_id, id) supports tenant-aware foreign keys for role assignments.
- Partial index on (tenant_id, created_at, id) WHERE deleted_at IS NULL supports active-member lists.

There is no separate membership status: membership is active or soft-deleted. Deletion leaves the global user and other tenant memberships unchanged.

Soft-deleting a membership removes its membership_roles assignments in the same transaction, while preserving the membership and audit history. The operation follows the tenant locking and last-administrator checks below and increments permission_version. Historical sessions remain stored but fail membership eligibility checks.

## roles

| Column | Type | Constraints |
|---|---|---|
| id | uuid | Primary key |
| tenant_id | uuid | NOT NULL; references tenants(id) |
| name | text | NOT NULL; non-empty after trimming |
| is_admin | boolean | NOT NULL; default false |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |
| updated_at | timestamptz | NOT NULL; explicitly maintained |

- Unique index on (tenant_id, lower(name)) makes role names unique within a tenant, ignoring case.
- UNIQUE (tenant_id, id) supports tenant-aware role assignments.
- Assigned roles cannot be deleted.

The initial administrator role has is_admin = true. Ordinary role APIs cannot change that flag or remove its required administration permissions. Last-administrator protection counts active memberships assigned an administrator role; transaction and concurrency rules appear below.

## permissions

| Column | Type | Constraints |
|---|---|---|
| id | uuid | Primary key |
| code | text | NOT NULL; UNIQUE; resource:action format |
| description | text | NOT NULL; non-empty after trimming |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |

Permissions form a global seeded catalog, without tenant_id. Tenants customize role mappings rather than permission definitions. Catalog changes use version-controlled seed data; there are no update/delete APIs. Validate resource:action format with a database check. The unique code constraint supplies the lookup index.

## role_permissions

| Column | Type | Constraints |
|---|---|---|
| tenant_id | uuid | NOT NULL |
| role_id | uuid | NOT NULL |
| permission_id | uuid | NOT NULL; references permissions(id) |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |

- PRIMARY KEY (tenant_id, role_id, permission_id) prevents duplicate mappings and supports role-permission lookups.
- FOREIGN KEY (tenant_id, role_id) references roles(tenant_id, id) ON DELETE CASCADE, enforcing tenant ownership.
- Permission deletion is restricted while referenced.

The service rejects deletion of assigned roles before removing a role; deleting an unassigned role removes its permission mappings.

## membership_roles

| Column | Type | Constraints |
|---|---|---|
| tenant_id | uuid | NOT NULL |
| membership_id | uuid | NOT NULL |
| role_id | uuid | NOT NULL |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |

- PRIMARY KEY (tenant_id, membership_id, role_id) prevents duplicate assignments and supports membership-role lookups.
- FOREIGN KEY (tenant_id, membership_id) references tenant_memberships(tenant_id, id).
- FOREIGN KEY (tenant_id, role_id) references roles(tenant_id, id) ON DELETE RESTRICT.
- Index (tenant_id, role_id, membership_id) supports finding role holders and checking administrator assignments.

Composite foreign keys enforce that the membership and role belong to the same tenant. Role deletion is restricted while assigned.

## sessions

| Column | Type | Constraints |
|---|---|---|
| id | uuid | Primary key; included in JWT |
| user_id | uuid | NOT NULL; references users(id) |
| scope | text | NOT NULL; platform or tenant |
| tenant_id | uuid | Required for tenant scope; NULL for platform scope |
| refresh_token_hash | text | NOT NULL; UNIQUE |
| expires_at | timestamptz | NOT NULL; fixed at login + 7 days |
| revoked_at | timestamptz | Nullable |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |
| updated_at | timestamptz | NOT NULL; explicitly maintained |

- A CHECK enforces valid scope and the corresponding tenant_id nullability.
- FOREIGN KEY (tenant_id, user_id) references tenant_memberships(tenant_id, user_id). Platform sessions have a NULL tenant_id and do not require a membership.
- Partial index on user_id WHERE revoked_at IS NULL supports revoking all sessions after a password change.
- The unique refresh-token hash constraint supplies the refresh lookup index.

The membership foreign key establishes association, not eligibility: active membership, tenant status, and session validity are checked on requests. Refresh rotates the stored hash without extending expires_at. Raw refresh tokens are never persisted.

## audit_logs

| Column | Type | Constraints |
|---|---|---|
| id | uuid | Primary key |
| scope | text | NOT NULL; platform or tenant |
| tenant_id | uuid | Required for tenant events; NULL for platform events; references tenants(id) |
| actor_user_id | uuid | Nullable; references users(id) |
| action | text | NOT NULL; non-empty |
| target_type | text | NOT NULL; non-empty |
| target_id | uuid | Nullable; no foreign key because targets vary by event |
| details | jsonb | NOT NULL; default '{}' |
| created_at | timestamptz | NOT NULL; default CURRENT_TIMESTAMP |

- A CHECK enforces valid scope and the corresponding tenant_id nullability.
- Index (tenant_id, created_at, id) supports tenant history queries.
- Partial index on (created_at, id) WHERE scope = 'platform' supports platform history queries.

The actor may be absent for failed login attempts where no user was authenticated. Audit details exclude passwords and tokens. Database changes and their audit records commit together; no API edits or deletes audit records.

## Transactions and administrator protection

Membership and RBAC mutations acquire the tenant row with SELECT ... FOR UPDATE before checking or modifying administrator assignments. All such operations follow the same lock order: tenant first, then affected records.

Within the transaction:

1. Check that the change preserves an administrator for an active tenant.
2. Apply the change and increment permission_version for permission-affecting changes.
3. Insert the audit record and commit.

This serializes competing access-management changes within a tenant, preventing concurrent requests from independently removing the last administrator. Different tenants can be updated independently. The trade-off is contention during frequent access-management writes within one tenant.

Reactivating a suspended tenant acquires the same tenant-row lock and verifies that at least one active membership holds an administrator role before changing status to active. The status change and its audit record commit together.

Tenant provisioning creates its user if needed, tenant, administrator role and permission mappings, membership, role assignment, and audit record atomically. Password changes and user-wide session revocation are atomic. Refresh-token rotation must atomically replace the currently valid hash so concurrent refreshes cannot both succeed.

### Login and password-change concurrency

Login and password changes acquire the same users row with SELECT ... FOR UPDATE. Login verifies the current password hash under that lock before creating a session. Password changes verify the current password, update its hash, and revoke all user sessions under the lock in one transaction. The session that authorized a password-change request is revalidated after acquiring the lock.

If login commits first, the password change revokes its new session. If the password change commits first, login sees the new hash and rejects the old password. A login using the old password cannot create a session that escapes revocation.

Global lock order is tenant row (when needed), then user row (when needed), then session and other affected records. Tenant login locks its tenant before its user and rechecks tenant and membership eligibility before creating the session. Platform login and password changes need only the user lock before session writes; they must not subsequently acquire tenant locks. Provisioning operations follow the same order. This extends the tenant-first ordering above without introducing a user-to-tenant lock cycle.

Holding the user lock during password verification serializes concurrent logins for that user. This is an explicit simplicity trade-off for the showcase.

Concurrency integration tests must cover both login/password-change orderings and verify that the old password cannot leave an unrevoked session after the change commits.

## Entity relationships

```mermaid
erDiagram
    users ||--o{ tenant_memberships : joins
    tenants ||--o{ tenant_memberships : contains
    tenants ||--o{ roles : owns
    roles ||--o{ role_permissions : grants
    permissions ||--o{ role_permissions : maps
    tenant_memberships ||--o{ membership_roles : receives
    roles ||--o{ membership_roles : assigned
    users ||--o{ sessions : authenticates
    tenant_memberships |o--o{ sessions : scopes
    tenants |o--o{ audit_logs : scopes
    users |o--o{ audit_logs : acts
```

Sessions reference memberships through (tenant_id, user_id); platform sessions have no membership. Platform audit events have no tenant, and unauthenticated audit events may have no actor. Audit target references are logical rather than foreign keys. Composite foreign keys on membership_roles prevent assignments across tenants.

## List queries and indexes

All lists default to created_at DESC, id DESC; limit/offset and total follow the API contract. Member lists return active memberships only. Optional filters combine with AND.

| List | Filters | Supporting indexes |
|---|---|---|
| Members | Exact normalized email; role_id | Existing user email uniqueness, membership uniqueness, active membership ordering index, and role-holder index |
| Tenants | Exact code; status | Existing unique code index; (created_at, id); (status, created_at, id) |
| Roles | Exact case-insensitive name | Existing (tenant_id, lower(name)) index; (tenant_id, created_at, id) |
| Permissions | None | (created_at, id), plus existing unique code index |
| Tenant audit | actor_user_id, action, target_type, target_id, from, to | Existing tenant history index; (tenant_id, actor_user_id, created_at, id); (tenant_id, action, created_at, id); (tenant_id, target_type, target_id, created_at, id) |
| Platform audit | Same as tenant audit | Existing platform history index; platform-only partial indexes on (actor_user_id, created_at, id), (action, created_at, id), and (target_type, target_id, created_at, id) |

Audit date bounds use created_at >= from and created_at < to. Platform audit indexes use WHERE scope = 'platform'. All member and role queries include the token's tenant; role filters validate the role within that tenant. Validate UUIDs, status values, timestamps, and pagination before querying.

These indexes support the defined query patterns, not every combination of filters. Verify representative queries with EXPLAIN ANALYZE during implementation before adding further indexes. Free-text substring search is outside the initial API contract.

## Permission-cache consistency

Authorization reads session eligibility, tenant status, active membership, and permission_version from one PostgreSQL snapshot. On a cache miss, calculate permissions using that same snapshot in a read-only REPEATABLE READ transaction, then cache them under the version read there. Do not read a version and calculate its permissions in separate READ COMMITTED snapshots.

A request whose authorization snapshot starts after a revocation commits sees the new state. A request already being authorized may finish using its earlier snapshot, consistent with the agreed in-flight request boundary. All permission-affecting writes increment permission_version atomically. Bound cache size and lifetime so old versions do not accumulate indefinitely.

## Failed-login audit routing

A failed tenant login is recorded as a tenant event when the supplied code resolves to a tenant, including a suspended tenant. An unknown or missing tenant code is recorded as a platform event with no tenant_id. Failed platform logins are platform events.

Failed attempts have actor_user_id = NULL because no actor authenticated; target_type is authentication and target_id may be NULL. Details contain only a sanitized reason and, where useful, the supplied tenant code. Do not record supplied passwords, tokens, or email addresses. Client-facing login errors remain generic and do not reveal whether the email, tenant, or membership exists. Failed-login audit writes use their own transaction, since there is no successful login transaction to commit.

## Required administrator permissions

The initial is_admin role receives the full tenant permission catalog. Its mandatory baseline is:

| Code | Authorizes |
|---|---|
| user:create | Create a new user and membership |
| user:read | List and view tenant members |
| user:delete | Soft-delete a membership |
| membership:create | Add an existing user |
| role:assign | Replace a member's roles |
| role:create | Create roles |
| role:read | List and view roles |
| role:update | Rename roles and replace permission mappings |
| role:delete | Delete unassigned roles |
| permission:read | Read the permission catalog |
| audit:read | Read tenant audit logs |

Permission replacement on an is_admin role must retain this baseline. Custom roles may use any subset; administrator protection counts active memberships assigned an is_admin role. Self-service profile/password endpoints require valid authentication rather than tenant permissions. Platform tenant management and platform audit access require platform scope and current is_platform_admin status.

## Database service accounts

- neo_soft_migrator owns the user_management schema and its tables, including Goose history. It runs migrations and seed operations.
- neo_soft_app has schema USAGE and explicit table/column grants for runtime workflows. It cannot create/alter tables or access Goose history. Permissions are read-only; audit logs permit SELECT and INSERT only. Global user email and platform-admin status are not writable by this role.
- Neither service account has SUPERUSER, CREATEDB, CREATEROLE, REPLICATION, or BYPASSRLS. The local administrator retains database ownership.
- scripts/db/bootstrap_roles.sql provisions accounts and the namespace; scripts/db/app_privileges.sql applies ownership and explicit grants after migrations. Credentials come from the environment and ignored local configuration. New tables receive no automatic application grants.
- Local pg_hba.conf rules enforce SCRAM for these two roles when connecting to neo_soft through Unix socket or loopback. The example rules are in scripts/db/pg_hba.conf.example and precede broader trust rules. Other database and administrator authentication rules are unchanged.

These are database service accounts, separate from application users and RBAC roles. Tenant isolation remains enforced by tenant-scoped application queries and composite constraints; these accounts do not themselves enforce per-tenant row visibility.
