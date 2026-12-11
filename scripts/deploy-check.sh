#!/usr/bin/env bash
# Post-deployment check, run from outside the server (CI or a laptop), the same
# point of view as a user. Exits non-zero on the first failed check, so a
# deployment pipeline can roll back on it.
#
# Usage: scripts/deploy-check.sh <base URL> [expected commit SHA]
#   scripts/deploy-check.sh https://vps-15debcd3.vps.ovh.net "$(git rev-parse HEAD)"
#
# Checks, in order:
#   1. the web client is served over HTTPS with a valid certificate;
#   2. /api/version reports the expected commit (when one is given);
#   3. /api/health answers 200 within one second (SYS-HEALTH budget);
#   4. /api/services returns a non-empty catalogue.
#
# Environment: AREA_CHECK_RETRIES (default 10) and AREA_CHECK_DELAY seconds
# (default 6) bound the wait for a stack that is still starting.
set -euo pipefail

base="${1:?usage: $0 <base URL> [expected commit SHA]}"
base="${base%/}"
expected="${2:-}"
retries="${AREA_CHECK_RETRIES:-10}"
delay="${AREA_CHECK_DELAY:-6}"

fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }
ok() { printf 'ok   %s\n' "$*"; }

# get <url> [max time]: prints the body then the status code on its own line.
get() { curl -sS --max-time "${2:-10}" -w '\n%{http_code}' "$1"; }

# Waits until the web client answers: the stack may still be starting.
attempt=1
until body="$(get "$base/" 2>/dev/null)" && [ "${body##*$'\n'}" = 200 ]; do
	[ "$attempt" -lt "$retries" ] || fail "$base/ did not answer 200 after $retries attempts"
	printf 'wait %s/ (attempt %d/%d)\n' "$base" "$attempt" "$retries"
	attempt=$((attempt + 1))
	sleep "$delay"
done
grep -q '<div id="root"' <<<"$body" || fail "$base/ does not serve the web client"
ok "web client served at $base/"

out="$(get "$base/api/version")" || fail "$base/api/version unreachable"
[ "${out##*$'\n'}" = 200 ] || fail "/api/version answered ${out##*$'\n'}"
version="$(jq -r .version <<<"${out%$'\n'*}")" || fail "/api/version is not JSON (is the API behind /api?)"
commit="$(jq -r .commit <<<"${out%$'\n'*}")"
if [ -n "$expected" ]; then
	[ "$commit" = "$expected" ] || fail "running commit $commit, expected $expected"
	ok "running $version at the expected commit $commit"
else
	ok "running $version at commit $commit (no expected commit given)"
fi

out="$(curl -sS --max-time 1 -w '\n%{http_code} %{time_total}' "$base/api/health")" \
	|| fail "/api/health did not answer within one second"
read -r code seconds <<<"${out##*$'\n'}"
health="${out%$'\n'*}"
if [ "$code" != 200 ]; then
	jq -r '.checks[] | select(.status != "ok") | "  \(.name): \(.status) \(.error // "")"' <<<"$health" >&2 || true
	fail "/api/health answered $code"
fi
ok "health: $(jq -r '[.checks[] | "\(.name)=\(.status)"] | join(", ")' <<<"$health") in ${seconds}s"

out="$(get "$base/api/services")" || fail "$base/api/services unreachable"
[ "${out##*$'\n'}" = 200 ] || fail "/api/services answered ${out##*$'\n'}"
count="$(jq 'if type == "array" then length else (.services // []) | length end' <<<"${out%$'\n'*}")"
[ "$count" -gt 0 ] || fail "/api/services returned an empty catalogue"
ok "catalogue: $count services"

printf 'OK: %s is healthy\n' "$base"
