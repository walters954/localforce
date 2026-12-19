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
  2. Apex classes, triggers and pages, repeated: leave out the root-cause
     failures (not the classes that fail only because they use one) and deploy
     the rest, until a deploy compiles
  3. everything else (Flows, workflows, permission sets, ...), which can now
     reference the deployed Apex

A deploy with status Failed commits nothing, even with --ignore-errors, so
phases 1 and 3 leave failing components out and deploy again until a deploy
reports Succeeded or SucceededPartial. Custom metadata records left out because
their type was in the same failed deploy come back once after the first commit.
The rest stay out: they fail on a missing namespace, an org limit, or a
dependency on one of those. schema-state.json records what is out, so a stopped
run can continue on the same org with --existing-org.
"""

import json
import os
import re
import shutil
import time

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


COMMITTED = ("Succeeded", "SucceededPartial")
# Connection failures worth sending the same deploy again. A client timeout is
# not here: the deploy may still be running in the org.
TRANSIENT = re.compile(r"fetch failed|ECONNRESET|ETIMEDOUT|ENOTFOUND|EAI_AGAIN|socket hang up|"
                       r"Service Unavailable|Bad Gateway", re.I)
APEX_EXT = {"ApexClass": ".cls", "ApexTrigger": ".trigger", "ApexPage": ".page", "ApexComponent": ".component"}
OBJECT_CHILD_DIRS = {"CustomField": "fields", "ValidationRule": "validationRules", "RecordType": "recordTypes",
                     "BusinessProcess": "businessProcesses", "FieldSet": "fieldSets", "SharingReason": "sharingReasons",
                     "Index": "indexes", "ListView": "listViews", "WebLink": "webLinks", "CompactLayout": "compactLayouts"}
# Types stored one component per file (or file pair) under a type folder.
FILE_TYPE_DIRS = {
    "CustomMetadata": "customMetadata", "NamedCredential": "namedCredentials", "ExternalCredential": "externalCredentials",
    "EmailTemplate": "email", "EmailTemplateFolder": "email", "CustomPermission": "customPermissions", "Group": "groups",
    "Queue": "queues", "StaticResource": "staticresources", "RemoteSiteSetting": "remoteSiteSettings",
    "GlobalValueSet": "globalValueSets", "StandardValueSet": "standardValueSets",
    "PlatformEventChannel": "platformEventChannels", "PlatformEventChannelMember": "platformEventChannelMembers",
    "Settings": "settings", "Flow": "flows", "FlowDefinition": "flowDefinitions", "PermissionSet": "permissionsets",
    "ApprovalProcess": "approvalProcesses", "DuplicateRule": "duplicateRules", "MatchingRules": "matchingRules",
    "AssignmentRules": "assignmentRules", "AutoResponseRules": "autoResponseRules", "EscalationRules": "escalationRules",
    "SharingRules": "sharingRules", "Workflow": "workflows", "CustomLabels": "labels",
}
# Types stored as an element inside a per-object file: type -> (folder, element tag).
XML_CHILD_TYPES = {
    "WorkflowRule": ("workflows", "rules"), "WorkflowFieldUpdate": ("workflows", "fieldUpdates"),
    "WorkflowAlert": ("workflows", "alerts"), "WorkflowOutboundMessage": ("workflows", "outboundMessages"),
    "WorkflowTask": ("workflows", "tasks"), "SharingCriteriaRule": ("sharingRules", "sharingCriteriaRules"),
    "SharingOwnerRule": ("sharingRules", "sharingOwnerRules"), "MatchingRule": ("matchingRules", "matchingRules"),
    "AssignmentRule": ("assignmentRules", "assignmentRule"), "CustomLabel": ("labels", "labels"),
}
# The one failure a later round fixes by itself: a custom metadata record whose
# type is created by the same deploy. Every other failure in a deploy that does
# not commit is a missing namespace, an org limit, or a dependency on one of
# those, and fails again when brought back.
RESTORABLE = re.compile(r"^Custom metadata type \S+ is not available in this organization")


def _file_key(type_dir, path):
    """Component name of a source file: folder/Name for foldered types,
    Type.Record for custom metadata, Name otherwise."""
    rel = os.path.relpath(path, type_dir)
    if rel.endswith("-meta.xml"):
        rel = rel[: -len("-meta.xml")]
    head, tail = os.path.split(rel)
    if "." in tail:
        tail = tail[: tail.rindex(".")]
    return os.path.join(head, tail) if head else tail


def deploy_phased(staging, alias, run_dir, sf, log, max_apex_rounds=12, resume=None):
    """Returns (failures, removed_apex) where failures maps Type:Name to its
    problems and removed_apex maps a class/trigger name to the reason it was
    left out.

    A deploy only counts when Salesforce reports Succeeded or SucceededPartial.
    A Failed deploy commits nothing, even with --ignore-errors: every component
    it lists as deployed is rolled back. So each phase leaves failing
    components out and deploys again until a deploy commits.

    resume continues a stopped run on the same org and staging folder:
    {"step": last deploy-N written, "job": a deploy still running or None,
    "parked": the saved schema-state.json}."""
    resume = resume or {}
    failures = {}
    step = resume.get("step", 0)
    parked_dir = os.path.join(run_dir, "left-out")
    os.makedirs(parked_dir, exist_ok=True)

    def run(label, args, job=None):
        nonlocal step
        for attempt in range(1, 4):
            step += 1
            log(f"Deploy {step}: {label}" + (f" (attempt {attempt})" if attempt > 1 else ""))
            if job:
                cmd = ["project", "deploy", "resume", "--job-id", job, "--wait", "180"]
            else:
                cmd = ["project", "deploy", "start", "--target-org", alias, *args, "--ignore-errors",
                       "--ignore-conflicts", "--test-level", "NoTestRun", "--wait", "180"]
            doc = sf(cmd, staging)
            with open(os.path.join(run_dir, f"deploy-{step}.json"), "w") as fh:
                json.dump(doc, fh)
            result = doc.get("result") or {}
            if result.get("status") or not TRANSIENT.search(json.dumps(doc)[:4000]):
                break
            log(f"  connection error, sending the deploy again in 60s: {(doc.get('message') or '')[:200]}")
            time.sleep(60)
        result = doc.get("result") or {}
        status = result.get("status")
        if not status and re.search(r"No source-backed components|NothingToDeploy", json.dumps(doc)[:2000]):
            log("  nothing left to deploy")
            return [], [], True
        if not status:
            raise RuntimeError(f"deploy returned no result: {json.dumps(doc)[:1500]}")
        fails, succ = _component_lists(result.get("details") or {})
        ok = [s for s in succ if s.get("componentType") and s.get("fullName") != "package.xml"]
        committed = status in COMMITTED
        log(f"  {status}: {len(ok)} {'deployed' if committed else 'would deploy (rolled back)'}, {len(fails)} failed")
        return fails, ok, committed

    def record(fails, ok, committed):
        if committed:
            for s in ok:
                failures.pop(f"{s.get('componentType')}:{s.get('fullName')}", None)
        for f in fails:
            failures.setdefault(f"{f.get('componentType')}:{f.get('fullName')}", []).insert(0, f.get("problem", ""))

    def move(src):
        dst = os.path.join(parked_dir, os.path.relpath(src, staging))
        os.makedirs(os.path.dirname(dst), exist_ok=True)
        shutil.move(src, dst)
        return (src, dst)

    def park(f):
        """Leave one failing component out of the next deploy. Returns a list
        of (original, parked) paths that can be moved back, [] when the
        component was fixed or removed in place, or None when it was not
        found."""
        typ, full, problem = f.get("componentType"), f.get("fullName") or "", f.get("problem") or ""
        if typ in OBJECT_CHILD_DIRS and "." in full:
            obj, child = full.split(".", 1)
            for base, _, files in os.walk(staging):
                if os.path.basename(base) == OBJECT_CHILD_DIRS[typ] and os.path.basename(os.path.dirname(base)) == obj:
                    hits = [os.path.join(base, fn) for fn in files if fn.split(".")[0] == child]
                    if hits:
                        return [move(p) for p in hits]
            return None
        if typ == "CustomObject":
            for base, dirs, _ in os.walk(staging):
                if os.path.basename(base) == "objects" and full in dirs:
                    obj_dir = os.path.join(base, full)
                    meta = os.path.join(obj_dir, f"{full}.object-meta.xml")
                    if "recordTypeTrackHistory" in problem and os.path.exists(meta):
                        # History tracking of record type changes; no Apex-visible effect.
                        text = open(meta, encoding="utf-8").read()
                        new = _strip_tags(text, ["recordTypeTrackHistory"])
                        if new != text:
                            open(meta, "w", encoding="utf-8").write(new)
                            return []
                    if full.endswith(("__c", "__mdt", "__e", "__b", "__x")):
                        return [move(obj_dir)]
                    return [move(meta)] if os.path.exists(meta) else None
            return None
        if typ in XML_CHILD_TYPES and "." in full:
            folder, tag = XML_CHILD_TYPES[typ]
            parent, child = full.split(".", 1)
            if typ == "CustomLabel":
                parent, child = "CustomLabels", full
            for path in _files(staging, "-meta.xml"):
                if os.path.basename(os.path.dirname(path)) == folder and os.path.basename(path).split(".")[0] == parent:
                    text = open(path, encoding="utf-8").read()
                    pat = rf"\s*<{tag}>(?:(?!</{tag}>).)*?<fullName>{re.escape(child)}</fullName>.*?</{tag}>"
                    new = re.sub(pat, "", text, count=1, flags=re.S)
                    if new != text:
                        open(path, "w", encoding="utf-8").write(new)
                        return []
            return None
        if typ in FILE_TYPE_DIRS:
            folder = FILE_TYPE_DIRS[typ]
            for base, dirs, _ in os.walk(staging):
                if os.path.basename(base) != folder or os.path.basename(os.path.dirname(base)) == "objects":
                    continue
                if typ == "StaticResource" and full in dirs:
                    hits = [os.path.join(base, full)] + [p for p in _files(base, "-meta.xml") if _file_key(base, p) == full]
                    return [move(p) for p in hits if os.path.exists(p)]
                hits = [p for p in _files(base, "") if _file_key(base, p) == full]
                if hits:
                    return [move(p) for p in hits]
            return None
        return None

    def sources(dirs):
        return sum((["--source-dir", d] for d in dirs), [])

    def converge(label, type_names, strict, max_rounds=15, state_path=None, initial=None, job=None):
        """Deploy these folders until a deploy commits. A round that does not
        commit leaves out every failing component. After the first commit,
        custom metadata records left out because their type did not exist yet
        come back once. Returns {Type:Name: problem} for what stayed out."""
        soft, hard, restored, retried = {}, {}, False, False
        for key, entry in (initial or {}).items():
            moves = [tuple(m) for m in entry["files"]]
            (soft if entry.get("restore") else hard)[key] = (moves, entry["problem"])

        def save():
            if state_path:
                state = {k: {"files": m, "problem": p, "restore": k in soft} for k, (m, p) in {**hard, **soft}.items()}
                with open(state_path, "w") as fh:
                    json.dump(state, fh, indent=1)

        for rnd in range(1, max_rounds + 1):
            dirs = _type_dirs(staging, type_names)
            if not dirs:
                break
            fails, ok, committed = run(f"{label}, round {rnd}", sources(dirs), job=job if rnd == 1 else None)
            record(fails, ok, committed)
            if committed:
                if soft and not restored:
                    for _, (moves, _) in soft.items():
                        for src, dst in reversed(moves):
                            os.makedirs(os.path.dirname(src), exist_ok=True)
                            shutil.move(dst, src)
                    log(f"  committed; bringing back {len(soft)} components left out for order or dependency reasons")
                    soft, restored = {}, True
                    save()
                    continue
                left = sorted({f"{f.get('componentType')}:{f.get('fullName')}" for f in fails if f.get("componentType")})
                for f in fails:
                    # Fixes made in place (no file moves) are safe after a commit.
                    if f.get("componentType") == "CustomObject" and "recordTypeTrackHistory" in (f.get("problem") or ""):
                        for meta in _files(staging, f"{f.get('fullName')}.object-meta.xml"):
                            if os.path.basename(meta) != f"{f.get('fullName')}.object-meta.xml":
                                continue
                            text = open(meta, encoding="utf-8").read()
                            if "<recordTypeTrackHistory>" in text:
                                open(meta, "w", encoding="utf-8").write(_strip_tags(text, ["recordTypeTrackHistory"]))
                if left and not retried:
                    retried = True
                    fails2, ok2, committed2 = run(f"{label}, retry {len(left)} failed components",
                                                  sum((["--metadata", k] for k in left), []))
                    record(fails2, ok2, committed2)
                break
            moved, unfound = 0, []
            for f in fails:
                key = f"{f.get('componentType')}:{f.get('fullName')}"
                if key in soft or key in hard:
                    continue
                res = park(f)
                if res is None:
                    unfound.append(f"{key}: {(f.get('problem') or '')[:120]}")
                    continue
                moved += 1
                if res:
                    problem = f.get("problem") or ""
                    (soft if not restored and RESTORABLE.match(problem) else hard)[key] = (res, problem)
            # Salesforce reports one level of a dependency chain per deploy.
            # Leave out the whole chain now instead of one level per round.
            deps = _dependents(staging, list(hard), move)
            for key, res, problem in deps:
                hard[key] = (res, problem)
            save()
            log(f"  not committed; left out {moved} failing components and {len(deps)} that refer to them "
                f"({len(soft)} to bring back after a commit)"
                + (f"; {len(unfound)} not found in staging" if unfound else ""))
            if moved == 0:
                msg = f"{label}: deploy did not commit and no failing component could be left out: {unfound[:10]}"
                if strict:
                    raise RuntimeError(msg)
                log("  warning: " + msg)
                break
        else:
            msg = f"{label}: no committed deploy after {max_rounds} rounds"
            if strict:
                raise RuntimeError(msg)
            log("  warning: " + msg)
        out = {k: p for k, (_, p) in {**soft, **hard}.items()}
        for k, p in out.items():
            failures.setdefault(k, [p])
        return out

    # 1. schema and data metadata
    schema_out = converge("schema and data metadata", PHASE1, strict=True,
                          state_path=os.path.join(run_dir, "schema-state.json"),
                          initial=resume.get("parked"), job=resume.get("job"))
    with open(os.path.join(run_dir, "schema-left-out.json"), "w") as fh:
        json.dump(schema_out, fh, indent=1)

    # 2. Apex, pruned by root cause until it compiles
    removed = _deploy_apex(staging, run, record, move, log, max_apex_rounds)

    # 3. everything else
    root = os.path.join(staging, _pkg_root(staging))
    rest = sorted(set(os.listdir(root)) - set(PHASE1) - set(PHASE2))
    if rest:
        converge("Flows, workflows, permission sets and the rest", rest, strict=False)
    return failures, removed


NOT_REFERENCES = re.compile(r"<(fullName|label|description|inlineHelpText|errorMessage)>.*?</\1>", re.S)


def _dependents(staging, parked_keys, move):
    """Fields and validation rules still in staging whose formula, roll-up,
    lookup or controlling field refers to a left-out field or object, repeated
    until nothing new is found. Moves them out with move(path) and returns
    [(key, [(original, parked)], problem)]. Matching is by API name, so a
    formula that uses a same-named field on another object is left out too."""
    files = []
    for base, _, names in os.walk(staging):
        kind = {"fields": "CustomField", "validationRules": "ValidationRule"}.get(os.path.basename(base))
        if not kind:
            continue
        obj = os.path.basename(os.path.dirname(base))
        for fn in names:
            path = os.path.join(base, fn)
            with open(path, encoding="utf-8", errors="replace") as fh:
                text = NOT_REFERENCES.sub("", fh.read())
            files.append([kind, obj, fn.split(".")[0], path, text])

    # Relationship name -> objects it points to, from the lookup fields, so
    # "Rel__r.Field" or "Account.Field" in a formula counts only when Rel__r
    # points at the left-out field's object.
    rel_targets = {}
    for kind, obj, name, path, text in files:
        if kind == "CustomField":
            for target in re.findall(r"<referenceTo>(\w+)</referenceTo>", text):
                rel = name[:-3] + "__r" if name.endswith("__c") else name
                rel_targets.setdefault(rel, set()).add(target)
    for std, target in (("Owner", "User"), ("CreatedBy", "User"), ("LastModifiedBy", "User")):
        rel_targets.setdefault(std, set()).add(target)

    def refers(key, obj, text):
        typ, full = key.split(":", 1)
        if typ == "CustomObject":
            return re.search(rf"\b{re.escape(full)}\b", text)
        if typ != "CustomField" or "." not in full:
            return False
        target, field = full.split(".", 1)
        alt = "|".join([re.escape(field)] + ([re.escape(field[:-3] + "__r")] if field.endswith("__c") else []))
        if obj == target and re.search(rf"(?<![\w.$])(?:{alt})\b", text):
            return True
        for m in re.finditer(rf"(\w+)\.(?:{alt})\b", text):
            rel = m.group(1)
            if rel == target or target in rel_targets.get(rel, ()):
                return True
        return False

    out, queue = [], list(parked_keys)
    while queue:
        key = queue.pop()
        if not key.startswith(("CustomField:", "CustomObject:")):
            continue
        for entry in files:
            kind, obj, name, path, text = entry
            if not path:
                continue
            dep = f"{kind}:{obj}.{name}"
            if dep != key and refers(key, obj, text):
                out.append((dep, [move(path)], f"refers to {key.split(':', 1)[1]}, which was left out"))
                entry[3] = None
                queue.append(dep)
    return out


CASCADE = [
    re.compile(r"^Dependent class is invalid and needs recompilation:\s*Class (\w+)"),
    re.compile(r"^Invalid type: (?:Schema\.)?(\w+)"),
    re.compile(r"^Variable does not exist: (\w+)"),
    re.compile(r"^Apex class '(\w+)' does not exist"),
    re.compile(r"^Method does not exist or incorrect signature: .* from the type (\w+)"),
    re.compile(r"^Page (\w+) does not exist"),
    re.compile(r"^Component c:(\w+) does not exist"),
]
BROADCAST = [
    (re.compile(r"^Page (\w+) does not exist"), lambda n: re.compile(rf"\bPage\.{n}\b", re.I), (".cls", ".trigger")),
    (re.compile(r"^Component c:(\w+) does not exist"), lambda n: re.compile(rf"<c:{n}\b", re.I), (".page", ".component")),
    (re.compile(r"^(\w+) does not exist"), lambda n: re.compile(rf"\b{n}\b", re.I), (".cls", ".trigger", ".page", ".component")),
]


def _deploy_apex(staging, run, record, move, log, max_rounds):
    """Salesforce compiles every class in a deploy together. When one class
    fails, classes that use it fail too ("Invalid type", "Variable does not
    exist"), and a class can be listed with another file's error and no line
    number. Only the root causes are left out each round: components with an
    error of their own, and the files that actually reference a missing page,
    component or object."""
    removed = {}
    for rnd in range(1, max_rounds + 1):
        dirs = _type_dirs(staging, PHASE2)
        if not dirs:
            break
        fails, ok, committed = run(f"Apex round {rnd}", sum((["--source-dir", d] for d in dirs), []))
        record(fails, ok, committed)
        apex_fails = [f for f in fails if f.get("componentType") in APEX_EXT]
        if not apex_fails and committed:
            break
        if not apex_fails:
            raise RuntimeError(f"Apex round {rnd} did not commit and listed no Apex failure")
        failing = {f.get("fullName") for f in apex_fails}
        files = {}
        for typ, ext in APEX_EXT.items():
            for path in _files(staging, ext):
                files[(typ, os.path.basename(path)[: -len(ext)])] = path

        def is_cascade(f):
            problem = f.get("problem") or ""
            for pat in CASCADE:
                m = pat.match(problem)
                if m and m.group(1) in failing and m.group(1) != f.get("fullName"):
                    return True
            return False

        roots = {}
        broadcast = {}
        def own_error(f):
            # A class or trigger listed without a line number carries another
            # file's error, not its own.
            return bool(f.get("lineNumber")) or f.get("componentType") in ("ApexPage", "ApexComponent")

        for f in apex_fails:
            key = (f.get("componentType"), f.get("fullName"))
            if not own_error(f):
                broadcast.setdefault(f.get("problem") or "", set()).add(key)
            elif not is_cascade(f):
                roots.setdefault(key, f.get("problem") or "")
        # A problem with no line number on a class names something missing;
        # find the files that reference it.
        for problem in broadcast:
            for pat, ref, exts in BROADCAST:
                m = pat.match(problem)
                if not m:
                    continue
                rx = ref(m.group(1))
                for (typ, name), path in files.items():
                    if path.endswith(exts) and rx.search(open(path, encoding="utf-8", errors="replace").read()):
                        roots.setdefault((typ, name), problem)
                break
        # A class that fails only because of a component being left out this
        # round cannot compile next round either, so it goes too.
        names = {n for _, n in roots}
        grew = True
        while grew:
            grew = False
            for f in apex_fails:
                key = (f.get("componentType"), f.get("fullName"))
                if key in roots or not own_error(f):
                    continue
                for pat in CASCADE:
                    m = pat.match(f.get("problem") or "")
                    if m and m.group(1) in names:
                        roots[key] = f"depends on {m.group(1)}, which was left out: {f.get('problem')}"
                        names.add(key[1])
                        grew = True
                        break
        # Files that use a page or component being left out would fail next
        # round with a shared "does not exist" error; leave them out now.
        for typ, name in [k for k in roots if k[0] in ("ApexPage", "ApexComponent")]:
            rx = (re.compile(rf"\bPage\.{name}\b", re.I) if typ == "ApexPage"
                  else re.compile(rf"<c:{name}\b", re.I))
            for key, path in files.items():
                if key not in roots and key != (typ, name):
                    with open(path, encoding="utf-8", errors="replace") as fh:
                        if rx.search(fh.read()):
                            roots[key] = f"uses {typ} {name}, which was left out"
        if not roots:
            # Only cascades left: a dependency cycle. Leave out the classes
            # with a line-numbered error.
            roots = {(f.get("componentType"), f.get("fullName")): f.get("problem") or ""
                     for f in apex_fails if f.get("lineNumber")}
        moved = 0
        for (typ, name), problem in sorted(roots.items()):
            path = files.get((typ, name))
            if not path:
                continue
            for p in (path, path + "-meta.xml"):
                if os.path.exists(p):
                    move(p)
            removed.setdefault(name, problem)
            moved += 1
        log(f"  left out {moved} Apex root-cause files of {len(failing)} failing; redeploying the rest")
        if moved == 0:
            log("  warning: no Apex root cause found; stopping Apex rounds")
            break
    return removed


def _pkg_root(staging):
    """Folder that holds the metadata type folders (for example force-app/main/default)."""
    for base, dirs, _ in os.walk(staging):
        if "classes" in dirs or "objects" in dirs:
            return os.path.relpath(base, staging)
    return "."
