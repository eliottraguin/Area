#!/bin/sh
# Creates the AREA database and its two roles (docs/guides/database.md#roles).
# The postgres image runs this once, on the first start with an empty volume;
# later starts reuse the volume and skip it. `area migrate up` creates the
# tables, it never creates roles.
set -eu

: "${AREA_MIGRATE_PASSWORD:?AREA_MIGRATE_PASSWORD is not set}"
: "${AREA_APP_PASSWORD:?AREA_APP_PASSWORD is not set}"

# Passwords go through psql variables (:'name' quotes them as literals), never
# through string interpolation in the SQL.
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
	-v migrate_password="$AREA_MIGRATE_PASSWORD" \
	-v app_password="$AREA_APP_PASSWORD" <<'SQL'
CREATE ROLE area_migrate LOGIN PASSWORD :'migrate_password';
CREATE ROLE area_app LOGIN PASSWORD :'app_password';
-- Owning the database makes area_migrate the owner of its public schema
-- (pg_database_owner), so it can create the tables.
CREATE DATABASE area OWNER area_migrate;
SQL
