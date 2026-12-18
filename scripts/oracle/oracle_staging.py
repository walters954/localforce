"""Staging transforms and the phased scratch-org deploy for project_oracle.py.

Everything here works on the staging copy; the source project is never
touched.

Transforms (each one keeps Apex-observable behavior the same):
  - drop <businessOwnerUser>/<businessOwnerGroup> from fields: documentation
    metadata that names production users and fails on a fresh org
  - drop object <actionOverrides> and <searchLayouts>: they point at pages and
    layouts the oracle does not deploy
  - when an object has more custom fields than a scratch org allows, drop the
    custom fields nothing executable references (Apex, triggers, Flows,
    formulas, validation rules, workflows, custom metadata, Visualforce), and
    drop permission-set entries for them so those permission sets still deploy

Phased deploy, because Salesforce compiles all Apex in one deploy together and
a single bad class stops every class in that deploy:
  1. schema and data metadata (objects, labels, custom metadata, ...)
  2. Apex classes, triggers and pages, repeated: remove every class that fails
     and deploy the rest, until a deploy compiles
  3. everything else (Flows, workflows, permission sets, ...), which can now
     reference the deployed Apex, plus one retry of what failed
"""

import json
import os
import re
import shutil

FIELD_BUDGET = 480          # custom fields kept per object (scratch orgs cap near 500)
ROLLUP_BUDGET = 20          # roll-up summary fields kept per object

PHASE1 = ["objects", "labels", "customMetadata", "globalValueSets", "standardValueSets",
          "customPermissions", "groups", "queues", "staticresources", "namedCredentials",
          "externalCredentials", "remoteSiteSettings", "settings", "platformEventChannels",
          "customSettings", "email"]
PHASE2 = ["classes", "triggers", "pages", "components"]
# Phase 3 is every other copied folder.

REF_SOURCES = (".cls", ".trigger", ".flow-meta.xml", ".field-meta.xml", ".validationRule-meta.xml",
               ".workflow-meta.xml", ".md-meta.xml", ".page", ".component", ".object-meta.xml",
               ".approvalProcess-meta.xml", ".duplicateRule-meta.xml", ".matchingRule-meta.xml",
               ".assignmentRules-meta.xml")


def _strip_tags(text, tags):
    for tag in tags:
        text = re.sub(rf"\s*<{tag}>.*?</{tag}>", "", text, flags=re.S)
        text = re.sub(rf"\s*<{tag}\s*/>", "", text)
    return text


def _files(root, suffix):
    for base, _, files in os.walk(root):
        for f in files:
            if f.endswith(suffix):
                yield os.path.join(base, f)


def prepare(staging, log):
    """Apply the transforms. Returns a dict of what was changed."""
    changes = {"businessOwnerTags": 0, "objectOverrides": 0, "prunedFields": {}, "permissionEntriesDropped": 0}
    for path in _files(staging, ".field-meta.xml"):
        text = open(path, encoding="utf-8").read()
        new = _strip_tags(text, ["businessOwnerUser", "businessOwnerGroup"])
        if new != text:
            changes["businessOwnerTags"] += 1
            open(path, "w", encoding="utf-8").write(new)
    for path in _files(staging, ".object-meta.xml"):
        text = open(path, encoding="utf-8").read()
        new = _strip_tags(text, ["actionOverrides", "searchLayouts", "compactLayoutAssignment"])
        if new != text:
            changes["objectOverrides"] += 1
            open(path, "w", encoding="utf-8").write(new)
    # UI-only object children. An object deploys as one component with all its
    # children, so one bad list view would keep the whole object out.
    changes["uiChildrenDropped"] = 0
    for base, dirs, _ in os.walk(staging):
        for d in list(dirs):
            if d in ("listViews", "webLinks", "compactLayouts") and os.path.basename(os.path.dirname(os.path.join(base, d))) != "default":
                changes["uiChildrenDropped"] += len(os.listdir(os.path.join(base, d)))
                shutil.rmtree(os.path.join(base, d))
                dirs.remove(d)

    # Reference corpus: every executable or schema text outside the field's own file.
    corpus = []
    for base, _, files in os.walk(staging):
        for f in files:
            if f.endswith(REF_SOURCES):
                corpus.append((os.path.join(base, f), open(os.path.join(base, f), encoding="utf-8", errors="replace").read()))
    blob = "\n".join(text for _, text in corpus).lower()

    pruned = set()
    for obj_dir in sorted({os.path.dirname(os.path.dirname(p)) for p in _files(staging, ".field-meta.xml")}):
        obj = os.path.basename(obj_dir)
        fields_dir = os.path.join(obj_dir, "fields")
        custom = sorted(f for f in os.listdir(fields_dir) if f.endswith("__c.field-meta.xml"))
        rollups = [f for f in custom if "<type>Summary</type>" in open(os.path.join(fields_dir, f), encoding="utf-8").read()]
        over_fields = len(custom) - FIELD_BUDGET
        over_rollups = len(rollups) - ROLLUP_BUDGET
        if over_fields <= 0 and over_rollups <= 0:
            continue
        # A field counts as referenced if its API name appears anywhere in the
        # corpus other than its own definition file.
        def referenced(fname):
            api = fname[: -len(".field-meta.xml")].lower()
            own = open(os.path.join(fields_dir, fname), encoding="utf-8").read().lower()
            return blob.count(api) > own.count(api)
        unref = [f for f in custom if not referenced(f)]
        drop = []
        if over_rollups > 0:
            drop += [f for f in rollups if f in unref][:over_rollups]
        remaining_over = len(custom) - len(drop) - FIELD_BUDGET
        if remaining_over > 0:
            drop += [f for f in unref if f not in drop][:remaining_over]
        for f in drop:
            os.remove(os.path.join(fields_dir, f))
            pruned.add(f"{obj}.{f[: -len('.field-meta.xml')]}")
        changes["prunedFields"][obj] = len(drop)
        log(f"  {obj}: {len(custom)} custom fields, dropped {len(drop)} unreferenced")

    if pruned:
        pruned_lower = {p.lower() for p in pruned}
        for path in _files(staging, ".permissionset-meta.xml"):
            text = open(path, encoding="utf-8").read()
            def keep(m):
                field = re.search(r"<field>(.*?)</field>", m.group(0))
                if field and field.group(1).strip().lower() in pruned_lower:
                    changes["permissionEntriesDropped"] += 1
                    return ""
                return m.group(0)
            new = re.sub(r"\s*<fieldPermissions>.*?</fieldPermissions>", keep, text, flags=re.S)
            if new != text:
                open(path, "w", encoding="utf-8").write(new)
    return changes


def _component_lists(details):
    fails = details.get("componentFailures") or []
    fails = [fails] if isinstance(fails, dict) else fails
    succ = details.get("componentSuccesses") or []
    succ = [succ] if isinstance(succ, dict) else succ
    return fails, succ


def _type_dirs(staging, names):
    out = []
    for base, dirs, _ in os.walk(staging):
        for d in dirs:
            if d in names:
                out.append(os.path.relpath(os.path.join(base, d), staging))
    return out


def deploy_phased(staging, alias, run_dir, sf, log, max_apex_rounds=12):
    """Returns (failures, removed_apex) where failures maps Type:Name to its
    problems and removed_apex maps a class/trigger name to the reason it was
    left out."""
    failures = {}
    step = 0

    def run(label, args):
        nonlocal step
        step += 1
        log(f"Deploy {step}: {label}")
        doc = sf(["project", "deploy", "start", "--target-org", alias, *args, "--ignore-errors",
                  "--ignore-conflicts", "--test-level", "NoTestRun", "--wait", "180"], staging)
        with open(os.path.join(run_dir, f"deploy-{step}.json"), "w") as fh:
            json.dump(doc, fh)
        details = (doc.get("result") or {}).get("details") or {}
        fails, succ = _component_lists(details)
        ok = [s for s in succ if s.get("componentType") and s.get("fullName") != "package.xml"]
        log(f"  {len(ok)} deployed, {len(fails)} failed")
        return doc, fails, ok

    def record(fails, ok):
        for s in ok:
            failures.pop(f"{s.get('componentType')}:{s.get('fullName')}", None)
        for f in fails:
            failures.setdefault(f"{f.get('componentType')}:{f.get('fullName')}", []).insert(0, f.get("problem", ""))

    # 1. schema and data metadata. An object deploys as one component with its
    # fields, rules and record types, so a failing child keeps the whole object
    # out. Remove each failing child file and redeploy until objects go in.
    child_dirs = {"CustomField": "fields", "ValidationRule": "validationRules", "RecordType": "recordTypes",
                  "BusinessProcess": "businessProcesses", "FieldSet": "fieldSets", "SharingReason": "sharingReasons",
                  "Index": "indexes", "ListView": "listViews", "WebLink": "webLinks", "CompactLayout": "compactLayouts"}
    dropped_children = {}
    parked_schema = os.path.join(run_dir, "schema-left-out")
    os.makedirs(parked_schema, exist_ok=True)
    # Failures a later round cannot fix: missing package namespaces, org
    # limits, and setup records (users, groups, roles) a scratch org lacks.
    hard = re.compile(r"namespace|maximum|exceeds|only \d+ are allowed|no User named|no Group named|no Role named|"
                      r"global picklist cannot be resolved|Global value set|not available in this organization", re.I)
    soft_parked = {}   # full name -> (parked path, original path, problem)

    def park(f):
        typ, full = f.get("componentType"), f.get("fullName") or ""
        obj, child = full.split(".", 1)
        for base, dirs, files in os.walk(staging):
            if os.path.basename(base) == child_dirs[typ] and os.path.basename(os.path.dirname(base)) == obj:
                for fn in files:
                    if fn.split(".")[0] == child:
                        src = os.path.join(base, fn)
                        dst = os.path.join(parked_schema, f"{obj}.{fn}")
                        shutil.move(src, dst)
                        return src, dst
        return None, None

    restored_once = False
    for rnd in range(1, 9):
        dirs1 = _type_dirs(staging, PHASE1)
        if not dirs1:
            break
        _, fails, ok = run(f"schema and data metadata, round {rnd}", sum((["--source-dir", d] for d in dirs1), []))
        record(fails, ok)
        moved = 0
        for f in fails:
            typ, full = f.get("componentType"), f.get("fullName") or ""
            if typ not in child_dirs or "." not in full:
                continue
            src, dst = park(f)
            if not src:
                continue
            moved += 1
            problem = f.get("problem", "")
            if hard.search(problem):
                dropped_children[full] = problem
            else:
                soft_parked[full] = (dst, src, problem)
        log(f"  parked {moved} failing object children ({len(soft_parked)} to retry once their dependencies exist)")
        if moved == 0:
            # Objects went in. Bring back the children that failed only on
            # deploy order and try them once more.
            if soft_parked and not restored_once:
                for full, (dst, src, _) in soft_parked.items():
                    shutil.move(dst, src)
                log(f"  restoring {len(soft_parked)} order-dependent children for another round")
                soft_parked = {}
                restored_once = True
                continue
            break
    for full, (_, _, problem) in soft_parked.items():
        dropped_children[full] = problem
    with open(os.path.join(run_dir, "schema-left-out.json"), "w") as fh:
        json.dump(dropped_children, fh, indent=1)

    # 2. Apex, pruned until it compiles
    removed = {}
    parked = os.path.join(run_dir, "apex-left-out")
    os.makedirs(parked, exist_ok=True)
    for rnd in range(1, max_apex_rounds + 1):
        dirs2 = _type_dirs(staging, PHASE2)
        if not dirs2:
            break
        _, fails, ok = run(f"Apex round {rnd}", sum((["--source-dir", d] for d in dirs2), []))
        record(fails, ok)
        apex_fails = [f for f in fails if f.get("componentType") in ("ApexClass", "ApexTrigger", "ApexPage", "ApexComponent")]
        if not apex_fails:
            break
        # A failed compile also lists unrelated classes with the first page
        # error and no line number. Only remove components with a real compile
        # error (a line number) and failing pages or components.
        real = [f for f in apex_fails if f.get("lineNumber") or f.get("componentType") in ("ApexPage", "ApexComponent")]
        if not real:
            real = apex_fails
        apex_fails = real
        moved = 0
        for f in apex_fails:
            name, typ = f.get("fullName"), f.get("componentType")
            ext = {"ApexClass": ".cls", "ApexTrigger": ".trigger", "ApexPage": ".page", "ApexComponent": ".component"}[typ]
            for path in list(_files(staging, ext)):
                if os.path.basename(path)[: -len(ext)] == name:
                    for p in (path, path + "-meta.xml"):
                        if os.path.exists(p):
                            shutil.move(p, os.path.join(parked, os.path.basename(p)))
                    removed.setdefault(name, f.get("problem", ""))
                    moved += 1
        log(f"  left out {moved} Apex files that failed; redeploying the rest")
        if moved == 0:
            break

    # 3. everything else, then one retry of what failed in this phase
    dirs3 = _type_dirs(staging, {d for d in os.listdir(os.path.join(staging, _pkg_root(staging)))} - set(PHASE1) - set(PHASE2))
    if dirs3:
        _, fails, ok = run("Flows, workflows, permission sets and the rest", sum((["--source-dir", d] for d in dirs3), []))
        record(fails, ok)
        retry = sorted({f"{f.get('componentType')}:{f.get('fullName')}" for f in fails if f.get("componentType")})
        if retry:
            _, fails2, ok2 = run(f"retry {len(retry)} failed components", sum((["--metadata", k] for k in retry), []))
            record(fails2, ok2)
    return failures, removed


def _pkg_root(staging):
    """Folder that holds the metadata type folders (for example force-app/main/default)."""
    for base, dirs, _ in os.walk(staging):
        if "classes" in dirs or "objects" in dirs:
            return os.path.relpath(base, staging)
    return "."
