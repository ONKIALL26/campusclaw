#!/bin/sh
# Rehearse the local quality gate in a disposable copy, leaving the repository intact.
set -eu
cd "$(dirname "$0")/.."
root="$(pwd)"
out="${1:-$root/var/gate-drill}"
case "$out" in /*) ;; *) out="$root/$out";; esac
mkdir -p "$out"
temp="$(mktemp -d)"
trap 'rm -rf -- "$temp"' EXIT
for entry in backend frontend apitest scripts Makefile go.mod go.sum; do
  if [ "$entry" = frontend ]; then
    mkdir "$temp/frontend"
    cp -R frontend/src frontend/index.html frontend/vite.config.js frontend/package*.json frontend/tsconfig.json "$temp/frontend/"
    ln -s "$root/frontend/node_modules" "$temp/frontend/node_modules"
  else
    cp -R "$entry" "$temp/"
  fi
done
cd "$temp"
# A benign failing assertion reproduces the failure path; application code stays intact.
python3 - <<'PY'
from pathlib import Path
p=Path("backend/acceptance_test.go")
s=p.read_text()
marker='if len(x.Token) != 64 {'
assert s.count(marker)==1
p.write_text(s.replace(marker,'if len(x.Token) != 63 {',1))
PY
red=0
make check > "$out/red.txt" 2>&1 || red=$?
printf 'make check exit=%s\n' "$red" >> "$out/red.txt"
if [ "$red" = 0 ] || ! grep -q 'unexpected token length: 64' "$out/red.txt"; then
  printf 'The intentional failing assertion was not observed.\n' >&2
  exit 1
fi
cp "$root/backend/acceptance_test.go" backend/acceptance_test.go
green=0
make check > "$out/green.txt" 2>&1 || green=$?
printf 'make check exit=%s\n' "$green" >> "$out/green.txt"
printf 'Evidence: %s (red %s, green %s)\n' "$out" "$red" "$green"
exit "$green"
