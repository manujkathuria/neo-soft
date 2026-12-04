#!/bin/sh
set -eu

admin_psql() {
    PGPASSWORD="$POSTGRES_PASSWORD" psql -X -h db -U postgres -d neo_soft -v ON_ERROR_STOP=1 "$@"
}

admin_psql -f scripts/db/bootstrap_roles.sql
export DATABASE_URL='postgres://neo_soft_migrator@db:5432/neo_soft?sslmode=disable'
PGPASSWORD="$MIGRATOR_PASSWORD" ./migrate up
admin_psql -f scripts/db/app_privileges.sql
PGPASSWORD="$MIGRATOR_PASSWORD" ./seed
