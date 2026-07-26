#!/usr/bin/env bash
set -euo pipefail

KUBECTL="${KUBECTL:-kubectl}"
K8S_NS="${K8S_NS:-durapay}"
API_LOCAL_PORT="${API_LOCAL_PORT:-18081}"
ADMIN_LOCAL_PORT="${ADMIN_LOCAL_PORT:-18082}"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PID_DIR="${ROOT_DIR}/tmp"
PID_FILE="${PID_DIR}/k8s-pf.pids"
MODE="${1:-foreground}"

mkdir -p "${PID_DIR}"

kill_port_listeners() {
  local port="$1"
  local pids
  pids="$(lsof -nP -tiTCP:"${port}" -sTCP:LISTEN 2>/dev/null || true)"
  if [[ -n "${pids}" ]]; then
    # shellcheck disable=SC2086
    kill ${pids} 2>/dev/null || true
  fi
}

stop_forwards() {
  if [[ -f "${PID_FILE}" ]]; then
    while read -r pid; do
      [[ -n "${pid}" ]] || continue
      kill "${pid}" 2>/dev/null || true
    done < "${PID_FILE}"
    rm -f "${PID_FILE}"
  fi
  kill_port_listeners "${API_LOCAL_PORT}"
  kill_port_listeners "${ADMIN_LOCAL_PORT}"
  echo "{\"level\":\"info\",\"msg\":\"port-forward stopped\"}"
}

start_forwards() {
  stop_forwards >/dev/null
  : > "${PID_FILE}"

  local api_pid admin_pid i

  echo "{\"level\":\"info\",\"msg\":\"port-forward api\",\"local\":${API_LOCAL_PORT},\"remote\":8081}"
  nohup ${KUBECTL} -n "${K8S_NS}" port-forward svc/api "${API_LOCAL_PORT}:8081" >/dev/null 2>&1 &
  api_pid=$!
  disown "${api_pid}" 2>/dev/null || true
  echo "${api_pid}" >> "${PID_FILE}"

  echo "{\"level\":\"info\",\"msg\":\"port-forward admin\",\"local\":${ADMIN_LOCAL_PORT},\"remote\":8082}"
  nohup ${KUBECTL} -n "${K8S_NS}" port-forward svc/admin "${ADMIN_LOCAL_PORT}:8082" >/dev/null 2>&1 &
  admin_pid=$!
  disown "${admin_pid}" 2>/dev/null || true
  echo "${admin_pid}" >> "${PID_FILE}"

  for i in 1 2 3 4 5 6 7 8 9 10; do
    if lsof -nP -tiTCP:"${API_LOCAL_PORT}" -sTCP:LISTEN >/dev/null 2>&1 \
      && lsof -nP -tiTCP:"${ADMIN_LOCAL_PORT}" -sTCP:LISTEN >/dev/null 2>&1; then
      break
    fi
    sleep 0.5
  done

  echo "{\"level\":\"info\",\"msg\":\"ready\",\"api\":\"http://localhost:${API_LOCAL_PORT}\",\"admin\":\"http://localhost:${ADMIN_LOCAL_PORT}\"}"
}

foreground_forwards() {
  stop_forwards >/dev/null

  cleanup() {
    stop_forwards >/dev/null
  }
  trap cleanup EXIT INT TERM

  echo "{\"level\":\"info\",\"msg\":\"port-forward api\",\"local\":${API_LOCAL_PORT},\"remote\":8081}"
  ${KUBECTL} -n "${K8S_NS}" port-forward svc/api "${API_LOCAL_PORT}:8081" &
  echo "{\"level\":\"info\",\"msg\":\"port-forward admin\",\"local\":${ADMIN_LOCAL_PORT},\"remote\":8082}"
  ${KUBECTL} -n "${K8S_NS}" port-forward svc/admin "${ADMIN_LOCAL_PORT}:8082" &

  echo "{\"level\":\"info\",\"msg\":\"ready\",\"api\":\"http://localhost:${API_LOCAL_PORT}\",\"admin\":\"http://localhost:${ADMIN_LOCAL_PORT}\"}"
  wait
}

case "${MODE}" in
  start)
    start_forwards
    ;;
  stop)
    stop_forwards
    ;;
  foreground|"")
    foreground_forwards
    ;;
  *)
    echo "{\"level\":\"error\",\"msg\":\"unknown mode\",\"mode\":\"${MODE}\",\"usage\":\"start|stop|foreground\"}" >&2
    exit 1
    ;;
esac
