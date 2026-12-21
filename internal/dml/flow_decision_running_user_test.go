package dml

import (
	"testing"

	"github.com/glade-sh/glade/internal/storage"
)

// runningUserDecisionOrg reuses the parent-chain schema and gives the default
// running user a FirstName. The bare user has no FirstName, Profile or role.
func runningUserDecisionOrg(flat bool, triggerType string, criteria []storage.WorkflowCriteriaItem) storage.OrgState {
	org := parentChainDecisionOrg("Opportunity", flat, criteria)
	users := org.Objects["User"]
	users.Definition.Fields["FirstName"] = storage.Field{APIName: "FirstName", Type: storage.FieldString}
	runner := users.Records[storage.DefaultUserID]
	runner.Fields["FirstName"] = storage.StringValue("Marketo")
	users.Records[storage.DefaultUserID] = runner
	org.Objects["User"] = users
	state := org.Objects["Opportunity"]
	state.Definition.FlowRules[0].TriggerType = triggerType
	org.Objects["Opportunity"] = state
	return org
}

// A decision on $User.<field> or $User.<relationship>...<field> reads the
// running user's stored User record: the default user, or the System.runAs
// user the VM sets on the engine.
func TestFlowDecisionReadsRunningUserFields(t *testing.T) {
	criterion := func(field, operation, value string) []storage.WorkflowCriteriaItem {
		return []storage.WorkflowCriteriaItem{{Field: field, Operation: operation, Value: value}}
	}
	for _, tc := range []struct {
		name     string
		criteria []storage.WorkflowCriteriaItem
		runAs    storage.ID
		want     string
	}{
		{name: "firstNameMatches", criteria: criterion("$User.FirstName", "equals", "Marketo"), want: "matched"},
		{name: "firstNameDiffers", criteria: criterion("$User.FirstName", "equals", "Support Center"), want: "default"},
		{name: "firstNameNotEqual", criteria: criterion("$User.FirstName", "notEqual", "Support Center"), want: "matched"},
		{name: "runAsUserBlankFirstNameNeverEquals", criteria: criterion("$User.FirstName", "equals", "Marketo"), runAs: parentChainBareUserID, want: "default"},
		{name: "runAsUserBlankFirstNameIsNull", criteria: criterion("$User.FirstName", "isNull", "true"), runAs: parentChainBareUserID, want: "matched"},
		{name: "profileNameMatches", criteria: criterion("$User.Profile.Name", "equals", "Account Executives"), want: "matched"},
		{name: "runAsUserWithoutProfileIsNull", criteria: criterion("$User.Profile.Name", "isNull", "true"), runAs: parentChainBareUserID, want: "matched"},
		{name: "roleNameMatches", criteria: criterion("$User.UserRole.Name", "equals", "Support Lead"), want: "matched"},
	} {
		for _, route := range []struct {
			name        string
			flat        bool
			triggerType string
		}{
			{name: "orderedAfterSave", triggerType: "RecordAfterSave"},
			{name: "flatAfterSave", flat: true, triggerType: "RecordAfterSave"},
			{name: "orderedBeforeSave", triggerType: "RecordBeforeSave"},
			{name: "flatBeforeSave", flat: true, triggerType: "RecordBeforeSave"},
		} {
			t.Run(tc.name+"/"+route.name, func(t *testing.T) {
				org := runningUserDecisionOrg(route.flat, route.triggerType, tc.criteria)
				engine := NewEngine(&org)
				if tc.runAs != "" {
					engine.UserID = tc.runAs
				}
				results := engine.Insert([]storage.Record{{Object: "Opportunity", Fields: map[string]storage.Value{"Name": storage.StringValue("Running user")}}})
				if len(results) != 1 || !results[0].Success {
					t.Fatalf("insert=%+v", results)
				}
				if got := org.Objects["Opportunity"].Records[results[0].ID].Fields[parentChainMarkerField].String; got != tc.want {
					t.Fatalf("marker=%q want %q", got, tc.want)
				}
			})
		}
	}
}

// A $User field the User object does not define stays unsupported.
func TestFlowDecisionUnknownRunningUserFieldStaysUnsupported(t *testing.T) {
	org := runningUserDecisionOrg(false, "RecordAfterSave", []storage.WorkflowCriteriaItem{{Field: "$User.Nickname__c", Operation: "equals", Value: "x"}})
	engine := NewEngine(&org)
	results := engine.Insert([]storage.Record{{Object: "Opportunity", Fields: map[string]storage.Value{"Name": storage.StringValue("Running user")}}})
	if len(results) != 1 || results[0].Success {
		t.Fatalf("unknown $User field was accepted: %+v", results)
	}
}
