-- Run as the database administrator after migrations, in the target database.
BEGIN;
ALTER TABLE user_management.users OWNER TO neo_soft_migrator;
ALTER TABLE user_management.tenants OWNER TO neo_soft_migrator;
ALTER TABLE user_management.tenant_memberships OWNER TO neo_soft_migrator;
ALTER TABLE user_management.roles OWNER TO neo_soft_migrator;
ALTER TABLE user_management.permissions OWNER TO neo_soft_migrator;
ALTER TABLE user_management.role_permissions OWNER TO neo_soft_migrator;
ALTER TABLE user_management.membership_roles OWNER TO neo_soft_migrator;
ALTER TABLE user_management.sessions OWNER TO neo_soft_migrator;
ALTER TABLE user_management.audit_logs OWNER TO neo_soft_migrator;
ALTER TABLE user_management.goose_db_version OWNER TO neo_soft_migrator;

REVOKE ALL ON ALL TABLES IN SCHEMA user_management FROM PUBLIC, neo_soft_app;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA user_management FROM PUBLIC, neo_soft_app;

GRANT SELECT ON user_management.users TO neo_soft_app;
GRANT INSERT (id, name, email, password_hash, created_at, updated_at),
      UPDATE (name, password_hash, updated_at)
ON user_management.users TO neo_soft_app;

GRANT SELECT, INSERT, UPDATE ON user_management.tenants,
    user_management.tenant_memberships, user_management.sessions TO neo_soft_app;
GRANT SELECT, INSERT, DELETE ON user_management.roles TO neo_soft_app;
GRANT UPDATE (name, updated_at) ON user_management.roles TO neo_soft_app;
GRANT SELECT, INSERT, DELETE ON user_management.role_permissions,
    user_management.membership_roles TO neo_soft_app;
GRANT SELECT ON user_management.permissions TO neo_soft_app;
GRANT SELECT, INSERT ON user_management.audit_logs TO neo_soft_app;
COMMIT;
