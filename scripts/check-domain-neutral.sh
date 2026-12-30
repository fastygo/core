#!/usr/bin/env bash
# Fails when core depends on a domain module or contains CRM-specific names or rules.
# Test files and test fixtures may use domain examples and are excluded.
set -euo pipefail
cd "$(dirname "$0")/.."

deps=$(go list -deps ./...)
if hits=$(printf '%s\n' "$deps" | grep -E '(^|/)fastygo/(crm|cms|adminity)(/|$)|(^|/)adminity(/|$)'); then
  echo "Core depends on domain modules:" >&2
  echo "$hits" >&2
  exit 1
fi

python3 - <<'PY'
import os
import re
import subprocess
import sys

extensions = {".go", ".svelte", ".ts", ".tsx", ".js", ".css", ".html"}
excluded = re.compile(r"(_test\.go|\.(test|spec)\.(ts|tsx|js)|(^|/)(testdata|tests?|__tests__|fixtures)/|^tools/)")
identifiers = re.compile(r"\b(?:deals|crm)\.|\bpipeline_id\b|\bmarkManaged\b", re.IGNORECASE)
deals = re.compile(r"\bdeals?\b", re.IGNORECASE)
go_tokens = re.compile(
    r"""//[^\n]*|/\*.*?\*/|"(?:\\.|[^"\\\n])*"|`[^`]*`|'(?:\\.|[^'\\\n])*'""",
    re.DOTALL,
)

listed = subprocess.check_output(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"])
files = sorted({
    f for f in listed.decode().split("\0")
    if f and os.path.splitext(f)[1] in extensions and not excluded.search(f) and os.path.isfile(f)
})
if not files:
    sys.exit("no source files found")

hits = []
for path in files:
    with open(path, encoding="utf-8") as fh:
        text = fh.read()
    lines = text.splitlines()

    def report(offset):
        line = text.count("\n", 0, offset) + 1
        hit = f"{path}:{line}:{lines[line - 1] if line <= len(lines) else ''}"
        if hit not in hits:
            hits.append(hit)

    for m in identifiers.finditer(text):
        report(m.start())
    if path.endswith(".go"):
        for token in go_tokens.finditer(text):
            value = token.group()
            if value[0] in ('"', "`"):
                m = deals.search(value)
                if m:
                    report(token.start() + m.start())

if hits:
    print("CRM-specific names found in core code; move domain rules to the module (panel.FieldPolicy):", file=sys.stderr)
    print("\n".join(hits), file=sys.stderr)
    sys.exit(1)
print("OK: core code is domain-neutral.")
PY
