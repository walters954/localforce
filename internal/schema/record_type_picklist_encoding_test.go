package schema

import "testing"

// Metadata API stores record type picklist value names percent-encoded: the
// value "N/A" is written as "N%2FA" in a .recordType-meta.xml file. The
// default must be the decoded value, or an insert that applies the record
// type default fails the restricted picklist check.
func TestRecordTypePicklistDefaultsDecodePercentEncoding(t *testing.T) {
	got := recordTypePicklistDefaults([]recordTypePicklistXML{
		{Picklist: "Status__c", Values: []recordTypePickValueXML{{FullName: "N%2FA", Default: true}, {FullName: "No"}}},
		{Picklist: "Stage__c", Values: []recordTypePickValueXML{{FullName: "Closed %28Won%29", Default: true}}},
		{Picklist: "Plain__c", Values: []recordTypePickValueXML{{FullName: "100% Done", Default: true}}},
		{Picklist: "Percent__c", Values: []recordTypePickValueXML{{FullName: "50%25", Default: true}}},
	})
	want := map[string]string{
		"Status__c":  "N/A",
		"Stage__c":   "Closed (Won)",
		"Plain__c":   "100% Done", // not a valid escape: kept as written
		"Percent__c": "50%",
	}
	for field, value := range want {
		if got[field] != value {
			t.Errorf("default for %s = %q, want %q", field, got[field], value)
		}
	}
}
