package apextest

import "testing"

// rollupPriorFlow is an after-save CreateAndUpdate flow on the roll-up parent
// whose decision reads $Record__Prior and Is Changed on a field the roll-up
// does not write.
const rollupPriorFlow = `<?xml version="1.0" encoding="UTF-8"?>
<Flow xmlns="http://soap.sforce.com/2006/04/metadata">
    <apiVersion>62.0</apiVersion>
    <decisions>
        <name>Tag_Set_From_Null</name>
        <label>Tag Set From Null</label>
        <locationX>0</locationX>
        <locationY>0</locationY>
        <defaultConnectorLabel>No</defaultConnectorLabel>
        <rules>
            <name>Yes</name>
            <conditionLogic>and</conditionLogic>
            <conditions>
                <leftValueReference>$Record__Prior.Tag__c</leftValueReference>
                <operator>IsNull</operator>
                <rightValue><booleanValue>true</booleanValue></rightValue>
            </conditions>
            <conditions>
                <leftValueReference>$Record.Tag__c</leftValueReference>
                <operator>IsChanged</operator>
                <rightValue><booleanValue>true</booleanValue></rightValue>
            </conditions>
            <conditions>
                <leftValueReference>$Record.Tag__c</leftValueReference>
                <operator>IsNull</operator>
                <rightValue><booleanValue>false</booleanValue></rightValue>
            </conditions>
            <connector><targetReference>Mark_Hit</targetReference></connector>
            <label>Yes</label>
        </rules>
    </decisions>
    <label>Rollup Parent Prior</label>
    <processType>AutoLaunchedFlow</processType>
    <recordUpdates>
        <name>Mark_Hit</name>
        <label>Mark Hit</label>
        <locationX>0</locationX>
        <locationY>0</locationY>
        <inputAssignments>
            <field>Hit__c</field>
            <value><stringValue>yes</stringValue></value>
        </inputAssignments>
        <inputReference>$Record</inputReference>
    </recordUpdates>
    <start>
        <locationX>0</locationX>
        <locationY>0</locationY>
        <connector><targetReference>Tag_Set_From_Null</targetReference></connector>
        <object>RpP__c</object>
        <recordTriggerType>CreateAndUpdate</recordTriggerType>
        <triggerType>RecordAfterSave</triggerType>
    </start>
    <status>Active</status>
</Flow>`

// A child insert that recalculates a roll-up re-saves the parent, and the
// parent's record-triggered flows run on that save with the parent as it was
// before the roll-up as $Record__Prior, the same record its update triggers
// see as Trigger.old. A decision on $Record__Prior and Is Changed must be
// evaluated there rather than rejected for a missing prior record.
func TestFlowRollupParentSaveReadsParentPrior(t *testing.T) {
	const api = "62.0"
	text := func(name string) string {
		return `<CustomField xmlns="http://soap.sforce.com/2006/04/metadata"><fullName>` + name + `</fullName><label>` + name + `</label><length>40</length><type>Text</type></CustomField>`
	}
	root := gapNeighborProject(t, api, map[string]string{
		"objects/RpP__c/RpP__c.object-meta.xml":       gapObject("Rp P", ""),
		"objects/RpP__c/fields/Tag__c.field-meta.xml": text("Tag__c"),
		"objects/RpP__c/fields/Hit__c.field-meta.xml": text("Hit__c"),
		"objects/RpP__c/fields/Cnt__c.field-meta.xml": `<CustomField xmlns="http://soap.sforce.com/2006/04/metadata"><fullName>Cnt__c</fullName><label>Cnt</label><summaryForeignKey>RpC__c.P__c</summaryForeignKey><summaryOperation>count</summaryOperation><type>Summary</type></CustomField>`,
		"objects/RpC__c/RpC__c.object-meta.xml":       `<CustomObject xmlns="http://soap.sforce.com/2006/04/metadata"><label>Rp C</label><pluralLabel>Rp Cs</pluralLabel><nameField><label>Name</label><type>Text</type></nameField><deploymentStatus>Deployed</deploymentStatus><sharingModel>ControlledByParent</sharingModel></CustomObject>`,
		"objects/RpC__c/fields/P__c.field-meta.xml":   `<CustomField xmlns="http://soap.sforce.com/2006/04/metadata"><fullName>P__c</fullName><label>P</label><referenceTo>RpP__c</referenceTo><relationshipLabel>Rp Cs</relationshipLabel><relationshipName>RpCs</relationshipName><type>MasterDetail</type><reparentableMasterDetail>false</reparentableMasterDetail></CustomField>`,
		"flows/Rollup_Parent_Prior.flow-meta.xml":     rollupPriorFlow,
		"classes/RpTest.cls": `@IsTest private class RpTest {
  @IsTest static void allOrNoneChildInsert() {
    RpP__c p = new RpP__c(Name = 'p'); insert p;
    insert new RpC__c(Name = 'c', P__c = p.Id);
    RpP__c stored = [SELECT Cnt__c, Hit__c FROM RpP__c WHERE Id = :p.Id];
    System.assertEquals(1, stored.Cnt__c);
    System.assertEquals(null, stored.Hit__c, 'the roll-up save leaves Tag__c unchanged');
  }
  @IsTest static void partialChildInsert() {
    RpP__c p = new RpP__c(Name = 'p'); insert p;
    List<Database.SaveResult> results = Database.insert(new List<RpC__c>{ new RpC__c(Name = 'c', P__c = p.Id) }, false);
    System.assert(results[0].isSuccess(), String.valueOf(results[0].getErrors()));
    RpP__c stored = [SELECT Cnt__c, Hit__c FROM RpP__c WHERE Id = :p.Id];
    System.assertEquals(1, stored.Cnt__c);
    System.assertEquals(null, stored.Hit__c);
  }
  @IsTest static void taggedParentThenChildInsert() {
    RpP__c p = new RpP__c(Name = 'p'); insert p;
    p.Tag__c = 'set'; update p;
    insert new RpC__c(Name = 'c', P__c = p.Id);
    RpP__c stored = [SELECT Cnt__c, Tag__c FROM RpP__c WHERE Id = :p.Id];
    System.assertEquals(1, stored.Cnt__c);
    System.assertEquals('set', stored.Tag__c);
  }
}`,
		"classes/RpTest.cls-meta.xml":     gapClassMeta(api),
		"profiles/Admin.profile-meta.xml": gapAdminProfile([]string{"RpP__c", "RpC__c"}, []string{"RpP__c.Cnt__c"}, []string{"RpP__c.Tag__c", "RpP__c.Hit__c"}),
	})
	gapRun(t, root, "RpTest")
}
