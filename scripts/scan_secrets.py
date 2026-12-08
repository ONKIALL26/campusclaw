"""Detect common literal credentials in unignored project files."""
import re
import subprocess
from pathlib import Path

patterns = [
    re.compile(r"-----BEGIN (?:RSA |OPENSSH |EC |DSA )?PRIVATE KEY-----"),
    re.compile(r"(?:ghp_|gho_|github_pat_|sk-(?:proj-)?)[A-Za-z0-9_-]{24,}"),
    re.compile(r"(?m)^(?:LLM_API_KEY|MCP_TOKEN|ACCOUNT_PASSWORD)\s*=\s*['\"]?[A-Za-z0-9_-]{24,}")
]
git = subprocess.check_output(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"])
found = set()
for filename in set(git.decode().split("\0")) - {""}:
    if filename == "scripts/scan_secrets.py":
        continue
    file = Path(filename)
    if not file.is_file() or file.stat().st_size > 1_000_000:
        continue
    try:
        content = file.read_text("utf-8")
    except UnicodeDecodeError:
        continue
    for number, line in enumerate(content.splitlines(), start=1):
        if any(pattern.search(line) for pattern in patterns):
            found.add((filename, number))
for filename, number in sorted(found):
    print(f"{filename}:{number}: possible literal credential")
if found:
    raise SystemExit(1)
print("No matching credential literals found.")
