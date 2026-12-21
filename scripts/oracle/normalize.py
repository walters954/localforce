#!/usr/bin/env python3
"""Normalize Apex test results into the localforce oracle fixture format.

Two inputs are supported:

  salesforce  JSON from `sf apex run test --result-format json`
  localforce  JSON from `localforce test --json` (the localforce runtime)

Both produce the same shape so they can be compared field by field. The
output never contains org IDs, usernames, instance URLs, record IDs, or
timings: only what the test itself decides (outcome, exception type,
message, and the failing line).
"""

import argparse
import json
import re
import sys

ANSI = re.compile(r"\x1b\[[0-9;]*m")
LINE = re.compile(r"line (\d+), column \d+")


def load(path):
    with open(path, encoding="utf-8") as fh:
        text = ANSI.sub("", fh.read())
    # sf can print warnings before the JSON body; start at the first brace.
    start = text.find("{")
    if start < 0:
        raise SystemExit(f"{path}: no JSON object found")
    return json.loads(text[start:])


def first_line(stack):
    if not stack:
        return None
    match = LINE.search(stack)
    return int(match.group(1)) if match else None


def split_message(raw):
    """'System.AssertException: Assertion Failed: x' -> (type, message)."""
    if not raw:
        return None, None
    match = re.match(r"^([A-Za-z_][\w.]*Exception): (.*)$", raw, re.S)
    if match:
        return match.group(1), match.group(2)
    return None, raw


def from_salesforce(doc):
    result = doc.get("result") or {}
    rows = []
    for test in result.get("tests") or []:
        outcome = (test.get("Outcome") or "").lower()
        row = {
            "className": (test.get("ApexClass") or {}).get("Name") or test.get("FullName", ".").split(".")[0],
            "methodName": test.get("MethodName"),
            "outcome": {"pass": "pass", "fail": "fail", "compilefail": "compile_error", "skip": "skip"}.get(outcome, outcome),
        }
        if row["outcome"] != "pass":
            exc_type, message = split_message(test.get("Message"))
            row["exceptionType"] = exc_type
            row["message"] = message
            row["line"] = first_line(test.get("StackTrace"))
        rows.append(row)
    return rows


def from_localforce(doc):
    rows = []
    for test in doc.get("tests") or []:
        status = (test.get("status") or "").lower()
        row = {
            "className": test.get("className"),
            "methodName": test.get("methodName"),
            "outcome": {"pass": "pass", "fail": "fail", "error": "fail", "skip": "skip"}.get(status, status),
        }
        if row["outcome"] != "pass":
            problem = test.get("problem") or {}
            row["exceptionType"] = problem.get("type")
            row["message"] = problem.get("message")
            row["line"] = first_line(problem.get("stackTrace"))
        rows.append(row)
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("source", choices=["salesforce", "localforce"])
    parser.add_argument("input")
    parser.add_argument("--meta", action="append", default=[], metavar="KEY=VALUE",
                        help="extra top-level metadata to record (repeatable)")
    args = parser.parse_args()

    doc = load(args.input)
    rows = from_salesforce(doc) if args.source == "salesforce" else from_localforce(doc)
    if not rows:
        raise SystemExit(f"{args.input}: no test results found")
    rows.sort(key=lambda r: (r["className"] or "", r["methodName"] or ""))

    out = {"schemaVersion": 1, "source": args.source}
    for item in args.meta:
        key, _, value = item.partition("=")
        out[key] = value
    out["tests"] = rows
    json.dump(out, sys.stdout, indent=2, sort_keys=False)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
