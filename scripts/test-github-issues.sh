#!/usr/bin/env bash
# Use a dedicated test repository. The issue and comment remain on GitHub.
set -euo pipefail

if (( $# < 1 || $# > 2 )) || [[ ! $1 =~ ^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$ || $1 == */. || $1 == */.. || ${2:---live} != --@(live|denied) ]]; then
  printf 'Usage: bash scripts/test-github-issues.sh OWNER/REPO [--denied]\n' >&2
  exit 2
fi
repository=$1
mode=${2:---live}
port=${AREA_WEB_PORT:-8000}
[[ "$port" =~ ^[0-9]+$ ]] || exit 2
base="http://localhost:$port/api"
subject="AREA issue test $(openssl rand -hex 8)"
if [[ $mode == --live ]]; then
  printf 'This creates an issue and a comment in %s. Use an isolated local worker.\n' "$repository"
  gh auth status --hostname github.com >/dev/null
fi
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
workflow=
trap cleanup EXIT
trap 'exit 130' INT TERM

draft=$(jq -n --arg repo "$repository" --arg subject "$subject" '{
  name:$subject,
  trigger:{id:"opened",service_id:"github",capability_id:"issue.opened",parameters:{repository:$repo}},
  reactions:[],
  condition:{id:"match",left:"{{ opened.title }}",operator:"equals",right:$subject,
    then:[{id:"reply",service_id:"github",capability_id:"issue.comment",
      parameters:{repository:$repo,number:"{{ opened.number }}",body:$subject}}],
    else:[]}
}')
workflow=$(api /workflows -d "$draft" | jq -er '.id')
api "/workflows/$workflow" -X PATCH -d '{"enabled":true}' | jq -e '.enabled' >/dev/null
if [[ $mode == --live ]]; then
  sleep 2
  number=$(gh api "repos/$repository/issues" -f title="$subject" -f body="AREA workflow verification" --jq .number)
  [[ $number =~ ^[1-9][0-9]*$ ]] || exit 1
  printf 'Created issue #%s. Waiting for workflow %s.\n' "$number" "$workflow"
fi

# Fail closed if the dedicated test repository has too many runs to count.
details() {
  local runs id
  runs=$(api "/workflows/$workflow/runs?limit=100") || return 1
  jq -e '.next_cursor == null' <<<"$runs" >/dev/null || return 1
  for id in $(jq -r '.runs[].id' <<<"$runs"); do
    api "/runs/$id" || return 1
  done
}

deadline=$((SECONDS + 300))
while (( SECONDS < deadline )); do
  runs=$(details | jq -s .)
  if [[ $mode == --denied ]]; then
    if jq -e 'any(.[]; .status=="failed" and any(.nodes[]; .node_id=="opened" and
      (.error.code=="repository_unavailable" or .error.code=="insufficient_permissions")) and
      any(.nodes[]; .node_id=="reply" and .status=="skipped"))' <<<"$runs" >/dev/null; then
      printf 'Access denied and comment skipped.\n'
      exit 0
    fi
  elif url=$(jq -er --argjson n "$number" '.[] | select(.status=="succeeded" and
    any(.nodes[]; .node_id=="opened" and .outputs.number==$n)) | .nodes[] |
    select(.node_id=="reply" and .status=="succeeded") | .outputs.url | strings' <<<"$runs"); then
    printf 'Comment posted at %s\n' "$url"
    read -rp 'Restart the isolated worker now, then press Enter to check for duplicates. ' _
    sleep 75
    details | jq -se --argjson n "$number" '[.[] | select(any(.nodes[]; .node_id=="opened" and .outputs.number==$n))] | length==1' >/dev/null
    gh api --paginate "repos/$repository/issues/$number/comments" |
      jq -se --arg body "$subject" --arg url "$url" '[.[][] | select(.body==$body) | .html_url] == [$url]' >/dev/null
    printf 'One run and one matching comment after the restart window.\n'
    exit 0
  fi
  sleep 5
done
printf 'Timed out. Check workflow %s and GitHub before retrying.\n' "$workflow" >&2
exit 1
