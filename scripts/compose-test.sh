#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
project="campusclaw-ci-$$"
export HTTP_PORT="${TEST_HTTP_PORT:-18080}"
export DEMO_MODE=1 COOKIE_SECURE=0
export LLM_BASE_URL='' LLM_API_KEY='' LLM_MODEL=''
trap 'docker compose -p "$project" down -v' EXIT
docker compose -p "$project" up --build -d --wait
python3 apitest/cases/live.py --url "http://127.0.0.1:$HTTP_PORT" --expect-vector
docker compose -p "$project" restart
docker compose -p "$project" up -d --wait
python3 apitest/cases/live.py --url "http://127.0.0.1:$HTTP_PORT" --read-only
