"""Fail the gate if backend statement coverage falls below the project threshold."""
from pathlib import Path

covered = statements = 0
for line in Path("var/coverage.out").read_text().splitlines()[1:]:
    _, count, visits = line.split()
    statements += int(count)
    if int(visits) > 0:
        covered += int(count)
percent = covered / statements * 100 if statements else 0
print(f"Backend coverage {percent:.1f}% (minimum 55.0%).")
if percent < 55:
    raise SystemExit(1)
