#!/usr/bin/env python3
"""Compare localforce results with a recorded Salesforce oracle, per test method.

Usage:
  compare_project.py --oracle ORACLE.json --local LOCAL.json --out-dir DIR [--checkout-label TEXT]

ORACLE.json is written by project_oracle.py. LOCAL.json is the output of
`localforce test --json`. Writes DIR/comparison.json (per method and per class)
and DIR/comparison.csv (one row per method), and prints a summary.

A method matches when the outcome is the same and, for a non-passing method,
the exception type and the normalized message are the same too. Normalizing
replaces record IDs with <ID>, collapses whitespace and drops a trailing
": []". The failing line is reported but does not decide a match.

A class matches when every method the oracle ran for it matches. Every other
class gets a status that names why:
  mismatch          some methods differ
  oracle-not-deployed  Salesforce could not deploy the class to a scratch org
  missing-local     the oracle ran methods localforce did not report
  missing-oracle    localforce ran the class but the oracle has no result
"""

import argparse
import csv
import json
import os
import re
import sys

ID = re.compile(r"\b[a-zA-Z0-9]{5}0[a-zA-Z0-9]{9}([a-zA-Z0-9]{3})?\b")
EXC = re.compile(r"^([A-Za-z_][\w.]*Exception): (.*)$", re.S)
LINE = re.compile(r"line (\d+), column \d+")


PATH = re.compile(r"(?:[A-Za-z]:)?/[^\s:]*?/(force-app/)")
EMAIL = re.compile(r"[\w.+-]+@[\w-]+(?:\.[\w-]+)+")


def norm_message(msg):
    """Normalize for comparison and for publishing: no record IDs, emails or
    absolute paths."""
    if msg is None:
        return None
    msg = PATH.sub(r"\1", msg)
    msg = EMAIL.sub("<email>", msg)
    msg = ID.sub("<ID>", msg)
    msg = re.sub(r"\s+", " ", msg).strip()
    msg = re.sub(r":\s*\[\]$", "", msg).strip()
    return msg


def local_rows(doc):
    rows = {}
    for t in doc.get("tests") or []:
        if not t.get("className") or not t.get("methodName"):
            continue
        status = (t.get("status") or "").lower()
        outcome = {"pass": "pass", "fail": "fail", "error": "fail", "runtime_error": "fail",
                   "compile_error": "compile_error", "unsupported": "unsupported", "skip": "skip"}.get(status, status)
        p = t.get("problem") or {}
        exc, msg = p.get("type"), p.get("message")
        if exc in ("CompileError", "UnsupportedFeature", "RuntimeError"):
            exc = None
        ln = LINE.search(p.get("stackTrace") or "")
        rows[(t["className"].lower(), t["methodName"].lower())] = {
            "className": t["className"], "methodName": t["methodName"], "outcome": outcome,
            "exceptionType": exc if outcome != "pass" else None,
            "message": msg if outcome != "pass" else None,
            "line": int(ln.group(1)) if ln else None,
        }
    return rows


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--oracle", required=True)
    ap.add_argument("--local", required=True)
    ap.add_argument("--out-dir", required=True)
    args = ap.parse_args()

    oracle = json.load(open(args.oracle))
    local = local_rows(json.load(open(args.local)))
    oracle_rows = {(r["className"].lower(), r["methodName"].lower()): r for r in oracle["tests"]}
    not_deployed = {r["className"].lower(): r for r in oracle.get("notDeployed", [])}

    methods = []
    classes = {}
    for key in sorted(set(oracle_rows) | set(local)):
        o, l = oracle_rows.get(key), local.get(key)
        cname = (o or l)["className"]
        entry = {"className": cname, "methodName": (o or l)["methodName"],
                 "oracleOutcome": o and o["outcome"], "localOutcome": l and l["outcome"],
                 "oracleExceptionType": o and o.get("exceptionType"), "localExceptionType": l and l.get("exceptionType"),
                 "oracleMessage": o and norm_message(o.get("message")), "localMessage": l and norm_message(l.get("message")),
                 "oracleLine": o and o.get("line"), "localLine": l and l.get("line")}
        if o is None:
            entry["result"] = "missing-oracle"
        elif l is None:
            entry["result"] = "missing-local"
        elif o["outcome"] != l["outcome"]:
            entry["result"] = "outcome-differs"
        elif o["outcome"] != "pass" and (o.get("exceptionType") != l.get("exceptionType") or entry["oracleMessage"] != entry["localMessage"]):
            entry["result"] = "message-differs"
        else:
            entry["result"] = "match"
        methods.append(entry)
        c = classes.setdefault(cname.lower(), {"className": cname, "methods": 0, "matched": 0, "results": {}})
        c["methods"] += 1
        c["matched"] += entry["result"] == "match"
        c["results"][entry["result"]] = c["results"].get(entry["result"], 0) + 1

    for lname, nd in not_deployed.items():
        c = classes.setdefault(lname, {"className": nd["className"], "methods": 0, "matched": 0, "results": {}})
        c["oracleNotDeployedReason"] = nd["reason"]

    for c in classes.values():
        r = c["results"]
        if "oracleNotDeployedReason" in c:
            c["status"] = "oracle-not-deployed"
        elif c["methods"] and c["matched"] == c["methods"]:
            c["status"] = "match"
        elif set(r) == {"missing-oracle"}:
            c["status"] = "missing-oracle"
        elif r.get("missing-local") and not (r.get("outcome-differs") or r.get("message-differs")):
            c["status"] = "missing-local"
        else:
            c["status"] = "mismatch"

    summary = {
        "methods": len(methods),
        "methodsMatched": sum(m["result"] == "match" for m in methods),
        "methodResults": {},
        "classes": len(classes),
        "classStatus": {},
    }
    for m in methods:
        summary["methodResults"][m["result"]] = summary["methodResults"].get(m["result"], 0) + 1
    for c in classes.values():
        summary["classStatus"][c["status"]] = summary["classStatus"].get(c["status"], 0) + 1

    os.makedirs(args.out_dir, exist_ok=True)
    out = {"schemaVersion": 1, "oracleCapturedAt": oracle.get("capturedAt"), "oracleOrg": oracle.get("org"),
           "summary": summary, "classes": sorted(classes.values(), key=lambda c: c["className"].lower()),
           "methods": methods}
    with open(os.path.join(args.out_dir, "comparison.json"), "w") as fh:
        json.dump(out, fh, indent=1)
        fh.write("\n")
    with open(os.path.join(args.out_dir, "comparison.csv"), "w", newline="") as fh:
        w = csv.writer(fh)
        cols = ["className", "methodName", "result", "oracleOutcome", "localOutcome", "oracleExceptionType",
                "localExceptionType", "oracleMessage", "localMessage", "oracleLine", "localLine"]
        w.writerow(cols)
        for m in methods:
            w.writerow([m.get(c) for c in cols])
    print(json.dumps(summary, indent=1))
    return 0


if __name__ == "__main__":
    sys.exit(main())
