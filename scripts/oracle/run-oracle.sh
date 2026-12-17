#!/usr/bin/env bash
# Record Salesforce's real result for a sample project as a localforce fixture.
#
# LOCAL ONLY. This uses your own `sf` CLI login. It never runs in CI and no
# Salesforce credentials belong in this repository.
#
# What it does:
#   1. Checks that the Dev Hub is on the allowlist and connected.
#   2. Creates a 1-day scratch org from that Dev Hub.
#   3. Deploys the sample project and runs its Apex test class there.
#   4. Normalizes the result (no org IDs, usernames, URLs, or timings) and
#      writes it to <project>/oracle/expected.json.
#   5. Deletes the scratch org (pass --keep-org to keep it).
#
# Usage:
#   scripts/oracle/run-oracle.sh [--project DIR] [--class NAME] [--keep-org]
#
# Raw `sf` output is kept under <project>/.oracle-runs/ (git-ignored) because
# it contains org-specific identifiers.
set -euo pipefail

DEV_HUB="${LOCALFORCE_DEV_HUB:-vc-review-de}"
ALLOWED_DEV_HUBS=("vc-review-de")
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
PROJECT="$REPO_ROOT/examples/oracle-sample"
TEST_CLASS="AccountTierServiceTest"
KEEP_ORG=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --project) PROJECT="$(cd "$2" && pwd)"; shift 2 ;;
    --class) TEST_CLASS="$2"; shift 2 ;;
    --keep-org) KEEP_ORG=1; shift ;;
    -h|--help) sed -n '2,22p' "$0"; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [[ -n "${CI:-}" || -n "${GITHUB_ACTIONS:-}" ]]; then
  echo "run-oracle.sh is local only and refuses to run in CI." >&2
  exit 2
fi

allowed=0
for hub in "${ALLOWED_DEV_HUBS[@]}"; do [[ "$DEV_HUB" == "$hub" ]] && allowed=1; done
if [[ $allowed -ne 1 ]]; then
  echo "Dev Hub '$DEV_HUB' is not on the allowlist (${ALLOWED_DEV_HUBS[*]})." >&2
  exit 2
fi

command -v sf >/dev/null || { echo "sf CLI not found" >&2; exit 2; }
export FORCE_COLOR=0 NO_COLOR=1 SF_AUTOUPDATE_DISABLE=true SF_HIDE_RELEASE_NOTES=true SF_DISABLE_TELEMETRY=true

# Extract a JSON value from sf output that may have warnings or color codes.
json_get() {
  python3 -c '
import json, re, sys
text = re.sub(r"\x1b\[[0-9;]*m", "", sys.stdin.read())
doc = json.loads(text[text.find("{"):])
for key in sys.argv[1].split("."):
    doc = doc[int(key)] if isinstance(doc, list) else doc.get(key)
print("" if doc is None else doc)
' "$1"
}

echo "==> Checking Dev Hub $DEV_HUB"
hub_json="$(sf org display --target-org "$DEV_HUB" --json 2>/dev/null || true)"
status="$(printf '%s' "$hub_json" | json_get result.connectedStatus 2>/dev/null || true)"
if [[ "$status" != "Connected" ]]; then
  echo "Dev Hub $DEV_HUB is not connected (status: ${status:-unknown}). Run: sf org login web --alias $DEV_HUB --set-default-dev-hub" >&2
  exit 2
fi

RUN_ID="$(date -u +%Y%m%dT%H%M%SZ)"
ALIAS="localforce-oracle-$RUN_ID"
RUN_DIR="$PROJECT/.oracle-runs/$RUN_ID"
mkdir -p "$RUN_DIR" "$PROJECT/oracle"

cleanup() {
  if [[ $KEEP_ORG -eq 0 ]]; then
    echo "==> Deleting scratch org $ALIAS"
    sf org delete scratch --target-org "$ALIAS" --no-prompt >/dev/null 2>&1 || echo "warning: could not delete $ALIAS; delete it with: sf org delete scratch --target-org $ALIAS --no-prompt" >&2
  else
    echo "==> Keeping scratch org $ALIAS"
  fi
}

echo "==> Creating scratch org $ALIAS from $DEV_HUB"
cd "$PROJECT"
sf org create scratch \
  --target-dev-hub "$DEV_HUB" \
  --definition-file config/project-scratch-def.json \
  --alias "$ALIAS" \
  --duration-days 1 \
  --no-track-source \
  --wait 20 \
  --json >"$RUN_DIR/create.json" 2>"$RUN_DIR/create.err" || { cat "$RUN_DIR/create.err" >&2; echo "scratch org creation failed; see $RUN_DIR/create.json" >&2; exit 1; }
trap cleanup EXIT

echo "==> Deploying $PROJECT"
sf project deploy start --target-org "$ALIAS" --source-dir force-app --wait 20 --json \
  >"$RUN_DIR/deploy.json" 2>"$RUN_DIR/deploy.err" || { echo "deploy failed; see $RUN_DIR/deploy.json" >&2; exit 1; }

echo "==> Running $TEST_CLASS in the scratch org"
# A failing test is a valid oracle result, so a non-zero exit here is expected
# when the sample contains intentional failures.
sf apex run test --target-org "$ALIAS" --class-names "$TEST_CLASS" --result-format json --wait 20 \
  >"$RUN_DIR/test.json" 2>"$RUN_DIR/test.err" || true

api_version="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["sourceApiVersion"])' sfdx-project.json)"
edition="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["edition"])' config/project-scratch-def.json)"
sf_version="$(sf --version 2>/dev/null | grep -o '@salesforce/cli/[0-9.]*' | head -1)"
python3 "$REPO_ROOT/scripts/oracle/normalize.py" salesforce "$RUN_DIR/test.json" \
  --meta "capturedAt=$(date -u +%Y-%m-%d)" \
  --meta "testClass=$TEST_CLASS" \
  --meta "org=scratch:$edition" \
  --meta "sourceApiVersion=$api_version" \
  --meta "sfCli=${sf_version:-unknown}" \
  >"$PROJECT/oracle/expected.json"

echo "==> Wrote $PROJECT/oracle/expected.json"
python3 -c '
import json, sys
doc = json.load(open(sys.argv[1]))
for t in doc["tests"]:
    print("   %-5s  %s.%s" % (t["outcome"], t["className"], t["methodName"]))
' "$PROJECT/oracle/expected.json"
