#!/usr/bin/env bash
# Creates a real GitHub issue and posts its title and URL to Slack.
set -euo pipefail

if (( $# != 2 )); then
  printf 'Usage: bash scripts/test-gmail-github.sh OWNER/REPO SLACK_CHANNEL_ID\n' >&2
  exit 2
fi
repository=${1:?Pass the target GitHub repository as OWNER/REPO}
channel=$2
if [[ ! "$channel" =~ ^[CG][A-Z0-9]+$ ]]; then
  printf 'Pass a Slack channel ID such as C0123456789, not a channel name.\n' >&2
  exit 2
fi
port=${AREA_WEB_PORT:-8000}
[[ "$port" =~ ^[0-9]+$ ]] || exit 1
base="http://localhost:$port/api"
subject="Bug AREA $(openssl rand -hex 6)"
printf 'A matching email will create a real issue in %s and post to Slack channel %s.\n' "$repository" "$channel"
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

subscriptions=$(api /subscriptions)
for service in gmail github slack; do
  if ! jq -e --arg service "$service" 'any(.subscriptions[]; .service_id == $service and .status == "active")' <<<"$subscriptions" >/dev/null; then
    printf 'Connect %s to this AREA account first.\n' "$service" >&2
    exit 1
  fi
done

# Match a unique subject and never publish a real message body.
draft=$(jq -n --arg repo "$repository" --arg subject "$subject" --arg channel "$channel" '{
  name:$subject,
  trigger:{id:"mail",service_id:"gmail",capability_id:"message.received",parameters:{}},
  reactions:[],
  condition:{id:"test_mail",left:"{{ mail.subject }}",operator:"equals",right:$subject,
    then:[
      {id:"issue",service_id:"github",capability_id:"issue.create",
        parameters:{repository:$repo,title:"{{ mail.subject }}",body:"AREA Gmail trigger test."}},
      {id:"notify",service_id:"slack",capability_id:"message.post",
        parameters:{channel:$channel,message:"{{ issue.title }}\n{{ issue.url }}"}}
    ],
    else:[]}
}')
workflow=$(api /workflows -d "$draft" | jq -er '.id')
api "/workflows/$workflow" -X PATCH -d '{"enabled":true}' | jq -e '.enabled' >/dev/null
printf 'Workflow %s is active.\n' "$workflow"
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
    if jq -e '.status == "succeeded" and any(.nodes[]; .node_id == "test_mail" and .branch == "else")' <<<"$detail" >/dev/null; then
      continue
    fi
    url=$(jq -r '.nodes[] | select(.node_id == "issue" and .status == "succeeded") | .outputs.url | strings' <<<"$detail")
    if [[ -n "$url" ]]; then
      printf 'Created issue: %s\n' "$url"
    fi
    if [[ -n "$url" ]] && message_id=$(jq -er --arg channel "$channel" '
      select(.status == "succeeded") | .nodes[]
      | select(.node_id == "notify" and .status == "succeeded" and .outputs.channel == $channel)
      | .outputs.message_id | strings | select(length > 0)
    ' <<<"$detail"); then
      printf 'Slack channel: %s, message ID: %s\n' "$channel" "$message_id"
      exit 0
    fi
    printf 'Delivery unconfirmed. Check run %s, repository %s and Slack channel %s before retrying.\n' "$id" "$repository" "$channel" >&2
    exit 1
  done
  sleep 5
done
printf 'Timed out. Check worker logs, repository %s and Slack channel %s before retrying.\n' "$repository" "$channel" >&2
exit 1
