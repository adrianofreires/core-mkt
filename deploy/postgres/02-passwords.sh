#!/bin/sh
# Runs once, right after 01-bootstrap.sql creates the roles, and before the server accepts connections:
# replaces the passwords of development, which are public.
set -eu

psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" <<'SQL'
\getenv migrator MIGRATOR_PASSWORD
\getenv app APP_PASSWORD
\getenv control CONTROL_PASSWORD
ALTER ROLE erp_migrator PASSWORD :'migrator';
ALTER ROLE erp_app PASSWORD :'app';
ALTER ROLE erp_control PASSWORD :'control';
SQL
