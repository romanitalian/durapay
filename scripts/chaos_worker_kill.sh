#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
COMPOSE="docker compose -f ${ROOT}/deploy/compose/docker-compose.yaml --env-file ${ROOT}/.env"
BASE_URL="${E2E_BASE_URL:-http://localhost:18080}"

echo '{"level":"info","msg":"chaos: placing order before worker kill"}'
ORDER_JSON="$(curl -sf -X POST "${BASE_URL}/v1/orders" \
  -H 'Content-Type: application/json' \
  -d '{"customer_id":"chaos","amount_cents":777,"email":"chaos@example.com","phone":"+1","device_token":"chaos"}')"
ORDER_ID="$(python3 -c 'import json,sys; print(json.load(sys.stdin)["order_id"])' <<<"${ORDER_JSON}")"
echo "{\"level\":\"info\",\"msg\":\"chaos: order created\",\"order_id\":\"${ORDER_ID}\"}"

echo '{"level":"info","msg":"chaos: killing worker"}'
${COMPOSE} kill worker || true
sleep 2
echo '{"level":"info","msg":"chaos: restarting worker"}'
${COMPOSE} up -d worker

echo '{"level":"info","msg":"chaos: waiting for order completion"}'
DEADLINE=$((SECONDS + 60))
while (( SECONDS < DEADLINE )); do
  STATUS="$(curl -sf "${BASE_URL}/v1/orders/${ORDER_ID}" | python3 -c 'import json,sys; print(json.load(sys.stdin)["status"])')"
  if [[ "${STATUS}" == "completed" ]]; then
    echo '{"level":"info","msg":"chaos: recovered and completed"}'
    exit 0
  fi
  sleep 1
done

echo '{"level":"error","msg":"chaos: order did not complete after recovery"}'
exit 1
