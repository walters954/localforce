#!/usr/bin/env bash
# Run a whole sfdx project's Apex tests in localforce, read-only, and compare
# them per test method with a recorded Salesforce oracle.
#
# No Salesforce login is used. The project checkout is never written to:
# tests run with --read-only and configuration comes from --config.
#
# Usage:
#   scripts/oracle/project-local-check.sh --project DIR --profile DIR [--bin PATH] [--out-dir DIR]
#
#   --project  the sfdx project checkout (for example a vercel_salesforce clone)
#   --profile  folder with localforce.yml and oracle.json for that project
#              (default: projects/vercel_salesforce, oracle under reports/vercel_salesforce)
#   --out-dir  where local.json, comparison.json and comparison.csv go
#              (default: reports/<profile name>)
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
PROJECT=""
PROFILE="$REPO_ROOT/projects/vercel_salesforce"
BIN="${LOCALFORCE_BIN:-}"
OUT_DIR=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --project) PROJECT="$(cd "$2" && pwd)"; shift 2 ;;
    --profile) PROFILE="$(cd "$2" && pwd)"; shift 2 ;;
    --bin) BIN="$2"; shift 2 ;;
    --out-dir) OUT_DIR="$2"; shift 2 ;;
    -h|--help) sed -n '2,17p' "$0"; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done
[[ -n "$PROJECT" ]] || { echo "--project is required" >&2; exit 2; }
NAME="$(basename "$PROFILE")"
OUT_DIR="${OUT_DIR:-$REPO_ROOT/reports/$NAME}"
ORACLE="$REPO_ROOT/reports/$NAME/oracle.json"
mkdir -p "$OUT_DIR"

if [[ -z "$BIN" ]]; then
  BIN="$REPO_ROOT/bin/localforce"
  echo "==> Building $BIN"
  pkg=./cmd/localforce
  [[ -d "$REPO_ROOT/cmd/localforce" ]] || pkg=./cmd/glade
  (cd "$REPO_ROOT" && CGO_ENABLED=1 go build -o "$BIN" "$pkg")
fi

before="$(cd "$PROJECT" && git status --porcelain --ignored 2>/dev/null | shasum | cut -c1-12 || true)"
echo "==> Running every test class in $PROJECT (read-only)"
set +e
"$BIN" test --project "$PROJECT" --config "$PROFILE/localforce.yml" --read-only --json --no-progress \
  --test-timeout 120s >"$OUT_DIR/local.json" 2>"$OUT_DIR/local.stderr.txt"
code=$?
set -e
after="$(cd "$PROJECT" && git status --porcelain --ignored 2>/dev/null | shasum | cut -c1-12 || true)"
if [[ "$before" != "$after" ]]; then
  echo "error: the project checkout changed during the run" >&2
  exit 1
fi
if [[ $code -ne 0 && $code -ne 100 ]]; then
  echo "localforce exited with $code; see $OUT_DIR/local.stderr.txt" >&2
  exit 1
fi
python3 - "$OUT_DIR/local.json" <<'EOF'
import json, sys
print("==> Local summary:", json.load(open(sys.argv[1])).get("summary"))
EOF

if [[ -f "$ORACLE" ]]; then
  python3 "$REPO_ROOT/scripts/oracle/compare_project.py" --oracle "$ORACLE" --local "$OUT_DIR/local.json" --out-dir "$OUT_DIR"
else
  echo "No oracle at $ORACLE; record one with scripts/oracle/project_oracle.py (local only)."
fi
