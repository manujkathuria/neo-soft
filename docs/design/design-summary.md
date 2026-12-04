# Multi-Tenant User Management System

NeoSOFT technical assessment · Go, Echo, and PostgreSQL

## Architecture

```mermaid
flowchart LR
    DB[(PostgreSQL)] -->|Healthy| Setup["One-time setup"]
    Setup -->|Roles, migrations, seed| DB
    Setup -->|Success| Echo["Go API · Echo"]
    Client["Reviewer · Swagger UI"] --> Echo
    Echo --> Handler[Handler] --> Service[Service] --> Repo[Repository]
    Repo -->|Restricted runtime role| DB
```

A modular monolith keeps business rules in domain services and SQL in repositories. Related writes, such as tenant provisioning and its audit record, commit together. See the [setup guide](../../README.md) and [OpenAPI contract](../../openapi.yaml).

## Tenant isolation and RBAC

Tenants share one database and schema. A user has one global identity and a separate membership in each tenant. A tenant request gets its tenant ID from the validated session and token. Repositories include that tenant ID in resource lookups and list queries. Composite foreign keys enforce that role assignments link memberships and roles within the same tenant. Platform operations require a platform session and current administrator status. See the [ER diagram and schema](database-schema.md#entity-relationships).

```mermaid
flowchart TD
    Request["Protected request"] --> Check{"Valid JWT and active session<br/>for this route's scope?"}
    Check -->|No| Unauthorized["401 Unauthorized"]
    Check -->|Platform| Platform["Platform operation"]
    Check -->|Tenant| Version["Read current tenant permission version"]
    Version --> Cache{"Permission cache hit?"}
    Cache -->|No| Resolve["Resolve permissions from member roles<br/>in the same database snapshot"]
    Cache -->|Yes| Allowed{"Required permission granted?"}
    Resolve --> Allowed
    Allowed -->|No| Forbidden["403 Forbidden"]
    Allowed -->|Yes| Query["Query within the token's tenant"]
    Query -->|Resource absent in tenant| Missing["404 Not found"]
    Query -->|Scope check passed| Result["Complete operation"]
```

The cache key includes the tenant, membership, and permission version. Access changes increment the version and record an audit event in the same transaction, so the next request uses current permissions.

Tenant row locks serialize membership and role changes that could remove the last administrator. Soft deletion removes the membership's role assignments and blocks that membership's sessions. The user's other memberships remain usable.

## Authentication and tokens

Email and password login verifies a bcrypt hash. Tenant login also checks the selected tenant and membership. Access JWTs are signed with HS256 and expire after 15 minutes. Claims include the user, session, and scope, plus a tenant ID for tenant tokens. Roles and permissions are resolved during authorization.

Refresh tokens are opaque random credentials stored as SHA-256 hashes. Refresh atomically replaces the hash and keeps the original seven-day expiry. Protected requests check session state in PostgreSQL. Logout revokes the current session, a password change revokes all of the user's sessions, and tenant suspension revokes the tenant's active sessions. Invalid authentication returns `401`, and missing permission returns `403`.

## Scaling, trade-offs, and next steps

- **Database load.** The API pools connections and uses indexes for tenant lists, session lookups, and audit history. Checking live session state and permission versions adds database reads, and the bounded permission cache saves repeated role joins. Tune pool sizes against the database connection budget when adding API instances.
- **Consistency.** Shared transactions keep access changes, cache versions, and audit records consistent. Tenant locks serialize competing access writes within an organization. Requests that already passed authorization can finish while a change commits.
- **Growth.** Offset pagination and exact totals are straightforward for reviewers. At higher volume, measure representative PostgreSQL query plans, switch deep lists to cursor pagination, and define audit retention. Before a public rollout, add login rate limiting and plan signing-key rotation.

Go unit tests cover JWT validation and health handlers. PostgreSQL integration tests cover tenant isolation, refresh races, revocation, last-administrator protection, and audit visibility. The Docker showcase was verified on the VM from an empty volume and again with the same volume after restart.
