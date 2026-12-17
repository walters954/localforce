#!/usr/bin/env python3
"""Compare normalized localforce results against a recorded oracle fixture.

Usage: compare.py EXPECTED.json ACTUAL.json

Exits 0 when every test in the fixture has the same outcome, exception type,
message, and failing line locally, and no extra or missing tests exist.
Exits 1 and prints each difference otherwise.
"""

import json
import sys

FIELDS = ("outcome", "exceptionType", "message", "line")


def index(path):
    with open(path, encoding="utf-8") as fh:
        doc = json.load(fh)
    return {f'{t["className"]}.{t["methodName"]}': t for t in doc["tests"]}


def main():
    if len(sys.argv) != 3:
        raise SystemExit(__doc__)
    expected, actual = index(sys.argv[1]), index(sys.argv[2])
    problems = []
    for name in sorted(set(expected) | set(actual)):
        if name not in actual:
            problems.append(f"{name}: in oracle fixture but not run locally")
            continue
        if name not in expected:
            problems.append(f"{name}: run locally but missing from oracle fixture")
            continue
        for field in FIELDS:
            want, got = expected[name].get(field), actual[name].get(field)
            if want != got:
                problems.append(f"{name}: {field} differs\n    oracle: {want!r}\n    local:  {got!r}")
    if problems:
        print("MISMATCH against oracle:")
        for line in problems:
            print("  " + line)
        return 1
    passed = sum(1 for t in expected.values() if t["outcome"] == "pass")
    print(f"MATCH: {len(expected)} tests agree with the oracle ({passed} pass, {len(expected) - passed} expected non-pass)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
