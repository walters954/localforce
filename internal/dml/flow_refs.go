package dml

import (
	"strings"

	"github.com/glade-sh/glade/internal/storage"
)

// flowRefsMaxRelationshipHops bounds a Flow relationship path at the 10
// relationship levels Salesforce allows for a cross-object reference.
const flowRefsMaxRelationshipHops = 10

// Relationship text values include Text and Picklist fields reached through a
// chain of parent relationships. Validate the entire schema path before
// reading records; an unknown path is unsupported. Each hop reads the stored
// parent by the lookup's Id, and a null or missing parent at any hop makes the
// reference null (one- and two-hop rows in flow_relpath_decisions, API 62.0
// and 67.0, extended to every hop). A polymorphic lookup follows the stored
// parent's own object; when that object has no next relationship or terminal
// field the reference is null. Formula fields keep their existing behavior.
func (e *Engine) flowRefsRelationshipValue(reference string, record storage.Record, definition storage.ObjectDefinition) (storage.Value, bool) {
	current, currentDefinition, name, field, null, ok := e.flowRefsParentChainField(reference, record, definition, flowRefsTextField)
	if !ok {
		return storage.Value{}, false
	}
	if null {
		return storage.NullValue(), true
	}
	var value formulaValue
	if stored, present := formulaRecordField(current, name); present && stored.Kind != storage.ValueNull {
		value = formulaStorageValueForDefinition(stored, field)
	} else if strings.TrimSpace(field.DefaultValue) != "" && !present {
		defaulted, ok := defaultValueForRecordFieldWithOptions(e.Org, currentDefinition, current, field, FormulaEvaluationOptions{UserID: e.systemUserID(), PermissionUserFields: e.PermissionUserFields, SetupUserID: e.systemUserID()})
		if !ok {
			return storage.NullValue(), true
		}
		value = formulaStorageValueForDefinition(defaulted, field)
	} else {
		value = formulaFieldValueForDefinition(current, name, field)
	}
	if value.kind == formulaNull {
		return storage.NullValue(), true
	}
	return storage.StringValue(value.asString()), true
}

// flowRefsParentLookupValue reads a parent path that ends in a lookup field as
// the Id the last parent stores, or null when any hop or the lookup is empty.
func (e *Engine) flowRefsParentLookupValue(reference string, record storage.Record, definition storage.ObjectDefinition) (storage.Value, bool) {
	current, _, name, _, null, ok := e.flowRefsParentChainField(reference, record, definition, flowRefsLookupField)
	if !ok {
		return storage.Value{}, false
	}
	if null {
		return storage.NullValue(), true
	}
	value, present := flowRefsStoredLookup(current, name)
	if !present || value.Kind == storage.ValueNull {
		return storage.NullValue(), true
	}
	id := idFromStorageValue(value)
	if id == "" {
		return storage.NullValue(), true
	}
	return storage.IDValue(id), true
}

func flowRefsTextField(field storage.Field) bool {
	return (field.Type == storage.FieldString || field.Type == storage.FieldPicklist) && strings.TrimSpace(field.Formula) == ""
}

func flowRefsLookupField(field storage.Field) bool {
	return field.Type == storage.FieldReference && len(field.ReferenceTo) > 0 && strings.TrimSpace(field.Formula) == ""
}

// flowRefsParentChainField walks every relationship of reference through the
// stored parents and resolves the terminal field on the last one. null
// reports an empty or missing hop; ok is false for an unsupported path.
func (e *Engine) flowRefsParentChainField(reference string, record storage.Record, definition storage.ObjectDefinition, terminal func(storage.Field) bool) (current storage.Record, currentDefinition storage.ObjectDefinition, name string, field storage.Field, null, ok bool) {
	parts := strings.Split(strings.TrimSpace(reference), ".")
	if e == nil || e.Org == nil || len(parts) < 2 || len(parts) > flowRefsMaxRelationshipHops+1 {
		return current, currentDefinition, "", field, false, false
	}
	if !e.flowRefsPath(definition, parts, terminal) {
		return current, currentDefinition, "", field, false, false
	}
	current, currentDefinition = record, definition
	for _, relationship := range parts[:len(parts)-1] {
		parent, parentDefinition, found := e.flowRefsParentRecord(current, currentDefinition, relationship)
		if !found {
			return current, currentDefinition, "", field, true, true
		}
		current, currentDefinition = parent, parentDefinition
	}
	name, found := storage.ResolveFieldName(currentDefinition, formulaSourceNamespace(e.Org.Namespace, currentDefinition), parts[len(parts)-1])
	if !found {
		return current, currentDefinition, "", field, true, true
	}
	field = currentDefinition.Fields[name]
	if !terminal(field) {
		return current, currentDefinition, "", field, false, false
	}
	return current, currentDefinition, name, field, false, true
}

// flowRefsPath reports whether some object each lookup may reference defines
// the rest of the path, ending in a field terminal accepts.
func (e *Engine) flowRefsPath(definition storage.ObjectDefinition, parts []string, terminal func(storage.Field) bool) bool {
	lookup, ok := relationshipLookupField(definition, formulaSourceNamespace(e.Org.Namespace, definition), parts[0])
	if !ok {
		return false
	}
	for _, target := range lookup.ReferenceTo {
		objectName, ok := storage.ResolveObjectName(*e.Org, target)
		if !ok {
			continue
		}
		targetDefinition := e.Org.Objects[objectName].Definition
		if len(parts) == 2 {
			if name, ok := storage.ResolveFieldName(targetDefinition, formulaSourceNamespace(e.Org.Namespace, targetDefinition), parts[1]); ok && terminal(targetDefinition.Fields[name]) {
				return true
			}
			continue
		}
		if e.flowRefsPath(targetDefinition, parts[1:], terminal) {
			return true
		}
	}
	return false
}

// flowRefsStoredLookup reads a lookup value, falling back to the owner and
// audit Ids an insert keeps in the record's system fields.
func flowRefsStoredLookup(record storage.Record, name string) (storage.Value, bool) {
	value, present := formulaRecordField(record, name)
	if !present && !record.HasExplicitNull(name) {
		if value, present = sourceRecordFieldValue(record, name); !present {
			value, present = existingSystemFieldValue(record, name)
		}
	}
	return value, present
}

// flowRefsParentRecord reads the stored parent one relationship above record.
// found is false for an empty lookup, an Id with no stored record, or a
// polymorphic parent whose object has no such relationship.
func (e *Engine) flowRefsParentRecord(record storage.Record, definition storage.ObjectDefinition, relationship string) (storage.Record, storage.ObjectDefinition, bool) {
	namespace := formulaSourceNamespace(e.Org.Namespace, definition)
	lookup, ok := relationshipLookupField(definition, namespace, relationship)
	if !ok {
		return storage.Record{}, storage.ObjectDefinition{}, false
	}
	value, present := flowRefsStoredLookup(record, lookup.APIName)
	if present && value.Kind != storage.ValueNull {
		if id := idFromStorageValue(value); id != "" {
			if parent, parentDefinition, ok := formulaParentRecord(*e.Org, lookup, id); ok {
				return parent, parentDefinition, true
			}
		}
	}
	return formulaParentRelationshipRecord(*e.Org, record, lookup, relationship, namespace)
}

func (e *Engine) flowRefsDecisionRelationshipValue(reference, operation string, source storage.Record, definition storage.ObjectDefinition, frame *flowFrame) (storage.Value, bool) {
	if value, ok := e.flowTypedUserBooleanDecisionValue(reference, source, definition); ok {
		return value, true
	}
	if frame != nil {
		if dot := strings.Index(reference, "."); dot > 0 {
			if output, ok := frame.lookupOutputs[flowFrameKey(reference[:dot])]; ok {
				return e.flowRefsRelationshipValue(reference[dot+1:], output.record, output.definition)
			}
		}
	}
	if value, ok := e.flowRefsRelationshipValue(reference, source, definition); ok {
		return value, true
	}
	// A parent path ending in a lookup field answers IsNull from the Id the
	// last parent stores. Id equality forms on these paths are not modeled.
	if strings.EqualFold(strings.TrimSpace(operation), "isNull") {
		if value, ok := e.flowRefsParentLookupValue(reference, source, definition); ok {
			return value, true
		}
	}
	// <relationship>.Id is the triggering record's lookup value
	// (record_save_residuals flow rows: $Record.Account.Id IsNull false on a
	// Task whose WhatId is an Account, API 62.0 and 67.0).
	if e != nil && e.Org != nil {
		if relationship, field, nested := strings.Cut(strings.TrimSpace(reference), "."); nested && strings.EqualFold(field, "Id") && !strings.HasPrefix(relationship, "$") {
			return sourceRecordRelationshipValue(source, definition, e.Org.Namespace, reference)
		}
	}
	return storage.Value{}, false
}

// A typed User relationship does not match a Group owner. Resolve the declared
// relationship and Boolean field before reading the stored parent record.
func (e *Engine) flowTypedUserBooleanDecisionValue(reference string, source storage.Record, definition storage.ObjectDefinition) (storage.Value, bool) {
	if e == nil || e.Org == nil {
		return storage.Value{}, false
	}
	relationship, target, typed := strings.Cut(strings.TrimSpace(reference), ":")
	typeName, fieldName, fieldPath := strings.Cut(target, ".")
	if !typed || !fieldPath || !strings.EqualFold(typeName, "User") || strings.Contains(fieldName, ".") {
		return storage.Value{}, false
	}
	lookup, ok := relationshipLookupField(definition, e.Org.Namespace, relationship)
	if !ok || lookup.Type != storage.FieldReference {
		return storage.Value{}, false
	}
	allowed := map[string]bool{}
	for _, target := range lookup.ReferenceTo {
		allowed[strings.ToLower(target)] = true
	}
	if len(allowed) != 2 || !allowed["user"] || !allowed["group"] {
		return storage.Value{}, false
	}
	userName, ok := storage.ResolveObjectName(*e.Org, "User")
	if !ok {
		return storage.Value{}, false
	}
	userDefinition := e.Org.Objects[userName].Definition
	fieldName, ok = storage.ResolveFieldName(userDefinition, e.Org.Namespace, fieldName)
	if !ok || userDefinition.Fields[fieldName].Type != storage.FieldBoolean || userDefinition.Fields[fieldName].Formula != "" {
		return storage.Value{}, false
	}
	owner, present := sourceRecordFieldValue(source, lookup.APIName)
	if !present || owner.Kind == storage.ValueNull {
		return storage.NullValue(), true
	}
	parent, parentDefinition, found := formulaParentRecord(*e.Org, lookup, idFromStorageValue(owner))
	if !found || !strings.EqualFold(parentDefinition.APIName, userName) {
		return storage.NullValue(), true
	}
	value, present := sourceRecordFieldValue(parent, fieldName)
	if !present {
		return storage.NullValue(), true
	}
	if value.Kind != storage.ValueBoolean && value.Kind != storage.ValueNull {
		return storage.Value{}, false
	}
	return value.Clone(), true
}

// flowRefsRelationshipIDValue reads <Relationship>.Id of the triggering record
// as the lookup's own Id. Native rows (flow_relationship_id_update, API 62.0 and
// 67.0): a before-save Update Records assignment of $Record.Parent.Id stored the
// 18-character parent Id in a text field and null when the lookup was empty.
// Native self-lookup assignments also succeed for populated and empty values
// (flow_relationship_id_target_boundary/org.tsv, API 62.0 and 67.0).
func (e *Engine) flowRefsRelationshipIDValue(reference string, record storage.Record, definition storage.ObjectDefinition, target storage.Field) (storage.Value, bool) {
	parts := strings.Split(strings.TrimSpace(reference), ".")
	if e == nil || e.Org == nil || len(parts) != 2 || !strings.EqualFold(parts[1], "Id") {
		return storage.Value{}, false
	}
	lookup, ok := relationshipLookupField(definition, e.Org.Namespace, parts[0])
	if !ok || lookup.Type != storage.FieldReference {
		return storage.Value{}, false
	}
	value, present := sourceRecordFieldValue(record, lookup.APIName)
	if !present || value.Kind == storage.ValueNull {
		return storage.NullValue(), true
	}
	id := idFromStorageValue(value)
	if storage.ValidateID(id) != nil {
		return storage.Value{}, false
	}
	if target.Type == storage.FieldString {
		// Stored Ids are 15 characters; native text carries the 18-character form.
		return storage.StringValue(formulaCaseSafeID(string(id))), true
	}
	return storage.IDValue(id), true
}
