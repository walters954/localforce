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


def _deploy_doc(status, fails=(), succ=()):
    return {"status": 0 if status in ("Succeeded", "SucceededPartial") else 1,
            "result": {"status": status, "details": {"componentFailures": list(fails), "componentSuccesses": list(succ)}}}


class PhasedDeployTest(unittest.TestCase):
    """deploy_phased against a fake sf: no org access."""

    def setUp(self):
        sys.path.insert(0, HERE)
        import oracle_staging
        self.staging_mod = oracle_staging
        self.tmp = tempfile.mkdtemp()
        self.staging = os.path.join(self.tmp, "staging")
        self.root = os.path.join(self.staging, "force-app", "main", "default")
        self.run_dir = os.path.join(self.tmp, "run")
        os.makedirs(self.run_dir)

    def write(self, rel, text="x"):
        path = os.path.join(self.root, rel)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as fh:
            fh.write(text)

    def exists(self, rel):
        return os.path.exists(os.path.join(self.root, rel))

    def run_script(self, script):
        calls = []

        def fake_sf(args, cwd, check=False, timeout=None):
            calls.append(args)
            return script.pop(0)
        self.staging_mod.time.sleep = lambda s: None
        out = self.staging_mod.deploy_phased(self.staging, "a", self.run_dir, fake_sf, lambda m: None)
        self.assertEqual(script, [], "fake sf answers left over")
        return out, calls

    def test_failed_deploy_is_redeployed_without_its_failures_until_it_commits(self):
        self.write("objects/Thing__c/Thing__c.object-meta.xml")
        self.write("objects/Thing__c/fields/Bad__c.field-meta.xml")
        self.write("customMetadata/Cfg.One.md-meta.xml")
        self.write("classes/T.cls", "@IsTest class T {}")
        bad_field = {"componentType": "CustomField", "fullName": "Thing__c.Bad__c", "problem": "Cannot create a new component with the namespace: X"}
        cmdt = {"componentType": "CustomMetadata", "fullName": "Cfg.One", "problem": "Custom metadata type Cfg__mdt is not available in this organization."}
        ok_obj = {"componentType": "CustomObject", "fullName": "Thing__c"}
        script = [
            _deploy_doc("Failed", [bad_field, cmdt], [ok_obj]),
            {"status": 1, "name": "MetadataTransferError", "message": "Metadata API request failed: fetch failed"},
            _deploy_doc("SucceededPartial", [], [ok_obj]),
            _deploy_doc("Succeeded", [], [cmdt]),       # the custom metadata record comes back once
            _deploy_doc("Succeeded", [], [{"componentType": "ApexClass", "fullName": "T"}]),
        ]
        (failures, removed), calls = self.run_script(script)
        self.assertFalse(self.exists("objects/Thing__c/fields/Bad__c.field-meta.xml"))
        self.assertTrue(self.exists("customMetadata/Cfg.One.md-meta.xml"))
        self.assertIn("CustomField:Thing__c.Bad__c", failures)
        self.assertNotIn("CustomMetadata:Cfg.One", failures)
        self.assertEqual(removed, {})

    def test_resume_reads_the_running_deploy_then_brings_back_saved_custom_metadata(self):
        self.write("objects/Thing__c/Thing__c.object-meta.xml")
        parked = os.path.join(self.run_dir, "left-out", "Cfg.One.md-meta.xml")
        os.makedirs(os.path.dirname(parked))
        with open(parked, "w") as fh:
            fh.write("x")
        original = os.path.join(self.root, "customMetadata", "Cfg.One.md-meta.xml")
        resume = {"step": 3, "job": "0Af000000000001", "parked": {
            "CustomMetadata:Cfg.One": {"files": [[original, parked]], "problem": "Custom metadata type Cfg__mdt is not available in this organization.", "restore": True},
            "CustomField:Thing__c.Ns__c": {"files": [], "problem": "Cannot create a new component with the namespace: X", "restore": False}}}
        calls = []

        def fake_sf(args, cwd, check=False, timeout=None):
            calls.append(args)
            return script.pop(0)
        script = [_deploy_doc("SucceededPartial"), _deploy_doc("Succeeded")]
        self.staging_mod.deploy_phased(self.staging, "a", self.run_dir, fake_sf, lambda m: None, resume=resume)
        self.assertEqual(calls[0][:3], ["project", "deploy", "resume"])
        self.assertEqual(calls[1][:3], ["project", "deploy", "start"])
        self.assertTrue(os.path.exists(original))
        self.assertTrue(os.path.exists(os.path.join(self.run_dir, "deploy-5.json")))
        with open(os.path.join(self.run_dir, "schema-state.json")) as fh:
            self.assertEqual(list(json.load(fh)), ["CustomField:Thing__c.Ns__c"])

    def test_dependents_follow_formulas_and_relationships_not_same_named_fields(self):
        self.write("objects/Account/fields/Gone__c.field-meta.xml", "<CustomField><fullName>Gone__c</fullName></CustomField>")
        self.write("objects/Account/fields/UsesGone__c.field-meta.xml", "<CustomField><formula>Gone__c * 2</formula></CustomField>")
        self.write("objects/Account/fields/UsesUses__c.field-meta.xml", "<CustomField><formula>UsesGone__c + 1</formula></CustomField>")
        self.write("objects/Case/fields/Acct__c.field-meta.xml", "<CustomField><referenceTo>Account</referenceTo></CustomField>")
        self.write("objects/Case/fields/ViaLookup__c.field-meta.xml", "<CustomField><formula>Acct__r.Gone__c</formula></CustomField>")
        self.write("objects/Case/fields/ViaStd__c.field-meta.xml", "<CustomField><formula>Account.UsesGone__c</formula></CustomField>")
        self.write("objects/Case/fields/OwnGone__c.field-meta.xml", "<CustomField><formula>Gone__c</formula></CustomField>")
        self.write("objects/Case/fields/Gone__c.field-meta.xml", "<CustomField><fullName>Gone__c</fullName></CustomField>")
        self.write("objects/Team__c/fields/Roll__c.field-meta.xml", "<CustomField><summaryForeignKey>Opp__c.Gone__c</summaryForeignKey></CustomField>")
        os.remove(os.path.join(self.root, "objects/Account/fields/Gone__c.field-meta.xml"))
        moved = []
        deps = self.staging_mod._dependents(self.staging, ["CustomField:Account.Gone__c"], lambda p: moved.append(p) or (p, p))
        self.assertEqual(sorted(d[0] for d in deps), ["CustomField:Account.UsesGone__c", "CustomField:Account.UsesUses__c",
                                                     "CustomField:Case.ViaLookup__c", "CustomField:Case.ViaStd__c"])

    def test_object_level_record_type_history_error_is_fixed_in_place(self):
        self.write("objects/Case/Case.object-meta.xml",
                   "<CustomObject><recordTypeTrackHistory>true</recordTypeTrackHistory></CustomObject>")
        self.write("objects/Case/fields/A__c.field-meta.xml")
        err = {"componentType": "CustomObject", "fullName": "Case",
               "problem": "Can't set recordTypeTrackHistory on an object with no record types"}
        self.run_script([_deploy_doc("Failed", [err]), _deploy_doc("Succeeded")])
        with open(os.path.join(self.root, "objects/Case/Case.object-meta.xml")) as fh:
            self.assertNotIn("recordTypeTrackHistory", fh.read())
        self.assertTrue(self.exists("objects/Case/fields/A__c.field-meta.xml"))

    def test_apex_leaves_out_root_causes_not_every_failing_class(self):
        self.write("objects/X__c/X__c.object-meta.xml")
        for name, body in {"Broken": "class Broken {}", "UsesBroken": "class UsesBroken {}",
                           "Fine": "class Fine {}", "FineTest": "@IsTest class FineTest {}",
                           "PageUser": "class PageUser { PageReference p = Page.Gone; }"}.items():
            self.write(f"classes/{name}.cls", body)
        self.write("pages/Gone.page", "<apex:page controller=\"Broken\"/>")
        script = [
            _deploy_doc("Succeeded"),
            _deploy_doc("Failed", [
                {"componentType": "ApexClass", "fullName": "Broken", "lineNumber": 3, "problem": "Field does not exist: Nope__c on Account"},
                {"componentType": "ApexClass", "fullName": "UsesBroken", "lineNumber": 1, "problem": "Invalid type: Broken"},
                {"componentType": "ApexPage", "fullName": "Gone", "problem": "Apex class 'Broken' does not exist"},
                {"componentType": "ApexClass", "fullName": "Fine", "problem": "Page Gone does not exist"},
                {"componentType": "ApexClass", "fullName": "FineTest", "problem": "Page Gone does not exist"},
                {"componentType": "ApexClass", "fullName": "PageUser", "problem": "Page Gone does not exist"},
            ]),
            _deploy_doc("Succeeded", [], [{"componentType": "ApexClass", "fullName": "Fine"},
                                          {"componentType": "ApexClass", "fullName": "FineTest"}]),
        ]
        (_, removed), _ = self.run_script(script)
        self.assertEqual(sorted(removed), ["Broken", "Gone", "PageUser", "UsesBroken"])
        self.assertTrue(self.exists("classes/Fine.cls"))
        self.assertTrue(self.exists("classes/FineTest.cls"))


if __name__ == "__main__":
    unittest.main()
