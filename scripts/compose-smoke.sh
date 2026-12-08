#!/usr/bin/env bash
# Smoke-tests the Compose stack (compose.yaml), from the repository root:
#
#   1. cold start on an empty volume;
#   2. stop, then start again on the same volume;
#   3. a failing migration keeps api and worker from starting.
#
# Usage: scripts/compose-smoke.sh   (needs .env, see .env.example)
# DESTRUCTIVE: runs `docker compose down -v`, which deletes the stack's
# database volume. Never run it against data you want to keep.
set -euo pipefail

cd "$(dirname "$0")/.."
port="${AREA_WEB_PORT:-8000}"
base="http://localhost:${port}"

step() { printf '\n=== %s\n' "$*"; }
fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }

# Prints the URL's status and body, and fails unless it answers 200.
probe() {
	local url="$1" out code
	out="$(curl -sS -w '\n%{http_code}' "$url")" || fail "$url unreachable"
	code="${out##*$'\n'}"
	printf 'GET %s -> %s\n' "$url" "$code"
	[ "$code" = 200 ] || fail "$url answered $code"
}

check_public_urls() {
	probe "$base/"
	probe "$base/api/health"
	probe "$base/api/version"
	curl -sS "$base/api/health"; echo
	curl -sS "$base/api/version"; echo
}

# state <service>: running, exited, created... ("" if it has no container).
state() { docker compose ps -a --format '{{.State}}' "$1" 2>/dev/null; }

cleanup() {
	local status=$?
	if [ "$status" != 0 ]; then
		printf '\n=== logs (smoke test failed)\n'
		docker compose ps -a || true
		docker compose logs --no-color --tail=50 || true
	fi
	docker compose down -v --remove-orphans >/dev/null 2>&1 || true
	exit "$status"
}
trap cleanup EXIT

step "1. cold start"
docker compose down -v --remove-orphans
docker compose up --build --wait
docker compose ps -a
check_public_urls

step "2. stop and start on the same volume"
docker compose stop
docker compose up --wait
docker compose ps -a
grep -q 'schema already up to date' <<<"$(docker compose logs --no-log-prefix migrate)" \
	|| fail "migrate re-applied the schema on a populated volume"
echo "migrate: schema already up to date"
check_public_urls

step "3. failing migration"
docker compose down -v
docker compose up --wait db
# A table the first migration also creates: goose fails on "users already exists".
docker compose exec -T db psql -v ON_ERROR_STOP=1 -U area_migrate -d area \
	-c 'CREATE TABLE users (squatter int)'
if docker compose up --wait; then
	fail "the stack came up although the migration should have failed"
fi
docker compose ps -a
docker compose logs --no-log-prefix migrate | tail -n 3
[ "$(state migrate)" = exited ] || fail "migrate is $(state migrate), want exited"
code="$(docker inspect -f '{{.State.ExitCode}}' "$(docker compose ps -a -q migrate)")"
[ "$code" != 0 ] || fail "migrate exited 0"
for svc in api worker web; do
	[ "$(state "$svc")" != running ] || fail "$svc is running on an unmigrated schema"
done
if curl -fsS -o /dev/null "$base/api/health" 2>/dev/null; then
	fail "the API answers although the migration failed"
fi
echo "migrate exited ${code}; api, worker and web did not start"

step "OK: cold start, restart and failed migration behave as expected"
