#!/bin/sh
set -eu
umask 077
set -C

if [ -e .env.compose ]; then
    printf '%s\n' 'Using existing .env.compose.'
    exit 0
fi

random_password() { openssl rand -hex 32; }

postgres_password=$(random_password)
migrator_password=$(random_password)
app_password=$(random_password)
platform_password=$(random_password)
priya_password=$(random_password)
rohan_password=$(random_password)
jwt_key=$(openssl rand -base64 32)

cat > .env.compose <<CONFIG
POSTGRES_PASSWORD=$postgres_password
MIGRATOR_PASSWORD=$migrator_password
APP_PASSWORD=$app_password
SEED_PLATFORM_ADMIN_PASSWORD=$platform_password
SEED_PRIYA_PASSWORD=$priya_password
SEED_ROHAN_PASSWORD=$rohan_password
AUTH_JWT_KEY=$jwt_key
CONFIG
printf '%s\n' 'Created .env.compose with generated local credentials.'
