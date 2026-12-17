#!/usr/bin/env python3
"""Unit tests for the oracle normalize/compare scripts. Run: python3 -m unittest scripts/oracle/test_oracle.py"""

import json
import os
import re
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
NORMALIZE = os.path.join(HERE, "normalize.py")
COMPARE = os.path.join(HERE, "compare.py")

SF_RESULT = {
    "status": 100,
    "result": {
        "summary": {"outcome": "Failed"},
        "tests": [
            {"ApexClass": {"Name": "T"}, "MethodName": "ok", "Outcome": "Pass", "Message": None, "StackTrace": None},
            {"ApexClass": {"Name": "T"}, "MethodName": "bad", "Outcome": "Fail",
             "Message": "System.AssertException: Assertion Failed: Expected: 1, Actual: 2",
             "StackTrace": "Class.T.bad: line 7, column 1"},
        ],
    },
}

LOCAL_RESULT = {
    "tests": [
        {"className": "T", "methodName": "bad", "status": "fail",
         "problem": {"type": "System.AssertException", "message": "Assertion Failed: Expected: 1, Actual: 2",
                     "stackTrace": "Class.T.bad: line 7, column 1"}},
        {"className": "T", "methodName": "ok", "status": "pass"},
    ]
}


class OracleScriptsTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()

    def tearDown(self):
        self.dir.cleanup()

    def write(self, name, payload, prefix=""):
        path = os.path.join(self.dir.name, name)
        with open(path, "w", encoding="utf-8") as fh:
            fh.write(prefix + json.dumps(payload))
        return path

    def normalize(self, source, path):
        out = subprocess.run([sys.executable, NORMALIZE, source, path], check=True, capture_output=True, text=True)
        target = os.path.join(self.dir.name, source + ".norm.json")
        with open(target, "w", encoding="utf-8") as fh:
            fh.write(out.stdout)
        return target, json.loads(out.stdout)

    def compare(self, a, b):
        return subprocess.run([sys.executable, COMPARE, a, b], capture_output=True, text=True)

    def test_salesforce_and_local_normalize_to_same_tests(self):
        # sf output can carry color codes and warnings before the JSON body.
        sf_path = self.write("sf.json", SF_RESULT, prefix="\x1b[33mWarning: update available\x1b[39m\n")
        local_path = self.write("local.json", LOCAL_RESULT)
        sf_norm, sf_doc = self.normalize("salesforce", sf_path)
        local_norm, local_doc = self.normalize("localforce", local_path)
        self.assertEqual(sf_doc["tests"], local_doc["tests"])
        self.assertEqual(sf_doc["tests"][0]["line"], 7)
        result = self.compare(sf_norm, local_norm)
        self.assertEqual(result.returncode, 0, result.stdout)
        self.assertIn("MATCH", result.stdout)

    def test_message_difference_is_a_mismatch(self):
        changed = json.loads(json.dumps(LOCAL_RESULT))
        changed["tests"][0]["problem"]["message"] = "Assertion Failed: Expected: 1, Actual: 3"
        sf_norm, _ = self.normalize("salesforce", self.write("sf.json", SF_RESULT))
        local_norm, _ = self.normalize("localforce", self.write("local.json", changed))
        result = self.compare(sf_norm, local_norm)
        self.assertEqual(result.returncode, 1)
        self.assertIn("message differs", result.stdout)

    def test_local_pass_on_oracle_failure_is_a_mismatch(self):
        changed = json.loads(json.dumps(LOCAL_RESULT))
        changed["tests"][0] = {"className": "T", "methodName": "bad", "status": "pass"}
        sf_norm, _ = self.normalize("salesforce", self.write("sf.json", SF_RESULT))
        local_norm, _ = self.normalize("localforce", self.write("local.json", changed))
        result = self.compare(sf_norm, local_norm)
        self.assertEqual(result.returncode, 1)
        self.assertIn("outcome differs", result.stdout)

    def test_missing_test_is_a_mismatch(self):
        changed = {"tests": [LOCAL_RESULT["tests"][1]]}
        sf_norm, _ = self.normalize("salesforce", self.write("sf.json", SF_RESULT))
        local_norm, _ = self.normalize("localforce", self.write("local.json", changed))
        result = self.compare(sf_norm, local_norm)
        self.assertEqual(result.returncode, 1)
        self.assertIn("not run locally", result.stdout)

    def test_committed_fixture_has_no_org_identifiers(self):
        fixture = os.path.join(HERE, "..", "..", "examples", "oracle-sample", "oracle", "expected.json")
        with open(fixture, encoding="utf-8") as fh:
            text = fh.read()
        for marker in ("00D", "salesforce.com", "force.com", "orgId", "username", "instanceUrl", "accessToken"):
            self.assertNotIn(marker, text, f"fixture contains {marker!r}")
        self.assertIsNone(re.search(r"[\w.+-]+@[\w-]+\.[\w.]+", text), "fixture contains an email address")


if __name__ == "__main__":
    unittest.main()
