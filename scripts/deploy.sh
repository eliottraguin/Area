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
# 3. records the commit in ~/.config/area/deployed, the previous one in
#    ~/.config/area/previous (read by the workflow to roll back).
#
# Configuration: ~/.config/area/.env (mode 600), written by the workflow from
# the AREA_ENV_FILE secret, or by hand. AREA_IMAGE_TAG comes from here.
set -euo pipefail

sha="${1:?usage: deploy.sh <full commit SHA>}"
[[ "$sha" =~ ^[0-9a-f]{40}$ ]] || { echo "not a full commit SHA: $sha" >&2; exit 2; }

repo_url="${AREA_REPO_URL:-https://github.com/eliottraguin/Area.git}"
checkout="${AREA_CHECKOUT:-$HOME/area}"
state="$HOME/.config/area"
env_file="$state/.env"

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
"${compose[@]}" pull --quiet
if ! "${compose[@]}" up -d --no-build --remove-orphans --wait --wait-timeout 180; then
	"${compose[@]}" ps -a >&2 || true
	"${compose[@]}" logs --no-color --tail=40 migrate api worker web >&2 || true
	exit 1
fi
"${compose[@]}" ps

current="$(cat "$state/deployed" 2>/dev/null || true)"
if [ "$current" != "$sha" ]; then
	[ -z "$current" ] || echo "$current" > "$state/previous"
	echo "$sha" > "$state/deployed"
fi

# Old images stay until they are a week old, so a rollback rarely re-pulls.
docker image prune -af --filter 'until=168h' >/dev/null
echo "deployed $sha"
