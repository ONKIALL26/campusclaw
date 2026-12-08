#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
export DEMO_MODE=1
export DB_DRIVER=sqlite
export DB_DSN="${DB_DSN:-file:var/campusclaw.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)}"
app_port="${LOCAL_APP_PORT:-8080}"
mcp_port="${LOCAL_MCP_PORT:-8091}"
export MCP_URL="http://127.0.0.1:$mcp_port/mcp"
mcp_pid=
app_pid=
cleanup() {
  if [ -n "$app_pid" ]; then kill "$app_pid" 2>/dev/null || :; fi
  if [ -n "$mcp_pid" ]; then kill "$mcp_pid" 2>/dev/null || :; fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Only the app seeds SQLite. Wait for its migration to finish before opening it from MCP.
APP_ADDR="127.0.0.1:$app_port" var/campusclaw app &
app_pid=$!
tries=0
until HEALTH_PORT="$app_port" var/campusclaw health; do
  if ! kill -0 "$app_pid" 2>/dev/null || [ "$tries" -ge 30 ]; then
    printf 'CampusClaw app did not become ready.\n' >&2
    exit 1
  fi
  tries=$((tries + 1))
  sleep 1
done
APP_ADDR="127.0.0.1:$mcp_port" var/campusclaw mcp &
mcp_pid=$!
tries=0
until HEALTH_PORT="$mcp_port" var/campusclaw health; do
  if ! kill -0 "$mcp_pid" 2>/dev/null || [ "$tries" -ge 30 ]; then
    printf 'CampusClaw MCP did not become ready.\n' >&2
    exit 1
  fi
  tries=$((tries + 1))
  sleep 1
done
printf 'CampusClaw: http://127.0.0.1:%s/\n' "$app_port"
wait "$app_pid"
