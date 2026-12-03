-- Run as the local database administrator, connected to the target database.
-- Passwords come from the process environment, never command-line arguments.
\getenv migrator_password MIGRATOR_PASSWORD
\getenv app_password APP_PASSWORD

BEGIN;
SELECT length(:'migrator_password') >= 24
   AND length(:'app_password') >= 24
   AND :'migrator_password' <> :'app_password' AS passwords_valid
\gset
\if :passwords_valid
\else
\warn Supply distinct MIGRATOR_PASSWORD and APP_PASSWORD values of at least 24 characters.
SELECT 1 / 0;
\endif
SET LOCAL password_encryption = 'scram-sha-256';
SELECT 'CREATE ROLE neo_soft_migrator LOGIN'
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'neo_soft_migrator')
\gexec
SELECT 'CREATE ROLE neo_soft_app LOGIN'
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'neo_soft_app')
\gexec
ALTER ROLE neo_soft_migrator WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'migrator_password';
ALTER ROLE neo_soft_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'app_password';

SELECT format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database())
\gexec
SELECT format('GRANT CONNECT ON DATABASE %I TO neo_soft_migrator, neo_soft_app', current_database())
\gexec
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE SCHEMA IF NOT EXISTS user_management AUTHORIZATION neo_soft_migrator;
ALTER SCHEMA user_management OWNER TO neo_soft_migrator;
REVOKE ALL ON SCHEMA user_management FROM PUBLIC, neo_soft_app;
GRANT USAGE ON SCHEMA user_management TO neo_soft_app;
ALTER ROLE neo_soft_migrator SET search_path = pg_catalog, user_management;
ALTER ROLE neo_soft_app SET search_path = pg_catalog, user_management;
COMMIT;
