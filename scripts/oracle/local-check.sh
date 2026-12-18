#!/usr/bin/env bash
# Run a sample project's Apex tests in the localforce runtime and compare the
# result with the recorded Salesforce oracle fixture. No Salesforce login is
# used; this is what CI runs.
#
# Usage: scripts/oracle/local-check.sh [--project DIR] [--class NAME] [--bin PATH]
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
PROJECT="$REPO_ROOT/examples/oracle-sample"
TEST_CLASS="AccountTierServiceTest"
BIN="${LOCALFORCE_BIN:-}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --project) PROJECT="$(cd "$2" && pwd)"; shift 2 ;;
    --class) TEST_CLASS="$2"; shift 2 ;;
    --bin) BIN="$2"; shift 2 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [[ -z "$BIN" ]]; then
  BIN="$REPO_ROOT/bin/localforce"
  echo "==> Building $BIN"
  (cd "$REPO_ROOT" && CGO_ENABLED=1 go build -o "$BIN" ./cmd/localforce)
fi

EXPECTED="$PROJECT/oracle/expected.json"
[[ -f "$EXPECTED" ]] || { echo "missing oracle fixture $EXPECTED; run scripts/oracle/run-oracle.sh locally first" >&2; exit 2; }

OUT="$(mktemp -d)"
trap 'rm -rf "$OUT"' EXIT

echo "==> Running $TEST_CLASS locally"
"$BIN" check --project "$PROJECT"
# Exit code 100 means "tests ran and at least one failed", which is expected
# when the fixture records intentional failures. Anything else is an error.
set +e
"$BIN" test --project "$PROJECT" --class "$TEST_CLASS" --json --no-progress >"$OUT/local.json"
code=$?
set -e
if [[ $code -ne 0 && $code -ne 100 ]]; then
  echo "localforce test run failed with exit code $code" >&2
  cat "$OUT/local.json" >&2 || true
  exit 1
fi

python3 "$REPO_ROOT/scripts/oracle/normalize.py" localforce "$OUT/local.json" >"$OUT/actual.json"
python3 "$REPO_ROOT/scripts/oracle/compare.py" "$EXPECTED" "$OUT/actual.json"
