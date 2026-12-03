-- +goose Up
CREATE TABLE user_management.users (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    email text NOT NULL UNIQUE CHECK (email = lower(btrim(email)) AND length(email) > 0),
    password_hash text NOT NULL CHECK (length(btrim(password_hash)) > 0),
    is_platform_admin boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL
);
CREATE TABLE user_management.tenants (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    code text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    status text NOT NULL CHECK (status IN ('active', 'suspended')),
    permission_version bigint NOT NULL DEFAULT 1 CHECK (permission_version > 0),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL
);
CREATE TABLE user_management.tenant_memberships (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES user_management.tenants(id) ON DELETE RESTRICT,
    user_id uuid NOT NULL REFERENCES user_management.users(id) ON DELETE RESTRICT,
    deleted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL,
    UNIQUE (tenant_id, user_id),
    UNIQUE (tenant_id, id)
);
CREATE TABLE user_management.roles (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES user_management.tenants(id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    is_admin boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL,
    UNIQUE (tenant_id, id)
);
CREATE TABLE user_management.permissions (
    id uuid PRIMARY KEY,
    code text NOT NULL UNIQUE CHECK (code ~ '^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$'),
    description text NOT NULL CHECK (length(btrim(description)) > 0),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE user_management.role_permissions (
    tenant_id uuid NOT NULL,
    role_id uuid NOT NULL,
    permission_id uuid NOT NULL REFERENCES user_management.permissions(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, role_id, permission_id),
    FOREIGN KEY (tenant_id, role_id) REFERENCES user_management.roles(tenant_id, id) ON DELETE CASCADE
);
CREATE TABLE user_management.membership_roles (
    tenant_id uuid NOT NULL,
    membership_id uuid NOT NULL,
    role_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, membership_id, role_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES user_management.tenant_memberships(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, role_id) REFERENCES user_management.roles(tenant_id, id) ON DELETE RESTRICT
);
CREATE TABLE user_management.sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES user_management.users(id) ON DELETE RESTRICT,
    scope text NOT NULL,
    tenant_id uuid,
    refresh_token_hash text NOT NULL UNIQUE CHECK (length(btrim(refresh_token_hash)) > 0),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL,
    CHECK ((scope = 'platform' AND tenant_id IS NULL) OR (scope = 'tenant' AND tenant_id IS NOT NULL)),
    CHECK (expires_at > created_at),
    FOREIGN KEY (tenant_id, user_id) REFERENCES user_management.tenant_memberships(tenant_id, user_id) ON DELETE RESTRICT
);
CREATE TABLE user_management.audit_logs (
    id uuid PRIMARY KEY,
    scope text NOT NULL,
    tenant_id uuid REFERENCES user_management.tenants(id) ON DELETE RESTRICT,
    actor_user_id uuid REFERENCES user_management.users(id) ON DELETE RESTRICT,
    action text NOT NULL CHECK (length(btrim(action)) > 0),
    target_type text NOT NULL CHECK (length(btrim(target_type)) > 0),
    target_id uuid,
    details jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details) = 'object'),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK ((scope = 'platform' AND tenant_id IS NULL) OR (scope = 'tenant' AND tenant_id IS NOT NULL))
);

CREATE INDEX tenant_memberships_active_list_idx ON user_management.tenant_memberships (tenant_id, created_at, id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX roles_tenant_name_idx ON user_management.roles (tenant_id, lower(name));
CREATE INDEX roles_tenant_list_idx ON user_management.roles (tenant_id, created_at, id);
CREATE INDEX membership_roles_role_holders_idx ON user_management.membership_roles (tenant_id, role_id, membership_id);
CREATE INDEX sessions_unrevoked_user_idx ON user_management.sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX tenants_list_idx ON user_management.tenants (created_at, id);
CREATE INDEX tenants_status_list_idx ON user_management.tenants (status, created_at, id);
CREATE INDEX permissions_list_idx ON user_management.permissions (created_at, id);
CREATE INDEX audit_logs_tenant_history_idx ON user_management.audit_logs (tenant_id, created_at, id);
CREATE INDEX audit_logs_tenant_actor_idx ON user_management.audit_logs (tenant_id, actor_user_id, created_at, id);
CREATE INDEX audit_logs_tenant_action_idx ON user_management.audit_logs (tenant_id, action, created_at, id);
CREATE INDEX audit_logs_tenant_target_idx ON user_management.audit_logs (tenant_id, target_type, target_id, created_at, id);
CREATE INDEX audit_logs_platform_history_idx ON user_management.audit_logs (created_at, id) WHERE scope = 'platform';
CREATE INDEX audit_logs_platform_actor_idx ON user_management.audit_logs (actor_user_id, created_at, id) WHERE scope = 'platform';
CREATE INDEX audit_logs_platform_action_idx ON user_management.audit_logs (action, created_at, id) WHERE scope = 'platform';
CREATE INDEX audit_logs_platform_target_idx ON user_management.audit_logs (target_type, target_id, created_at, id) WHERE scope = 'platform';

-- +goose Down
DROP TABLE user_management.audit_logs;
DROP TABLE user_management.sessions;
DROP TABLE user_management.membership_roles;
DROP TABLE user_management.role_permissions;
DROP TABLE user_management.permissions;
DROP TABLE user_management.roles;
DROP TABLE user_management.tenant_memberships;
DROP TABLE user_management.tenants;
DROP TABLE user_management.users;
