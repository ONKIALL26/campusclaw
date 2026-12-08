#!/bin/sh
set -eu

export QDRANT_URL=http://127.0.0.1:6333
export QDRANT__SERVICE__HOST=127.0.0.1
export QDRANT__SERVICE__HTTP_PORT=6333
export QDRANT__STORAGE__STORAGE_PATH=/app/var/qdrant
export QDRANT__STORAGE__SNAPSHOTS_PATH=/app/var/snapshots
export QDRANT__TELEMETRY_DISABLED=true
export QDRANT__STORAGE__PERFORMANCE__MAX_SEARCH_THREADS=1

/qdrant/qdrant --config-path /qdrant/config/config.yaml &
vector_pid=$!
campusclaw hosted &
app_pid=$!

stop_children() {
    kill "$app_pid" "$vector_pid" 2>/dev/null || :
    wait "$app_pid" 2>/dev/null || :
    wait "$vector_pid" 2>/dev/null || :
}
trap 'stop_children; exit 143' TERM
trap 'stop_children; exit 130' INT

status=0
wait "$app_pid" || status=$?
stop_children
exit "$status"
