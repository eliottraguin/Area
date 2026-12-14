#!/usr/bin/env bash
# Deploys one published commit on the VPS. Run on the VPS by the Deploy
# workflow (.github/workflows/deploy.yml), streamed over SSH:
#
#   ssh deploy@vps 'bash -s -- <commit SHA>' < scripts/deploy.sh
#
# 1. checks out the commit in ~/area (cloned on the first run), for the
#    Compose files and the database init scripts of that version;
# 2. pulls the images CI published for it and starts them with --wait, which
#    fails if a service does not become healthy or the migration fails;
# 3. records the commit in ~/.config/area/deployed (what is running now).
#
# The workflow then checks the product from outside. Only when that check
# passes does it run `--promote <SHA>`, which records the commit as the last
# good one (~/.config/area/last-good) and keeps a copy of the configuration
# that worked (.env.last-good). A rollback runs `--restore-config`, then deploys
# `--last-good`, so neither a rejected commit nor a broken configuration can
# become the recovery target.
#
# Configuration: ~/.config/area/.env (mode 600), written by the workflow from
# the AREA_ENV_FILE secret, or by hand. AREA_IMAGE_TAG is set here.
set -euo pipefail

state="$HOME/.config/area"
env_file="$state/.env"

valid_sha() {
	[[ "$1" =~ ^[0-9a-f]{40}$ ]] || { echo "not a full commit SHA: $1" >&2; exit 2; }
}

case "${1:-}" in
--last-good)
	cat "$state/last-good" 2>/dev/null || true
	exit 0
	;;
--promote)
	sha="${2:?usage: deploy.sh --promote <full commit SHA>}"
	valid_sha "$sha"
	install -m 600 "$env_file" "$state/.env.last-good"
	echo "$sha" > "$state/last-good"
	echo "promoted $sha as the last good deployment"
	exit 0
	;;
--restore-config)
	[ -f "$state/.env.last-good" ] || { echo "no last good configuration" >&2; exit 1; }
	install -m 600 "$state/.env.last-good" "$env_file"
	echo "restored the last good configuration"
	exit 0
	;;
esac

sha="${1:?usage: deploy.sh <full commit SHA> | --promote <SHA> | --last-good | --restore-config}"
valid_sha "$sha"

repo_url="${AREA_REPO_URL:-https://github.com/eliottraguin/Area.git}"
checkout="${AREA_CHECKOUT:-$HOME/area}"

[ -f "$env_file" ] || { echo "missing $env_file (see docs/guides/deployment.md)" >&2; exit 2; }
[ -d "$checkout/.git" ] || git clone -q "$repo_url" "$checkout"

cd "$checkout"
git fetch -q --tags origin
git checkout -q --detach "$sha"
[ -f compose.prod.yaml ] || {
	echo "$sha predates compose.prod.yaml: only later commits can be deployed" >&2
	exit 2
}

export AREA_IMAGE_TAG="$sha"
compose=(docker compose --env-file "$env_file" -f compose.yaml -f compose.prod.yaml)

echo "deploying $sha"
echo "$sha" > "$state/deployed"
"${compose[@]}" pull --quiet
if ! "${compose[@]}" up -d --no-build --remove-orphans --wait --wait-timeout 180; then
	"${compose[@]}" ps -a >&2 || true
	"${compose[@]}" logs --no-color --tail=40 migrate api worker web >&2 || true
	exit 1
fi
"${compose[@]}" ps

# Old images stay until they are a week old, so a rollback rarely re-pulls.
docker image prune -af --filter 'until=168h' >/dev/null
echo "started $sha"
