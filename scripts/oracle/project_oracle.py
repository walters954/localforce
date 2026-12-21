#!/usr/bin/env python3
"""Record Salesforce's real Apex test results for a whole sfdx project.

LOCAL ONLY. Uses your own `sf` login and an allowlisted Dev Hub. Never runs in
CI. The source project is never modified: the package directories are copied
to a staging folder first, because `sf` writes `.sf/` state into the project it
runs from.

Steps:
  1. Copy sfdx-project.json, config/ and the package directories to staging,
     keeping only metadata types a scratch org can take (see DEPLOY_TYPES).
  2. Create a one-day scratch org from the Dev Hub.
  3. Deploy with --ignore-errors (allowed only in non-production orgs), in
     passes, until a pass deploys nothing new. Every component failure is
     recorded.
  4. Run all local tests (RunLocalTests) and wait for the result.
  5. Write a normalized result file: per test method outcome, exception type,
     message and line, plus the test classes that could not be deployed and
     why. No org IDs, usernames, URLs or record IDs are written.
  6. Delete the scratch org, also on failure (unless --keep-org).

Usage:
  scripts/oracle/project_oracle.py --project DIR --out FILE [--scratch-def FILE]
      [--work DIR] [--keep-org] [--max-passes N]
"""

import argparse
import datetime as dt
import json
import os
import re
import shutil
import subprocess
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import oracle_staging  # noqa: E402

ALLOWED_DEV_HUBS = ["vc-review-de"]

# Metadata folders copied to staging. Others (profiles, layouts, flexipages,
# sites, networks, OAuth apps, reports, dashboards, ...) are not needed for Apex
# tests and fail on a fresh scratch org.
DEPLOY_TYPES = [
    "classes", "triggers", "objects", "customMetadata", "labels", "flows",
    "flowDefinitions", "workflows", "globalValueSets", "standardValueSets",
    "customPermissions", "groups", "queues", "email", "pages", "components",
    "staticresources", "namedCredentials", "externalCredentials",
    "platformEventChannels", "platformEventChannelMembers", "permissionsets",
    "approvalProcesses", "duplicateRules", "matchingRules", "assignmentRules",
    "autoResponseRules", "escalationRules", "sharingRules", "remoteSiteSettings",
    "customSettings", "settings",
]

ANSI = re.compile(r"\x1b\[[0-9;]*m")
LINE = re.compile(r"line (\d+), column \d+")
EXC = re.compile(r"^([A-Za-z_][\w.]*Exception): (.*)$", re.S)


SF_ID = re.compile(r"\b[a-zA-Z0-9]{5}0[a-zA-Z0-9]{9}([a-zA-Z0-9]{3})?\b")
EMAIL = re.compile(r"[\w.+-]+@[\w-]+(?:\.[\w-]+)+")


def scrub(text):
    """Remove org-specific values before anything is written: record IDs and
    emails (test users get org-unique usernames)."""
    return SF_ID.sub("<ID>", EMAIL.sub("<email>", text or ""))


def log(msg):
    print(f"==> {msg}", flush=True)


def sf(args, cwd, check=False, timeout=None):
    env = dict(os.environ, FORCE_COLOR="0", NO_COLOR="1", SF_AUTOUPDATE_DISABLE="true",
               SF_HIDE_RELEASE_NOTES="true", SF_DISABLE_TELEMETRY="true")
    proc = subprocess.run(["sf"] + args + ["--json"], cwd=cwd, env=env, capture_output=True,
                          text=True, timeout=timeout)
    text = ANSI.sub("", proc.stdout)
    start = text.find("{")
    doc = json.loads(text[start:]) if start >= 0 else {"status": proc.returncode, "raw": text, "stderr": proc.stderr}
    if check and proc.returncode != 0:
        raise RuntimeError(f"sf {' '.join(args[:3])} failed: {json.dumps(doc)[:2000]}")
    return doc


def stage(project, work, scratch_def):
    staging = os.path.join(work, "staging")
    if os.path.exists(staging):
        shutil.rmtree(staging)
    os.makedirs(staging)
    with open(os.path.join(project, "sfdx-project.json")) as fh:
        sfdx = json.load(fh)
    for pkg in sfdx.get("packageDirectories", []):
        src = os.path.join(project, pkg["path"])
        for root, dirs, _ in os.walk(src):
            rel = os.path.relpath(root, src)
            # Copy only allowlisted metadata folders found under any "default"-like
            # folder: <pkg>/main/default/<type>.
            for d in list(dirs):
                if d in DEPLOY_TYPES:
                    shutil.copytree(os.path.join(root, d), os.path.join(staging, pkg["path"], rel, d))
                    dirs.remove(d)
    with open(os.path.join(staging, "sfdx-project.json"), "w") as fh:
        json.dump({"packageDirectories": sfdx["packageDirectories"], "name": "oracle-staging",
                   "namespace": "", "sourceApiVersion": sfdx.get("sourceApiVersion", "62.0")}, fh, indent=2)
    os.makedirs(os.path.join(staging, "config"))
    shutil.copy(scratch_def, os.path.join(staging, "config", "project-scratch-def.json"))
    return staging, sfdx


def deploy_passes(staging, alias, max_passes, run_dir, resume_job=None):
    """Pass 1 deploys everything (or resumes a running deploy). Later passes
    retry only the components that failed, which helps when a component failed
    because something it needs deployed later in the same pass. Stops when a
    pass deploys nothing new."""
    failures = {}
    for n in range(1, max_passes + 1):
        if n == 1 and resume_job:
            log(f"Deploy pass 1 (resuming job {resume_job})")
            args = ["project", "deploy", "resume", "--job-id", resume_job, "--wait", "180"]
        elif n == 1:
            log("Deploy pass 1 (all components)")
            args = ["project", "deploy", "start", "--target-org", alias, "--source-dir",
                    *[p for p in os.listdir(staging) if os.path.isdir(os.path.join(staging, p)) and p not in (".sf", ".sfdx", "config")],
                    "--ignore-errors", "--ignore-conflicts", "--test-level", "NoTestRun", "--wait", "180"]
        else:
            retry = sorted(k for k in failures if not k.startswith("None:") and ":" in k)
            if not retry:
                break
            log(f"Deploy pass {n} (retrying {len(retry)} failed components)")
            meta = []
            for key in retry:
                meta += ["--metadata", key]
            args = ["project", "deploy", "start", "--target-org", alias, *meta,
                    "--ignore-errors", "--ignore-conflicts", "--test-level", "NoTestRun", "--wait", "180"]
        doc = sf(args, staging)
        with open(os.path.join(run_dir, f"deploy-{n}.json"), "w") as fh:
            json.dump(doc, fh)
        result = doc.get("result") or {}
        details = result.get("details") or {}
        fails = details.get("componentFailures") or []
        if isinstance(fails, dict):
            fails = [fails]
        succ = details.get("componentSuccesses") or []
        if isinstance(succ, dict):
            succ = [succ]
        new_failures = {}
        for f in fails:
            key = f"{f.get('componentType')}:{f.get('fullName')}"
            new_failures.setdefault(key, []).append(f.get("problem", ""))
        ok = len([s for s in succ if s.get("componentType") and s.get("fullName") != "package.xml"])
        log(f"  {ok} components deployed, {len(new_failures)} failed")
        if n == 1:
            failures = new_failures
        else:
            # Keep the latest problem for components that still fail; drop
            # the ones this pass deployed.
            deployed = {f"{s.get('componentType')}:{s.get('fullName')}" for s in succ}
            failures = {k: new_failures.get(k, v) for k, v in failures.items() if k not in deployed}
        if n > 1 and ok == 0:
            break
    return failures


def org_classes(alias, staging):
    doc = sf(["data", "query", "--target-org", alias, "--query",
              "SELECT Name FROM ApexClass WHERE NamespacePrefix = null"], staging)
    return {r["Name"] for r in (doc.get("result") or {}).get("records", [])}


def require_test_classes(alias, staging):
    """Stop before RunLocalTests when no test class reached the org. Salesforce
    answers that case with INVALID_INPUT 'No tests found', after the whole
    deploy has run."""
    doc = sf(["data", "query", "--target-org", alias, "--query",
              "SELECT COUNT() FROM ApexClass WHERE NamespacePrefix = null AND Name LIKE '%Test%'"], staging)
    if doc.get("status") != 0:
        raise RuntimeError(f"could not count test classes in the org: {json.dumps(doc)[:1000]}")
    count = (doc.get("result") or {}).get("totalSize") or 0
    log(f"{count} Apex classes with 'Test' in the name are in the org")
    if count == 0:
        raise RuntimeError("no Apex class with 'Test' in its name reached the org; see apex-left-out.json "
                           "and the deploy-*.json files for why")
    return count


def latest_test_run(alias, staging):
    doc = sf(["data", "query", "--target-org", alias, "--query",
              "SELECT AsyncApexJobId FROM ApexTestRunResult ORDER BY CreatedDate DESC LIMIT 1"], staging)
    recs = (doc.get("result") or {}).get("records") or []
    return recs[0]["AsyncApexJobId"] if recs else None


def run_tests(alias, staging, run_dir, run_id=None):
    if run_id:
        log(f"Waiting for the running test run {run_id}")
    else:
        log("Running RunLocalTests (async)")
        doc = sf(["apex", "run", "test", "--target-org", alias, "--test-level", "RunLocalTests"], staging, check=True)
        run_id = doc["result"]["testRunId"]
    deadline = time.time() + 4 * 3600
    errors = 0
    last = None
    while True:
        st = sf(["data", "query", "--target-org", alias, "--query",
                 "SELECT Status, ClassesCompleted, ClassesEnqueued, MethodsCompleted, MethodsFailed "
                 f"FROM ApexTestRunResult WHERE AsyncApexJobId = '{run_id}'"], staging)
        if st.get("status") != 0:
            errors += 1
            log(f"  status query failed ({errors}): {(st.get('message') or json.dumps(st))[:300]}")
            if errors >= 10:
                raise RuntimeError("could not read the test run status 10 times in a row")
        else:
            errors = 0
            recs = (st.get("result") or {}).get("records") or []
            if recs:
                r = recs[0]
                line = (f"  {r.get('Status')}: classes {r.get('ClassesCompleted')}/{r.get('ClassesEnqueued')}, "
                        f"methods {r.get('MethodsCompleted')}, failed {r.get('MethodsFailed')}")
                if line != last:
                    log(line)
                    last = line
                if r.get("Status") in ("Completed", "Failed", "Aborted"):
                    break
        if time.time() > deadline:
            raise RuntimeError("test run did not finish in 4 hours")
        time.sleep(45)
    res = sf(["apex", "get", "test", "--target-org", alias, "--test-run-id", run_id, "--result-format", "json"], staging)
    with open(os.path.join(run_dir, "tests.json"), "w") as fh:
        json.dump(res, fh)
    return res


def run_tests_sync(alias, staging, run_dir, classes):
    """Run each test class on its own with --synchronous. For when the org's
    async test queue does not start a RunLocalTests run. Same result rows as
    the async run; a class that cannot run is logged and skipped."""
    tests = []
    names = sorted(classes)
    log(f"Running {len(names)} test classes one at a time (synchronous)")
    for i, name in enumerate(names, 1):
        doc = sf(["apex", "run", "test", "--target-org", alias, "--class-names", name, "--synchronous"], staging)
        rows = (doc.get("result") or {}).get("tests") or []
        if not rows:
            log(f"  {name}: no test results ({(doc.get('message') or '')[:200]})")
        tests += rows
        if i % 10 == 0 or i == len(names):
            log(f"  {i}/{len(names)} classes, {len(tests)} methods, "
                f"{sum((t.get('Outcome') or '') != 'Pass' for t in tests)} not passing")
    res = {"status": 0, "result": {"summary": {"mode": "synchronous per class"}, "tests": tests}}
    with open(os.path.join(run_dir, "tests.json"), "w") as fh:
        json.dump(res, fh)
    return res


def normalize_tests(res):
    rows = []
    for t in (res.get("result") or {}).get("tests") or []:
        outcome = (t.get("Outcome") or "").lower()
        row = {
            "className": (t.get("ApexClass") or {}).get("Name") or (t.get("FullName") or ".").split(".")[0],
            "methodName": t.get("MethodName"),
            "outcome": {"pass": "pass", "fail": "fail", "compilefail": "compile_error", "skip": "skip"}.get(outcome, outcome),
        }
        if row["outcome"] != "pass":
            msg = scrub(t.get("Message") or "")
            m = EXC.match(msg)
            row["exceptionType"], row["message"] = (m.group(1), m.group(2)) if m else (None, msg or None)
            ln = LINE.search(t.get("StackTrace") or "")
            row["line"] = int(ln.group(1)) if ln else None
        rows.append(row)
    rows.sort(key=lambda r: (r["className"] or "", r["methodName"] or ""))
    return rows


def source_test_classes(staging):
    out = set()
    for root, _, files in os.walk(staging):
        for f in files:
            if f.endswith(".cls"):
                with open(os.path.join(root, f), encoding="utf-8", errors="replace") as fh:
                    if re.search(r"@\s*isTest", fh.read(), re.I):
                        out.add(f[:-4])
    return out


def write_output(out_path, run_dir, staging, scratch_def, sfdx, failures, deployed, res):
    rows = normalize_tests(res)
    # Classes that could not deploy were moved out of staging; count them too.
    wanted = set()
    for root in (staging, os.path.join(run_dir, "left-out"), os.path.join(run_dir, "apex-left-out")):
        wanted |= source_test_classes(root)
    not_deployed = []
    for name in sorted(wanted - deployed):
        reasons = failures.get(f"ApexClass:{name}") or ["not deployed (a dependency failed to deploy)"]
        not_deployed.append({"className": name, "reason": scrub(reasons[0])[:500]})
    out = {
        "schemaVersion": 1,
        "source": "salesforce",
        "capturedAt": dt.date.fromtimestamp(os.path.getmtime(os.path.join(run_dir, "tests.json"))).isoformat(),
        "org": "scratch:" + json.load(open(scratch_def)).get("edition", "unknown"),
        "sourceApiVersion": sfdx.get("sourceApiVersion"),
        "summary": {
            "testClassesInSource": len(wanted),
            "testClassesNotDeployed": len(not_deployed),
            "methods": len(rows),
            "passed": sum(r["outcome"] == "pass" for r in rows),
        },
        "notDeployed": not_deployed,
        "deployFailures": {k: scrub(v[0])[:300] for k, v in sorted(failures.items())},
        "tests": rows,
    }
    os.makedirs(os.path.dirname(os.path.abspath(out_path)), exist_ok=True)
    with open(out_path, "w") as fh:
        json.dump(out, fh, indent=1)
        fh.write("\n")
    log(f"Wrote {out_path}: {out['summary']}")


def rebuild_from_run(args):
    """Rebuild the output from a finished run's saved files. No org access."""
    run_dir = os.path.abspath(args.from_run)
    staging = os.path.join(run_dir, "staging")
    project = os.path.abspath(args.project)
    sfdx = json.load(open(os.path.join(project, "sfdx-project.json")))
    scratch_def = args.scratch_def or os.path.join(project, "config", "project-scratch-def.json")
    res = json.load(open(os.path.join(run_dir, "tests.json")))
    if os.path.exists(os.path.join(run_dir, "failures.json")):
        failures = json.load(open(os.path.join(run_dir, "failures.json")))
    else:
        failures = {}
        for n in range(1, 10):
            path = os.path.join(run_dir, f"deploy-{n}.json")
            if not os.path.exists(path):
                break
            details = (json.load(open(path)).get("result") or {}).get("details") or {}
            fails = details.get("componentFailures") or []
            fails = [fails] if isinstance(fails, dict) else fails
            succ = details.get("componentSuccesses") or []
            succ = [succ] if isinstance(succ, dict) else succ
            done = {f"{s.get('componentType')}:{s.get('fullName')}" for s in succ}
            if n == 1:
                failures = {}
            failures = {k: v for k, v in failures.items() if k not in done}
            for f in fails:
                failures.setdefault(f"{f.get('componentType')}:{f.get('fullName')}", []).append(f.get("problem", ""))
    if os.path.exists(os.path.join(run_dir, "deployed-classes.json")):
        deployed = set(json.load(open(os.path.join(run_dir, "deployed-classes.json"))))
    else:
        deployed = {(t.get("ApexClass") or {}).get("Name") for t in (res.get("result") or {}).get("tests") or []}
    write_output(args.out, run_dir, staging, scratch_def, sfdx, failures, deployed, res)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--project", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--scratch-def")
    ap.add_argument("--work", default=os.path.join(os.getcwd(), ".oracle-runs"))
    ap.add_argument("--dev-hub", default=os.environ.get("LOCALFORCE_DEV_HUB", "vc-review-de"))
    ap.add_argument("--keep-org", action="store_true")
    ap.add_argument("--max-passes", type=int, default=4)
    ap.add_argument("--existing-org", help="resume with a scratch org this script created earlier (alias)")
    ap.add_argument("--existing-run", help="run folder of that earlier attempt (holds staging/)")
    ap.add_argument("--from-run", help="rebuild --out from a finished run folder; no org access")
    ap.add_argument("--resume-tests", action="store_true",
                    help="with --existing-org: skip the deploy, wait for the org's latest test run "
                         "(or start RunLocalTests), then write --out")
    ap.add_argument("--sync-tests", action="store_true",
                    help="run each deployed test class with --synchronous instead of one RunLocalTests run "
                         "(use when the org's async test queue stays Queued)")
    args = ap.parse_args()
    if args.from_run:
        rebuild_from_run(args)
        return

    if os.environ.get("CI") or os.environ.get("GITHUB_ACTIONS"):
        sys.exit("project_oracle.py is local only and refuses to run in CI.")
    if args.dev_hub not in ALLOWED_DEV_HUBS:
        sys.exit(f"Dev Hub {args.dev_hub!r} is not on the allowlist {ALLOWED_DEV_HUBS}.")
    project = os.path.abspath(args.project)
    scratch_def = args.scratch_def or os.path.join(project, "config", "project-scratch-def.json")
    resume_job = None
    if args.existing_org:
        if not args.existing_org.startswith("localforce-oracle-") or not args.existing_run:
            sys.exit("--existing-org must be a localforce-oracle-* alias and needs --existing-run")
        run_dir = os.path.abspath(args.existing_run)
        staging = os.path.join(run_dir, "staging")
        sfdx = json.load(open(os.path.join(project, "sfdx-project.json")))
        alias = args.existing_org
        running = sf(["data", "query", "--use-tooling-api", "--target-org", alias, "--query",
                      "SELECT Id FROM DeployRequest WHERE Status IN ('InProgress','Pending') ORDER BY CreatedDate DESC LIMIT 1"], staging)
        recs = (running.get("result") or {}).get("records") or []
        resume_job = recs[0]["Id"] if recs else None
        log(f"Resuming with {alias}; running deploy: {resume_job or 'none'}")
    else:
        run_id = dt.datetime.utcnow().strftime("%Y%m%dT%H%M%SZ")
        run_dir = os.path.join(os.path.abspath(args.work), run_id)
        os.makedirs(run_dir)
        if run_dir.startswith(project + os.sep):
            sys.exit("--work must be outside the source project")

        hub = sf(["org", "display", "--target-org", args.dev_hub], os.getcwd())
        if (hub.get("result") or {}).get("connectedStatus") != "Connected":
            sys.exit(f"Dev Hub {args.dev_hub} is not connected")

        log(f"Staging {project} -> {run_dir}/staging")
        staging, sfdx = stage(project, run_dir, scratch_def)
        changes = oracle_staging.prepare(staging, log)
        with open(os.path.join(run_dir, "staging-changes.json"), "w") as fh:
            json.dump(changes, fh, indent=1)
        alias = f"localforce-oracle-{run_id}"
        log(f"Creating scratch org {alias} from {args.dev_hub}")
        created = sf(["org", "create", "scratch", "--target-dev-hub", args.dev_hub, "--definition-file",
                      "config/project-scratch-def.json", "--alias", alias, "--duration-days", "1",
                      "--no-track-source", "--wait", "30"], staging)
        with open(os.path.join(run_dir, "create.json"), "w") as fh:
            json.dump(created, fh)
        if created.get("status") != 0:
            sys.exit(f"scratch org creation failed: {json.dumps(created)[:1500]}")
    try:
        if args.resume_tests:
            if not args.existing_org:
                sys.exit("--resume-tests needs --existing-org and --existing-run")
            failures = json.load(open(os.path.join(run_dir, "failures.json")))
            deployed = set(json.load(open(os.path.join(run_dir, "deployed-classes.json"))))
            require_test_classes(alias, staging)
            if args.sync_tests:
                res = run_tests_sync(alias, staging, run_dir, deployed & source_test_classes(staging))
            else:
                res = run_tests(alias, staging, run_dir, run_id=latest_test_run(alias, staging))
            write_output(args.out, run_dir, staging, scratch_def, sfdx, failures, deployed, res)
            return
        state_path = os.path.join(run_dir, "schema-state.json")
        if args.existing_org and os.path.exists(state_path):
            steps = [int(m.group(1)) for f in os.listdir(run_dir) for m in [re.match(r"deploy-(\d+)\.json$", f)] if m]
            resume = {"step": max(steps or [0]), "job": resume_job, "parked": json.load(open(state_path))}
            log(f"Continuing the phased deploy after deploy {resume['step']} with {len(resume['parked'])} components left out")
            failures, removed = oracle_staging.deploy_phased(staging, alias, run_dir, sf, log, resume=resume)
        elif resume_job:
            failures = deploy_passes(staging, alias, args.max_passes, run_dir, resume_job=resume_job)
            removed = {}
        else:
            failures, removed = oracle_staging.deploy_phased(staging, alias, run_dir, sf, log)
        with open(os.path.join(run_dir, "apex-left-out.json"), "w") as fh:
            json.dump(removed, fh, indent=1)
        for name, problem in removed.items():
            failures.setdefault(f"ApexClass:{name}", [problem])
        deployed = org_classes(alias, staging)
        with open(os.path.join(run_dir, "deployed-classes.json"), "w") as fh:
            json.dump(sorted(deployed), fh)
        with open(os.path.join(run_dir, "failures.json"), "w") as fh:
            json.dump(failures, fh)
        require_test_classes(alias, staging)
        if args.sync_tests:
            res = run_tests_sync(alias, staging, run_dir, deployed & source_test_classes(staging))
        else:
            res = run_tests(alias, staging, run_dir)
        write_output(args.out, run_dir, staging, scratch_def, sfdx, failures, deployed, res)
    finally:
        if args.keep_org:
            log(f"Keeping scratch org {alias}")
        else:
            log(f"Deleting scratch org {alias}")
            d = sf(["org", "delete", "scratch", "--target-org", alias, "--no-prompt"], os.getcwd())
            if d.get("status") != 0:
                print(f"warning: delete failed; run: sf org delete scratch --target-org {alias} --no-prompt", file=sys.stderr)


if __name__ == "__main__":
    main()
