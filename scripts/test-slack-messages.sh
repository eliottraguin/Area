#!/usr/bin/env bash
# Use a dedicated test channel. A successful live test leaves two posts in Slack.
set -euo pipefail

if (( $# < 1 || $# > 2 )) || [[ ! $1 =~ ^[CG][A-Z0-9]+$ || ($# == 2 && $2 != --denied) ]]; then
  printf 'Usage: bash scripts/test-slack-messages.sh CHANNEL_ID [--denied]\n' >&2
  exit 2
fi
channel=$1
mode=${2:---live}
port=${AREA_WEB_PORT:-8000}
[[ $port =~ ^[0-9]{1,5}$ ]] && (( 10#$port > 0 && 10#$port < 65536 )) || exit 2
base="http://localhost:$port/api"
report="AREA test $(openssl rand -hex 8)"
if [[ $mode == --live ]]; then
  printf 'Use an empty test channel. AREA will acknowledge the test message in %s.\n' "$channel"
fi
read -rp 'AREA account email: ' email
read -rsp 'AREA password: ' password
printf '\n'
token=$(printf '%s' "$password" | jq -Rs --arg email "$email" '{email:$email,password:.}' |
  curl -fsS --max-time 15 -H 'Content-Type: application/json' --data-binary @- "$base/sessions" |
  jq -er '.token | strings | select(length>0)')
unset password

api() {
  printf 'Authorization: Bearer %s\n' "$token" |
    curl -fsS --max-time 15 -H @- -H 'Content-Type: application/json' "$base$1" "${@:2}"
}

# The live check runs on a dedicated local Compose stack. Read only the
# worker identity and cursor progress, never tokens or message bodies.
probe() {
  docker compose exec -T db psql -XqAt -U postgres -d area -v ON_ERROR_STOP=1 "$@"
}

worker_snapshot() {
  probe <<'SQL'
SELECT min(worker_id::text), clock_timestamp()
FROM poll_worker_capabilities
WHERE beat_at > clock_timestamp() - interval '15 seconds'
HAVING count(*) = 1;
SQL
}

verify_restart() {
  local previous current snapshot started ack progress deadline
  ack=$(jq -er '.nodes[] | select(.node_id=="ack") | .outputs.message_id' <<<"$result")
  snapshot=$(worker_snapshot)
  previous=${snapshot%%|*}
  if [[ -z $previous ]]; then
    printf 'Expected one active polling worker before restart.\n' >&2
    return 1
  fi
  read -rp 'Restart the isolated worker, then press Enter to verify a new read. ' _
  deadline=$((SECONDS + 300))
  current=
  while (( SECONDS < deadline )); do
    if [[ -z $current ]]; then
      snapshot=$(worker_snapshot)
      if [[ -n $snapshot && ${snapshot%%|*} != "$previous" ]]; then
        current=${snapshot%%|*}
        started=${snapshot#*|}
      fi
    fi
    if [[ -n $current ]]; then
      progress=$(probe -v worker="$current" -v workflow="$workflow" -v started="$started" -v ack="$ack" <<'SQL'
SELECT EXISTS (
  SELECT FROM hook_cursors c, poll_worker_capabilities w
  WHERE w.worker_id=:'worker'::uuid AND w.beat_at > clock_timestamp() - interval '15 seconds'
    AND c.workflow_id=:'workflow'::uuid AND c.updated_at > :'started'::timestamptz
    AND (c.cursor::jsonb->>'after')::bigint >= (:'ack'::numeric * 1000000)
);
SQL
)
      if [[ $progress == t ]]; then
        return 0
      fi
    fi
    sleep 5
  done
  printf 'No verified Slack read through the acknowledgement by a restarted worker.\n' >&2
  return 1
}

workflow=
cleanup() {
  if [[ -n $workflow ]]; then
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

draft=$(jq -n --arg channel "$channel" --arg report "$report" '{
  name:$report,
  trigger:{id:"post",service_id:"slack",capability_id:"message.posted",parameters:{channel:$channel}},
  reactions:[],
  condition:{id:"match",left:"{{ post.text }}",operator:"equals",right:$report,
    then:[{id:"ack",service_id:"slack",capability_id:"message.post",
      parameters:{channel:"{{ post.channel }}",message:"Received {{ post.message_id }}"}}],
    else:[]}
}')
workflow=$(api /workflows -d "$draft" | jq -er '.id')
api "/workflows/$workflow" -X PATCH -d '{"enabled":true}' | jq -e '.enabled' >/dev/null
if [[ $mode == --live ]]; then
  printf 'Send this exact message in %s from Slack and leave AREA clients closed.\n%s\n' "$channel" "$report"
fi

runs() { api "/workflows/$workflow/runs?limit=2"; }
deadline=$((SECONDS + 300))
while (( SECONDS < deadline )); do
  list=$(runs)
  if jq -e '.runs | length > 1' <<<"$list" >/dev/null; then
    printf 'Unexpected extra run. Check for other messages or a loop.\n' >&2
    exit 1
  fi
  if id=$(jq -er '.runs[0] | select(.status=="succeeded" or .status=="failed") | .id' <<<"$list"); then
    result=$(api "/runs/$id")
    if [[ $mode == --denied ]]; then
      jq -e '.status=="failed" and any(.nodes[]; .node_id=="post" and
        (.error.code=="slack_channel_unavailable" or .error.code=="insufficient_permissions")) and
        any(.nodes[]; .node_id=="ack" and .status=="skipped")' <<<"$result" >/dev/null
      printf 'Run %s recorded the denied channel and skipped the acknowledgement.\n' "$id"
      exit 0
    fi
    jq -e --arg report "$report" --arg channel "$channel" '
      .status=="succeeded" and
      (.nodes[] | select(.node_id=="post") | .outputs) as $post |
      (.nodes[] | select(.node_id=="ack") | .outputs) as $ack |
      $post.channel==$channel and $post.text==$report and ($post.user|length)>0 and
      ($post.message_id|length)>0 and $ack.channel==$channel and
      ($ack.message_id|length)>0 and $ack.message_id!=$post.message_id' <<<"$result" >/dev/null
    printf 'Run %s acknowledged the message.\n' "$id"
    verify_restart
    runs | jq -e --arg id "$id" '.next_cursor==null and [.runs[].id]==[$id]' >/dev/null
    printf 'Exactly one run after a verified post-restart read. Check Slack for one acknowledgement.\n'
    exit 0
  fi
  sleep 5
done
printf 'Timed out. Check workflow %s and Slack permissions.\n' "$workflow" >&2
exit 1
