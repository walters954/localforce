package apextest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A permission set group that names a muting permission set the project does
// not contain is a deploy failure of that group only. Salesforce compiles and
// runs Apex in an org without the group, so tests that do not use it run.
// The group's error is still reported once as a project error.
func TestInvalidMutingPermissionSetGroupDoesNotBlockUnrelatedTests(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(permissionGroupFixture)); err != nil {
		t.Fatal(err)
	}
	group := filepath.Join(root, "force-app/main/default/permissionsetgroups/UnrelatedMutedGroup.permissionsetgroup-meta.xml")
	body := `<?xml version="1.0" encoding="UTF-8"?>
<PermissionSetGroup xmlns="http://soap.sforce.com/2006/04/metadata">
    <label>Unrelated Muted Group</label>
    <mutingPermissionSets>Missing_Muted_Set</mutingPermissionSets>
    <permissionSets>SampleMember</permissionSets>
    <status>Updated</status>
</PermissionSetGroup>
`
	if err := os.WriteFile(group, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	run := Run(loadTestIndex(t, root), Options{NoDiskCache: true, Parallelism: 1})
	passed := 0
	projectError := false
	for _, suite := range run.Suites {
		for _, c := range suite.Cases {
			if suite.Name == "GroupInventoryTest" {
				if c.Status != "pass" {
					t.Errorf("%s.%s: status=%s problem=%+v", suite.Name, c.MethodName, c.Status, c.Problem)
				} else {
					passed++
				}
				continue
			}
			if c.Problem != nil && strings.Contains(c.Problem.Message, "Missing_Muted_Set") {
				projectError = true
			}
		}
	}
	if passed != 2 {
		t.Fatalf("expected both fixture methods to pass despite the invalid group, got %d (%s)", passed, firstRunProblem(run))
	}
	if !projectError {
		t.Fatalf("expected the invalid muting permission set to be reported as a project error; suites=%+v", run.Suites)
	}
}
