# REST API design

Agreed endpoint outline. See [backend architecture](backend-design.md) for data ownership, token design, and authorization. Detailed request/response schemas will be defined in OpenAPI.

## API boundaries


| Prefix | Purpose |
|---|---|
| /api/v1/auth | Tenant/platform login, refresh, and logout |
| /api/v1/platform | Tenant management and platform audit logs |
| /api/v1/tenant | Current tenant's members, roles, assignments, and audit logs |

Tenant endpoints do not accept a tenant ID in the URL. Tenant context comes exclusively from the validated token. Platform tenant-management operations identify the organization being managed, without granting access to its tenant-scoped resources.

## Self-service profile

| Endpoint | Purpose |
|---|---|
| GET /api/v1/auth/me | View own profile and current token scope |
| PATCH /api/v1/auth/me | Update own name |
| PUT /api/v1/auth/me/password | Change password using current and new password |

These endpoints accept valid tenant- or platform-scoped authentication with the corresponding eligibility checks. Email remains immutable; profile updates cannot modify platform admin status or role assignments.

Changing a password revokes all sessions, including the current session. The user must sign in again.

## Member management

| Endpoint | Purpose |
|---|---|
| POST /api/v1/tenant/users | Create a new global user and current-tenant membership |
| POST /api/v1/tenant/memberships | Add an existing user by email |
| GET /api/v1/tenant/memberships | List members with pagination and filtering |
| GET /api/v1/tenant/memberships/{id} | View a member |
| DELETE /api/v1/tenant/memberships/{id} | Soft-delete a membership |
| PUT /api/v1/tenant/memberships/{id}/roles | Atomically replace assigned roles with the complete desired list |

Membership IDs are resolved within the token's tenant. Role replacement enforces same-tenant assignments and the last-administrator rule. User creation and adding an existing member do not assign roles; assignment uses the separate endpoint.

## Roles and permissions

| Endpoint | Purpose |
|---|---|
| GET /api/v1/tenant/permissions | List the seeded permission catalog |
| POST /api/v1/tenant/roles | Create a role |
| GET /api/v1/tenant/roles | List roles |
| GET /api/v1/tenant/roles/{id} | View a role and its permissions |
| PATCH /api/v1/tenant/roles/{id} | Rename a role |
| PUT /api/v1/tenant/roles/{id}/permissions | Atomically replace permission mappings |
| DELETE /api/v1/tenant/roles/{id} | Delete an unassigned role |

Reject deletion while a role is assigned. Role operations are tenant-scoped and preserve the last-administrator rule. Permission mapping changes update the permission version in the same transaction.

## Platform tenant management

| Endpoint | Purpose |
|---|---|
| POST /api/v1/platform/tenants | Create a tenant and provision its first administrator |
| GET /api/v1/platform/tenants | List tenants |
| GET /api/v1/platform/tenants/{id} | View a tenant |
| PATCH /api/v1/platform/tenants/{id} | Update name, code, or active/suspended status |

Tenant creation provisions the tenant, initial administrator role with its permission mappings, and first administrator membership and assignment atomically, together with the audit record. If the administrator email already exists, reuse that identity without changing its name or password; otherwise create the user with the supplied initial password.

## Audit queries

| Endpoint | Purpose |
|---|---|
| GET /api/v1/tenant/audit-logs | Read current-tenant activity |
| GET /api/v1/platform/audit-logs | Read platform activity |

Both endpoints support pagination and filters for actor, action, target, and date range. There are no APIs to edit or delete audit records.

## Errors

Errors use a consistent JSON envelope:

```json
{
  "error": {
    "code": "MEMBERSHIP_EXISTS",
    "message": "User is already a member of this tenant."
  }
}
```

Validation errors may include field details under error.details. Use 400 for invalid input, 401 for missing/invalid authentication, 403 for denied access, 404 for missing or cross-tenant resources, and 409 for conflicts. Internal errors return 500 without exposing database errors or secrets.

## Pagination

List endpoints use limit and offset, with a default limit of 20 and maximum of 100. Responses include items, limit, offset, and total. Queries use stable ordering with ID as a tie-breaker.

Trade-off: offset pagination is straightforward for the showcase, but deep offsets and total counts become expensive at high volume. Cursor pagination is a future improvement.

## List filters and permission mapping

Lists use created_at DESC, id DESC. Members support exact email and role_id filters; tenants support exact code and status; roles support exact case-insensitive name. Member lists exclude soft-deleted memberships. The permission catalog has no filters.

Audit filters are actor_user_id, action, target_type, target_id, from (inclusive), and to (exclusive). Optional filters combine with AND. See the [schema query/index plan and permission baseline](database-schema.md) for corresponding indexes and the endpoint permission mapping. Authentication failures use generic client-facing messages; failed-login audit routing is defined there as well.
