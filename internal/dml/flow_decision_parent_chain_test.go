package dml

import (
	"testing"

	"github.com/glade-sh/glade/internal/storage"
)

const (
	parentChainProfileID   = storage.ID("00e000000000001")
	parentChainRoleID      = storage.ID("00E000000000001")
	parentChainBareUserID  = storage.ID("005000000000002")
	parentChainQueueID     = storage.ID("00G000000000001")
	parentChainOwnedAcct   = storage.ID("001000000000001")
	parentChainBareAcct    = storage.ID("001000000000002")
	parentChainMarkerField = "Marker__c"
)

// parentChainDecisionOrg builds a schema where a record-triggered decision
// reads parents through stored lookups: Opportunity -> Account -> Owner (User)
// -> Profile, and Case -> Owner (User or Group) -> UserRole.
func parentChainDecisionOrg(object string, flat bool, criteria []storage.WorkflowCriteriaItem) storage.OrgState {
	org := storage.NewOrgState()
	text := func(name string) storage.Field { return storage.Field{APIName: name, Type: storage.FieldString} }
	ref := func(name, relationship string, targets ...string) storage.Field {
		return storage.Field{APIName: name, Type: storage.FieldReference, ReferenceTo: targets, RelationshipName: relationship}
	}
	define := func(name, prefix string, fields ...storage.Field) {
		definition := storage.ObjectDefinition{APIName: name, KeyPrefix: prefix, Fields: map[string]storage.Field{}}
		for _, field := range fields {
			definition.Fields[field.APIName] = field
		}
		org.Objects[name] = storage.ObjectState{Definition: definition, Records: map[storage.ID]storage.Record{}}
	}
	define("Profile", "00e", text("Name"))
	define("UserRole", "00E", text("Name"))
	define("User", "005", text("LastName"), ref("ProfileId", "Profile", "Profile"), ref("UserRoleId", "UserRole", "UserRole"))
	define("Group", "00G", text("Name"))
	define("Account", "001", text("Name"), ref("OwnerId", "Owner", "User"))
	define("Opportunity", "006", text("Name"), text(parentChainMarkerField), ref("AccountId", "Account", "Account"))
	define("Case", "500", text("Subject"), text(parentChainMarkerField), ref("OwnerId", "Owner", "Group", "User"))

	put := func(object string, record storage.Record) {
		record.Object = object
		org.Objects[object].Records[record.ID] = record
	}
	put("Profile", storage.Record{ID: parentChainProfileID, Fields: map[string]storage.Value{"Name": storage.StringValue("Account Executives")}})
	put("UserRole", storage.Record{ID: parentChainRoleID, Fields: map[string]storage.Value{"Name": storage.StringValue("Support Lead")}})
	put("User", storage.Record{ID: storage.DefaultUserID, Fields: map[string]storage.Value{
		"LastName":   storage.StringValue("Runner"),
		"ProfileId":  storage.IDValue(parentChainProfileID),
		"UserRoleId": storage.IDValue(parentChainRoleID),
	}})
	put("User", storage.Record{ID: parentChainBareUserID, Fields: map[string]storage.Value{"LastName": storage.StringValue("Bare")}})
	put("Group", storage.Record{ID: parentChainQueueID, Fields: map[string]storage.Value{"Name": storage.StringValue("Queue")}})
	// An insert that names no owner keeps the running user in System.OwnerID only.
	owned := storage.Record{ID: parentChainOwnedAcct, Fields: map[string]storage.Value{"Name": storage.StringValue("Owned")}}
	owned.System.OwnerID = storage.DefaultUserID
	put("Account", owned)
	put("Account", storage.Record{ID: parentChainBareAcct, Fields: map[string]storage.Value{
		"Name":    storage.StringValue("Bare owner"),
		"OwnerId": storage.IDValue(parentChainBareUserID),
	}})

	mark := func(value string) []storage.FlowStep {
		return []storage.FlowStep{{Kind: "fieldUpdate", FieldUpdates: []storage.WorkflowFieldUpdate{{Field: parentChainMarkerField, LiteralValue: value}}}}
	}
	branches := []storage.FlowBranch{
		{Name: "Matched", Criteria: criteria, Steps: mark("matched")},
		{Name: "Otherwise", Default: true, Steps: mark("default")},
	}
	rule := storage.FlowRule{Name: "ParentChainDecision", Active: true, TriggerType: "RecordAfterSave", RecordTriggerType: "Create"}
	if flat {
		rule.Branches = branches
	} else {
		rule.Steps = []storage.FlowStep{{Kind: "decision", Branches: branches}}
	}
	state := org.Objects[object]
	state.Definition.FlowRules = []storage.FlowRule{rule}
	org.Objects[object] = state
	return org
}

// Record-triggered Flow reads $Record.<relationship>...<field> through each
// stored parent, and a null lookup at any hop makes the reference null.
func TestFlowDecisionReadsMultiHopParentChain(t *testing.T) {
	equals := func(field, value string) []storage.WorkflowCriteriaItem {
		return []storage.WorkflowCriteriaItem{{Field: field, Operation: "equals", Value: value}}
	}
	isNull := func(field string) []storage.WorkflowCriteriaItem {
		return []storage.WorkflowCriteriaItem{{Field: field, Operation: "isNull", Value: "true"}}
	}
	const threeHop = "Account.Owner.Profile.Name"
	const ownerRole = "Owner.UserRole.Name"
	for _, tc := range []struct {
		name     string
		object   string
		flat     bool
		criteria []storage.WorkflowCriteriaItem
		fields   map[string]storage.Value
		want     string
	}{
		{name: "threeHopMatches", object: "Opportunity", criteria: equals(threeHop, "Account Executives"), fields: map[string]storage.Value{"AccountId": storage.IDValue(parentChainOwnedAcct)}, want: "matched"},
		{name: "threeHopFlatMatches", object: "Opportunity", flat: true, criteria: equals(threeHop, "Account Executives"), fields: map[string]storage.Value{"AccountId": storage.IDValue(parentChainOwnedAcct)}, want: "matched"},
		{name: "threeHopDiffers", object: "Opportunity", criteria: equals(threeHop, "Sales Leadership"), fields: map[string]storage.Value{"AccountId": storage.IDValue(parentChainOwnedAcct)}, want: "default"},
		{name: "threeHopPopulatedNotNull", object: "Opportunity", criteria: isNull(threeHop), fields: map[string]storage.Value{"AccountId": storage.IDValue(parentChainOwnedAcct)}, want: "default"},
		{name: "emptyFirstLookupNeverEquals", object: "Opportunity", criteria: equals(threeHop, "Account Executives"), want: "default"},
		{name: "emptyFirstLookupIsNull", object: "Opportunity", criteria: isNull(threeHop), want: "matched"},
		{name: "emptyMiddleLookupNeverEquals", object: "Opportunity", criteria: equals(threeHop, "Account Executives"), fields: map[string]storage.Value{"AccountId": storage.IDValue(parentChainBareAcct)}, want: "default"},
		{name: "emptyMiddleLookupIsNull", object: "Opportunity", criteria: isNull(threeHop), fields: map[string]storage.Value{"AccountId": storage.IDValue(parentChainBareAcct)}, want: "matched"},
		{name: "polymorphicUserOwnerTwoHop", object: "Case", criteria: equals(ownerRole, "Support Lead"), fields: map[string]storage.Value{"OwnerId": storage.IDValue(storage.DefaultUserID)}, want: "matched"},
		{name: "polymorphicGroupOwnerNeverEquals", object: "Case", criteria: equals(ownerRole, "Support Lead"), fields: map[string]storage.Value{"OwnerId": storage.IDValue(parentChainQueueID)}, want: "default"},
		{name: "polymorphicGroupOwnerIsNull", object: "Case", criteria: isNull(ownerRole), fields: map[string]storage.Value{"OwnerId": storage.IDValue(parentChainQueueID)}, want: "matched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			org := parentChainDecisionOrg(tc.object, tc.flat, tc.criteria)
			engine := NewEngine(&org)
			fields := map[string]storage.Value{}
			for name, value := range tc.fields {
				fields[name] = value
			}
			if tc.object == "Opportunity" {
				fields["Name"] = storage.StringValue("Chain")
			} else {
				fields["Subject"] = storage.StringValue("Chain")
			}
			results := engine.Insert([]storage.Record{{Object: tc.object, Fields: fields}})
			if len(results) != 1 || !results[0].Success {
				t.Fatalf("insert=%+v", results)
			}
			stored := org.Objects[tc.object].Records[results[0].ID]
			if got := stored.Fields[parentChainMarkerField].String; got != tc.want {
				t.Fatalf("marker=%q want %q", got, tc.want)
			}
		})
	}
}

// A parent path that ends in a lookup field answers IsNull from the parent's
// stored lookup, through one or more relationships.
func TestFlowDecisionParentLookupFieldIsNull(t *testing.T) {
	isNull := func(field, want string) []storage.WorkflowCriteriaItem {
		return []storage.WorkflowCriteriaItem{{Field: field, Operation: "isNull", Value: want}}
	}
	for _, tc := range []struct {
		name     string
		criteria []storage.WorkflowCriteriaItem
		account  storage.ID
		want     string
	}{
		{name: "oneHopPopulatedNotNull", criteria: isNull("Account.Manager__c", "false"), account: parentChainOwnedAcct, want: "matched"},
		{name: "oneHopEmptyNotNull", criteria: isNull("Account.Manager__c", "false"), account: parentChainBareAcct, want: "default"},
		{name: "oneHopEmptyIsNull", criteria: isNull("Account.Manager__c", "true"), account: parentChainBareAcct, want: "matched"},
		{name: "emptyFirstLookupIsNull", criteria: isNull("Account.Manager__c", "true"), want: "matched"},
		{name: "twoHopPopulatedNotNull", criteria: isNull("Account.Owner.ProfileId", "false"), account: parentChainOwnedAcct, want: "matched"},
		{name: "twoHopEmptyIsNull", criteria: isNull("Account.Owner.ProfileId", "true"), account: parentChainBareAcct, want: "matched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			org := parentChainDecisionOrg("Opportunity", false, tc.criteria)
			withAccountManager(&org)
			engine := NewEngine(&org)
			fields := map[string]storage.Value{"Name": storage.StringValue("Chain")}
			if tc.account != "" {
				fields["AccountId"] = storage.IDValue(tc.account)
			}
			results := engine.Insert([]storage.Record{{Object: "Opportunity", Fields: fields}})
			if len(results) != 1 || !results[0].Success {
				t.Fatalf("insert=%+v", results)
			}
			if got := org.Objects["Opportunity"].Records[results[0].ID].Fields[parentChainMarkerField].String; got != tc.want {
				t.Fatalf("marker=%q want %q", got, tc.want)
			}
		})
	}
	// Id comparison forms are not modeled for these paths.
	org := parentChainDecisionOrg("Opportunity", false, []storage.WorkflowCriteriaItem{{Field: "Account.Manager__c", Operation: "equals", Value: string(storage.DefaultUserID)}})
	withAccountManager(&org)
	engine := NewEngine(&org)
	results := engine.Insert([]storage.Record{{Object: "Opportunity", Fields: map[string]storage.Value{"Name": storage.StringValue("Chain"), "AccountId": storage.IDValue(parentChainOwnedAcct)}}})
	if len(results) != 1 || results[0].Success {
		t.Fatalf("lookup equality became supported: %+v", results)
	}
}

// withAccountManager adds a User lookup to Account, populated only on the
// account the running user owns.
func withAccountManager(org *storage.OrgState) {
	state := org.Objects["Account"]
	state.Definition.Fields["Manager__c"] = storage.Field{APIName: "Manager__c", Type: storage.FieldReference, ReferenceTo: []string{"User"}, RelationshipName: "Manager__r"}
	owned := state.Records[parentChainOwnedAcct]
	owned.Fields["Manager__c"] = storage.IDValue(storage.DefaultUserID)
	state.Records[parentChainOwnedAcct] = owned
	org.Objects["Account"] = state
}

// A relationship name the schema does not define stays unsupported rather
// than reading as null.
func TestFlowDecisionUnknownParentChainStaysUnsupported(t *testing.T) {
	org := parentChainDecisionOrg("Opportunity", false, []storage.WorkflowCriteriaItem{{Field: "Account.Owner.Manager.Name", Operation: "equals", Value: "x"}})
	engine := NewEngine(&org)
	results := engine.Insert([]storage.Record{{Object: "Opportunity", Fields: map[string]storage.Value{"Name": storage.StringValue("Chain"), "AccountId": storage.IDValue(parentChainOwnedAcct)}}})
	if len(results) != 1 || results[0].Success {
		t.Fatalf("unknown relationship path was accepted: %+v", results)
	}
}
