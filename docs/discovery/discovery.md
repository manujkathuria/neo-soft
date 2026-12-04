# Multi-tenant user management — discovery

Status: Agreed discovery baseline. Technical design follows separately.

## Purpose

Build a secure, maintainable Go and PostgreSQL backend for NeoSOFT's technical assessment, with behavior and engineering decisions reviewers can easily verify.

The system serves platform administrators managing organizations, tenant administrators managing members and access, and users belonging to multiple organizations.

## Organizations and initial setup

- Tenants have a name, unique code, and active/suspended status.
- Seed data provides a platform admin, sample organizations, their first tenant administrators, and a fixed permission catalog.
- Platform admins create and manage tenants and provision their first administrator. Platform admin status does not automatically grant access to tenant data or tenant audit logs.

## Users and memberships

- A user has one global identity and separate tenant memberships. One user can belong to multiple tenants.
- Email is the immutable login identifier; there is no separate username. Users can update their own name and password.
- Tenant admins manage memberships, roles, and access within their tenant; they cannot edit global user identities.
- Creating a new user also creates their tenant membership. The admin supplies the initial password, which the user can later change.
- Creating a user with an existing email returns 409 Conflict and directs the admin to the separate add-member API, without changing data.
- Adding an existing user creates only the current tenant membership and preserves their password. An existing membership returns 409 Conflict.
- Role assignment is a separate operation; adding a member never changes existing permissions.
- Deleting a user within a tenant soft-deletes only that membership. Their global identity and other memberships remain unaffected.
- Reject deletion or role changes that would leave an active tenant without an administrator, including removal of the last administrator's necessary permissions.

## Authentication and access

- Tenant login takes email, password, and tenant code. Valid credentials, an active tenant, and active membership are required for tenant-scoped JWT access and refresh tokens.
- Accessing another tenant requires login with that tenant's code.
- Platform admins use a separate email/password login and platform-scoped tokens. Platform and tenant APIs accept only their corresponding token scope.
- Protected tenant APIs derive tenant context only from the validated token.
- Tenant admins create tenant-specific roles, map seeded resource:action permissions to roles, and assign multiple roles to members.
- Effective access combines permissions from assigned roles within the token's tenant.
- Access changes apply on the next request, including requests using existing tokens. Suspension or membership deletion blocks access; role and permission changes immediately affect authorization. Cached permissions must not retain revoked access until expiry.
- Return 401 for missing/invalid authentication, 403 for insufficient permission, and 404 for cross-tenant resource access.

## Audit

Track login, user, role, assignment, and permission changes with actor, action, target, and timestamp.

Tenant admins can view their own tenant's logs. Platform admins can view platform operation logs, including tenant creation and suspension.

## Example workflow

Priya is an administrator at Sahyadri Technologies and a viewer at Narmada Services.

1. Priya signs in with Sahyadri's tenant code and receives Sahyadri-scoped tokens.
2. She creates a user with an initial password, then assigns roles through a separate operation.
3. Requests for Narmada resources using her Sahyadri token return 404.
4. She signs in with Narmada's code. She can view permitted resources; managing members returns 403.
5. Changes generate audit records. If her membership is deleted, her next request loses access to that tenant; her other membership remains unaffected.

## Delivery requirements

- One Go module initially; command wiring under cmd/<service>, application packages under internal/.
- Domain-oriented handler → service → repository boundaries.
- Shared PostgreSQL database and schema with tenant_id on tenant-owned records; normalized tables, constraints, indexes, migrations, and seed data.
- Validated REST APIs with consistent errors, pagination, and filtering.
- Database connection pooling, indexed tenant-scoped queries, and cached permission checks.
- Unit and integration tests, including cross-tenant access tests.
- OpenAPI documentation, database ER diagram, README setup guide, and Docker Compose.
- A 1–2 page design document covering architecture, isolation, RBAC, tokens, scaling, trade-offs, and next steps.
- Backend first. Swagger UI is the reviewer interface. A React app is outside scope.

## Outside the initial scope

- Public signup, email invitations, and email verification.
- Forgot-password flows, MFA, and social login.
- Restoring soft-deleted memberships.
- Creating new permission types through APIs.
- Production deployment and infrastructure.

## Next discussions

Agree on backend design and implementation milestones one decision at a time. Confirm the assessment deadline and verify the reviewer setup from a fresh checkout.

Repository: https://github.com/manujkathuria/neo-soft

Development board: https://github.com/users/manujkathuria/projects/8
