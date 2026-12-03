# Multi-tenant user management — discovery

Status: Draft for discussion. Requirements below come from the assessment; proposals and open decisions are not yet agreed.

## Context and North Star

Build a Go and PostgreSQL backend for NeoSOFT's technical assessment.

Proposed North Star: Deliver a secure, maintainable multi-tenant backend that meets the assessment requirements and makes our engineering decisions easy for reviewers to understand and verify.

The system serves organization administrators managing members and access, and people who belong to multiple organizations.

## Required capabilities

- Manage organizations with a name, unique code, and active/suspended status.
- Create, update, soft-delete, list, and filter users. A user can belong to multiple tenants.
- Define tenant-specific roles and assign multiple roles to a member.
- Map resource:action permissions, such as user:create, to roles.
- Authenticate with email/password and issue access and refresh tokens scoped to one tenant.
- Derive tenant context from the validated token. Return 401 for missing/invalid authentication, 403 for insufficient permission, and 404 for cross-tenant resource access.
- Audit login, user, role, assignment, and permission changes with actor, action, target, and timestamp.

## Sample scenario to refine

Priya belongs to Sahyadri Technologies and Narmada Services. She is an administrator in Sahyadri Technologies and a viewer in Narmada Services.

1. Priya signs in for Sahyadri Technologies and receives tokens scoped to Sahyadri Technologies.
2. She creates a member and assigns roles within Sahyadri Technologies.
3. Requests for Narmada Services resources using her Sahyadri Technologies token return 404.
4. With a Narmada Services token, she can view permitted resources; attempts to manage members return 403.
5. Relevant operations produce audit records identifying the actor and tenant.

How Priya initially joins either organization and obtains a token for another tenant remains open.

## Engineering constraints and deliverables

- One Go module initially, with command wiring under cmd/<service> and application packages under internal/.
- Handler → service → repository boundaries, organized by domain where useful.
- Shared PostgreSQL database and schema; tenant-owned records use tenant_id.
- Normalized schema, migrations, seed data, constraints, and indexes.
- Validated REST APIs, consistent errors, pagination, and filtering.
- Connection pooling, indexed tenant-scoped queries, and cached permission checks.
- Unit and integration tests, including cross-tenant access tests.
- OpenAPI documentation, database ER diagram, README, and Docker Compose setup.
- A 1–2 page design document covering architecture, isolation, RBAC, tokens, scaling, trade-offs, and next steps.
- Source repository: https://github.com/manujkathuria/neo-soft
- Development board: https://github.com/users/manujkathuria/projects/8

## Open decisions

Discuss one at a time and record the outcome here.

1. Confirm the North Star and intended users.
2. Organization onboarding: who creates tenants and their first administrator?
3. Identity and membership: which user fields are global, and does deletion remove a membership or the identity?
4. Login and tenant selection: how does a member obtain a token for a particular tenant?
5. RBAC ownership: who defines permissions, manages roles, and grants access?
6. Lifecycle rules: what happens to access when a tenant is suspended, membership is removed, or permissions change?
7. Audit visibility, delivery priorities, and assessment deadline.

## Agreed decisions

- Use Go and PostgreSQL.
- Work as pair programmers, discussing one decision at a time.
- Complete and discuss discovery before committing it.
