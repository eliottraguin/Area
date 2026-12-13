#!/usr/bin/env bash
# Usage: bash scripts/test-gmail-github.sh OWNER/REPO
# Creates a real issue. Use a test inbox and a repository with issues enabled.
set -euo pipefail

repository=${1:?Pass the target GitHub repository as OWNER/REPO}
port=${AREA_WEB_PORT:-8000}
[[ "$port" =~ ^[0-9]+$ ]] || exit 1
base="http://localhost:$port/api"
subject="Bug AREA $(openssl rand -hex 6)"
read -rp 'AREA account email: ' email
read -rsp 'AREA password: ' password
printf '\n'
token=$(printf '%s' "$password" | jq -Rs --arg email "$email" '{email:$email,password:.}' |
  curl -fsS --max-time 15 -H 'Content-Type: application/json' --data-binary @- "$base/sessions" |
  jq -er '.token')
unset password

api() {
  printf 'Authorization: Bearer %s\n' "$token" |
    curl -fsS --max-time 15 -H @- -H 'Content-Type: application/json' "$base$1" "${@:2}"
}

cleanup() {
  if [[ -n "${workflow:-}" ]]; then
    if api "/workflows/$workflow" -X PATCH -d '{"enabled":false}' >/dev/null; then
      printf 'Disabled test workflow %s\n' "$workflow"
    else
      printf 'Could not disable workflow %s. Disable it manually.\n' "$workflow" >&2
    fi
  fi
  api /sessions/current -X DELETE >/dev/null || true
}
trap cleanup EXIT
trap 'exit 130' INT TERM

subscriptions=$(api /subscriptions)
for service in gmail github; do
  if ! jq -e --arg service "$service" 'any(.subscriptions[]; .service_id == $service and .status == "active")' <<<"$subscriptions" >/dev/null; then
    printf 'Connect %s to this AREA account first.\n' "$service" >&2
    exit 1
  fi
done

# Match a unique subject and never publish a real message body.
draft=$(jq -n --arg repo "$repository" --arg subject "$subject" '{
  name:$subject,
  trigger:{id:"mail",service_id:"gmail",capability_id:"message.received",parameters:{}},
  reactions:[],
  condition:{id:"test_mail",left:"{{ mail.subject }}",operator:"equals",right:$subject,
    then:[{id:"issue",service_id:"github",capability_id:"issue.create",
      parameters:{repository:$repo,title:"{{ mail.subject }}",body:"AREA Gmail trigger test."}}],
    else:[]}
}')
workflow=$(api /workflows -d "$draft" | jq -er '.id')
api "/workflows/$workflow" -X PATCH -d '{"enabled":true}' | jq -e '.enabled' >/dev/null
printf 'Workflow %s is active. Target: %s\n' "$workflow" "$repository"
printf 'Send one message to the connected Gmail inbox with this exact subject:\n%s\n' "$subject"
printf 'Waiting up to five minutes. Ctrl+C disables the test workflow.\n'

declare -A checked=()
deadline=$((SECONDS + 300))
while (( SECONDS < deadline )); do
  runs=$(api "/workflows/$workflow/runs?limit=100")
  for id in $(jq -r '.runs[] | select(.finished_at != null) | .id' <<<"$runs"); do
    [[ -z "${checked[$id]:-}" ]] || continue
    detail=$(api "/runs/$id")
    checked[$id]=1
    printf 'Run %s: ' "$id"
    jq -c '[.nodes[] | {node_id,status,branch,error}]' <<<"$detail"
    if jq -e '.status == "failed"' <<<"$detail" >/dev/null; then
      printf 'Check the failed run and the repository before repeating the test.\n' >&2
      exit 1
    fi
    if url=$(jq -er '.nodes[] | select(.node_id=="issue" and .status=="succeeded") | .outputs.url' <<<"$detail"); then
      printf 'Created issue: %s\n' "$url"
      exit 0
    fi
  done
  sleep 5
done
printf 'No confirmed issue yet. Check worker logs and the repository before retrying.\n' >&2
exit 1
