#!/bin/sh
set -eu
export LC_ALL=C PGCONNECT_TIMEOUT=5

as_admin() {
  psql -X -v ON_ERROR_STOP=1 -U auction "$@"
}

as_app() {
  PGPASSWORD="$POSTGRES_APP_PASSWORD" psql -X -v ON_ERROR_STOP=1 -U auction_app "$@"
}

expect_failure() {
  expected=$1
  shift
  if result=$("$@" 2>&1); then
    printf 'FAIL: expected %s\n' "$expected" >&2
    exit 1
  fi
  case "$result" in
    *"$expected"*) printf 'PASS: %s\n' "$result" ;;
    *) printf 'FAIL: %s\n' "$result" >&2; exit 1 ;;
  esac
}

as_admin -c "SELECT current_user, current_database(), version()" \
  -c "SELECT rolname, rolcanlogin, rolsuper, rolcreatedb, rolcreaterole FROM pg_roles WHERE rolname IN ('auction', 'auction_app') ORDER BY rolname" \
  -c "SELECT type, database, user_name, address, auth_method FROM pg_hba_file_rules ORDER BY line_number" \
  -c "SELECT version, description, success FROM public.flyway_schema_history ORDER BY installed_rank" \
  -c "BEGIN; CREATE TABLE public.auction_dba_probe(id integer); ROLLBACK;"

as_app <<'SQL'
SELECT current_user, current_database();
BEGIN;
INSERT INTO public.topics(name) VALUES ('dba-check-' || txid_current()) RETURNING id AS check_id \gset
UPDATE public.topics SET name = name || '-ok' WHERE id = :check_id;
SELECT name FROM public.topics WHERE id = :check_id;
ROLLBACK;
SQL

expect_failure "permission denied for schema public" as_app \
  -c "BEGIN; CREATE TABLE public.auction_dba_probe(id integer); ROLLBACK;"
expect_failure "permission denied for table topics" as_app \
  -c "BEGIN; DELETE FROM public.topics WHERE false; ROLLBACK;"
expect_failure "permission denied for table flyway_schema_history" as_app \
  -c "SELECT version FROM public.flyway_schema_history"
expect_failure "pg_hba.conf rejects connection" as_app -d postgres -c "SELECT 1"
expect_failure "pg_hba.conf rejects connection" psql -X -U auction_guest -c "SELECT 1"
expect_failure "password authentication failed" psql -X -U auction_app -c "SELECT 1"

printf '\nPASS: PostgreSQL roles, migrations, data access, and connection restrictions\n'
