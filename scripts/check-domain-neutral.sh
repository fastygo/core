#!/usr/bin/env bash
# Fails when CRM-specific names or rules appear in core production code.
# Test files and test fixtures may use domain examples and are excluded.
set -euo pipefail
cd "$(dirname "$0")/.."
pattern='\b(deals?|pipeline|stage|crm)\b|markManaged|fastygo/crm'
files=$(git ls-files --cached --others --exclude-standard '*.go' '*.svelte' '*.ts' '*.css' '*.html' | grep -Ev '(_test\.go|\.test\.ts|/testdata/|^tools/)' || true)
if [ -z "$files" ]; then
  echo "no source files found" >&2
  exit 1
fi
if hits=$(echo "$files" | xargs grep -n -i -E "$pattern" | grep -v 'StageTrash'); then
  echo "CRM-specific names found in core code; move domain rules to the module (panel.FieldPolicy):" >&2
  echo "$hits" >&2
  exit 1
fi
echo "OK: core code is domain-neutral."
