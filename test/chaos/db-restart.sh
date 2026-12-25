#!/usr/bin/env bash
# Chaos: Postgres restart → CP recovers (may need CP restart if pool is wedged).
# Expected: see docs/user/chaos.md
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=lib.sh
source "$DIR/lib.sh"

OWN_SETUP=0
if [[ "${1:-}" == "--setup" ]] || ! curl -sf "${NORIX_CP_URL}/healthz" >/dev/null 2>&1; then
  chaos_setup 1
  OWN_SETUP=1
  trap '[[ "$OWN_SETUP" == "1" ]] && chaos_teardown' EXIT
fi

chaos_log "restarting postgres"
"${COMPOSE[@]}" restart postgres
# Wait for PG health, then CP healthz (restart CP if needed).
local_i=0
while (( local_i < 90 )); do
  if "${COMPOSE[@]}" exec -T postgres pg_isready -U norix -d norix >/dev/null 2>&1; then
    break
  fi
  sleep 2
  local_i=$((local_i + 2))
done

if ! curl -sf "${NORIX_CP_URL}/healthz" >/dev/null 2>&1; then
  chaos_log "CP unhealthy after DB blip — restarting control-plane"
  "${COMPOSE[@]}" restart control-plane
fi
wait_http_ok "${NORIX_CP_URL}/healthz" 120

# /healthz does not use the database, so the first sign-ins may still find it starting. The answer must
# be "unavailable", never "wrong password".
unset CHAOS_SESSION
SESSION=""
for _ in $(seq 30); do
  answer="$(norix_rpc "v1.AuthService/Login" "$(jq -nc --arg e "$ADMIN_EMAIL" --arg p "$ADMIN_PASSWORD" '{email:$e,password:$p}')" || true)"
  SESSION="$(jq -r '.token // empty' <<<"$answer")"
  [[ -n "$SESSION" ]] && break
  [[ "$(jq -r '.code // empty' <<<"$answer")" == unavailable ]] || chaos_fail "sign in with the database down: $answer"
  sleep 1
done
[[ -n "$SESSION" ]] || chaos_fail "cannot sign in after the database restart"
wait_nodes_online "$SESSION" 1 180 >/dev/null
chaos_log "OK db-restart: healthz + ≥1 online agent"
