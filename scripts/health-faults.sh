#!/usr/bin/env bash
# Injects dependency failures into the Compose stack and checks that
# /api/health names the failing one, with the right status, within one second
# (SYS-HEALTH, docs/guides/health.md):
#
#   database stopped, database paused (hangs), worker stopped (stale
#   heartbeat), identity provider unreachable (only when one is configured),
#   and recovery after each of them.
#
# It also checks that the api container's own health check (`area
# healthcheck`) fails only with the database: a stopped worker must not hold
# back the services that wait for api.
#
# Prints the results as a Markdown table, also appended to the job summary in
# GitHub Actions.
#
# Usage: scripts/health-faults.sh   (needs .env, see .env.example; and jq)
# Runs its own Compose project (area-health-faults) on a random local port,
# without publishing Mailpit, and deletes it, volume included, when it ends:
# a stack started with plain `docker compose up` keeps running alongside.
set -euo pipefail

cd "$(dirname "$0")/.."
export COMPOSE_PROJECT_NAME=area-health-faults
# The worker is stale after 15 s without a heartbeat (worker.HeartbeatMaxAge).
stale_after=16

fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }
command -v jq >/dev/null || fail "jq is required"

workdir="$(mktemp -d)"
# Only the host ports differ from compose.yaml, so that this project never
# collides with another stack.
cat >"$workdir/isolated.yaml" <<-'EOF'
	services:
	  web:
	    ports: !override ["127.0.0.1::80"]
	  mailpit:
	    ports: !reset []
EOF
dc() { docker compose -f compose.yaml -f "$workdir/isolated.yaml" "$@"; }
cleanup() {
	local status=$?
	if [ "$status" != 0 ]; then
		dc ps -a || true
		dc logs --no-color --tail=30 api worker || true
	fi
	dc down -v --remove-orphans >/dev/null 2>&1 || true
	rm -rf "$workdir"
	exit "$status"
}
trap cleanup EXIT

rows=()

# probe <label> <http> <check=status>...: one health request, checked against
# the expected HTTP code and per-check statuses ("ok", "failing" or a reason
# such as "stale"), and answered within one second.
probe() {
	local label="$1" want_http="$2" out code time body row
	shift 2
	out="$(curl -sS --max-time 2 -o "$workdir/body" -w '%{http_code} %{time_total}' "$url")" \
		|| fail "$label: no answer within 2 s"
	read -r code time <<<"$out"
	body="$(cat "$workdir/body")"
	printf '%-40s HTTP %s in %ss  %s\n' "$label" "$code" "$time" "$body"

	[ "$code" = "$want_http" ] || fail "$label: HTTP $code, want $want_http"
	awk -v t="$time" 'BEGIN { exit !(t < 1) }' || fail "$label: answered in ${time}s, want < 1s"
	if grep -qiE 'postgres(ql)?://|password|dial tcp|goroutine' <<<"$body"; then
		fail "$label: the answer exposes internal details"
	fi
	for want in "$@"; do
		local name="${want%%=*}" expected="${want#*=}" got
		got="$(jq -r --arg n "$name" '.checks[] | select(.name == $n) | "\(.status) \(.error // "")"' <<<"$body")"
		[[ " $got " == *" $expected "* ]] || fail "$label: $name is '${got:-absent}', want '$expected'"
	done

	row="| $label | $code | $(jq -r '[.checks[] | "\(.name): \(.error // .status) (\(.duration_ms) ms)"] | join("<br>")' <<<"$body") | $(awk -v t="$time" 'BEGIN { printf "%d ms", t * 1000 }') |"
	rows+=("$row")
}

# container_check <label> <pass|fail>: runs the api container's own health
# check, the one web waits for, and adds its result to the last table row.
container_check() {
	local label="$1" want="$2" got=fail
	dc exec -T api area healthcheck >/dev/null 2>&1 && got=pass
	printf '%-40s area healthcheck: %s\n' "$label" "$got"
	[ "$got" = "$want" ] || fail "$label: area healthcheck should $want, it did $got"
	rows[${#rows[@]} - 1]+=" $got |"
}

# healthy_within <seconds>: waits for a 200, for recoveries.
healthy_within() {
	local i
	for ((i = 0; i < $1 * 5; i++)); do
		curl -fsS -o /dev/null --max-time 2 "$url" 2>/dev/null && return 0
		sleep 0.2
	done
	fail "no 200 from $url within $1 s"
}

dc up --build --wait >/dev/null
url="http://$(dc port web 80)/api/health"
healthy_within 30
probe "baseline" 200 database=ok worker=ok
container_check "baseline" pass

provider="$(curl -sS "$url" | jq -r '.checks[] | select(.name | startswith("provider:")) | .name' | head -n 1)"

dc stop db >/dev/null 2>&1
probe "database stopped" 503 database=unavailable
container_check "database stopped" fail
dc start db >/dev/null 2>&1
healthy_within 30
probe "database started again" 200 database=ok worker=ok

dc pause db >/dev/null
probe "database paused (hangs)" 503 database=timeout
container_check "database paused (hangs)" fail
dc unpause db >/dev/null
healthy_within 10
probe "database unpaused" 200 database=ok worker=ok

dc stop worker >/dev/null 2>&1
sleep "$stale_after"
probe "worker stopped for ${stale_after} s" 503 database=ok worker=stale
container_check "worker stopped for ${stale_after} s" pass
dc start worker >/dev/null 2>&1
healthy_within 10
probe "worker started again" 200 database=ok worker=ok

if [ -n "$provider" ]; then
	# A proxy address that drops packets: the provider call hangs until its
	# timeout, as when the provider is unreachable.
	cat >"$workdir/unreachable.yaml" <<-'EOF'
		services:
		  api:
		    environment:
		      HTTPS_PROXY: http://10.255.255.1:3128
	EOF
	dc -f "$workdir/unreachable.yaml" up -d --no-deps api >/dev/null 2>&1
	healthy_within 30
	probe "$provider unreachable" 200 database=ok worker=ok "$provider=failing"
	dc up -d --no-deps api >/dev/null 2>&1
	healthy_within 30
	probe "$provider reachable again" 200 database=ok worker=ok "$provider=ok"
else
	echo "No identity provider configured: provider checks skipped."
fi

table="$(
	printf '| Injected failure | HTTP | Checks | Elapsed | api container check |\n| --- | --- | --- | --- | --- |\n'
	printf '%s\n' "${rows[@]}"
)"
printf '\n%s\n' "$table"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
	printf '## Health under injected failures\n\n%s\n' "$table" >>"$GITHUB_STEP_SUMMARY"
fi
echo "OK: every failure was named, with the right status, within one second"
