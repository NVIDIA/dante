// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"
)

// expectedResourcePageSize is the number of resources read in each NICo page.
const expectedResourcePageSize = 100

// expectedResourceDefinition describes the NICo endpoints and stable lookup for
// one Expected Resource type.
type expectedResourceDefinition struct {
	// kind is the public resource type selected by callers.
	kind ExpectedResourceKind
	// collectionRoute is the OpenAPI path used for list and create.
	collectionRoute string
	// detailRoute is the OpenAPI path used for read and patch.
	detailRoute string
	// lookupField is the immutable field used to find one record.
	lookupField string
	// requiredDesiredFields must be present before a resource can be created.
	requiredDesiredFields []string
}

// expectedResourceDefinitions supplies the REST details for each supported
// Expected Resource type.
var expectedResourceDefinitions = map[ExpectedResourceKind]expectedResourceDefinition{
	ExpectedMachineResource: {
		kind:                  ExpectedMachineResource,
		collectionRoute:       "/v2/org/{org}/nico/expected-machine",
		detailRoute:           "/v2/org/{org}/nico/expected-machine/{expectedMachineId}",
		lookupField:           "bmcMacAddress",
		requiredDesiredFields: []string{"chassisSerialNumber"},
	},
	ExpectedRackResource: {
		kind:                  ExpectedRackResource,
		collectionRoute:       "/v2/org/{org}/nico/expected-rack",
		detailRoute:           "/v2/org/{org}/nico/expected-rack/{id}",
		lookupField:           "rackId",
		requiredDesiredFields: []string{"rackProfileId"},
	},
	ExpectedSwitchResource: {
		kind:                  ExpectedSwitchResource,
		collectionRoute:       "/v2/org/{org}/nico/expected-switch",
		detailRoute:           "/v2/org/{org}/nico/expected-switch/{expectedSwitchId}",
		lookupField:           "bmcMacAddress",
		requiredDesiredFields: []string{"switchSerialNumber"},
	},
	ExpectedPowerShelfResource: {
		kind:                  ExpectedPowerShelfResource,
		collectionRoute:       "/v2/org/{org}/nico/expected-power-shelf",
		detailRoute:           "/v2/org/{org}/nico/expected-power-shelf/{expectedPowerShelfId}",
		lookupField:           "bmcMacAddress",
		requiredDesiredFields: []string{"shelfSerialNumber"},
	},
}

// ReconcileExpectedResource makes one site-scoped Expected Resource match spec.
// It lists every page, finds one record by its stable lookup, creates a missing
// record, patches only changed returned fields, and reads back every write.
// A create conflict is re-read and verified; it is not treated as an upsert.
//
// It checks the selected routes before calling NICo. Task evidence includes
// operation metadata, never request payloads, response bodies, or credentials.
func (s *MachineFlowSession) ReconcileExpectedResource(
	ctx context.Context,
	spec ExpectedResourceSpec,
) (ExpectedResourceResult, []LifecycleOperationResult, error) {
	definition, err := normalizeExpectedResourceSpec(&spec)
	if err != nil {
		return ExpectedResourceResult{}, nil, err
	}
	if spec.Kind == ExpectedSwitchResource && !s.dryRun {
		if err := adaptExpectedSwitchInterfaces(s.req.OpenAPISpec, spec.Desired); err != nil {
			return ExpectedResourceResult{}, nil, err
		}
	}

	if s.dryRun {
		id := expectedResourceDryRunID(spec, definition)
		resource := expectedResourceCreatePayload(spec, definition)
		for _, field := range expectedResourceCredentialFieldNames {
			delete(resource, field)
		}
		resource["id"] = id

		result := ExpectedResourceResult{
			Kind:     spec.Kind,
			ID:       id,
			SiteID:   spec.SiteID,
			Action:   ExpectedResourceCreated,
			Resource: resource,
		}
		operations := []LifecycleOperationResult{
			dryRunMachineFlowOperation(
				"list-"+string(spec.Kind)+"s",
				http.MethodGet,
				expectedResourceCollectionEvidencePath(definition),
				string(spec.Kind),
				"",
			),
			dryRunMachineFlowOperation(
				"create-"+string(spec.Kind),
				http.MethodPost,
				expectedResourceCollectionEvidencePath(definition),
				string(spec.Kind),
				id,
			),
			dryRunMachineFlowOperation(
				"observe-"+string(spec.Kind),
				http.MethodGet,
				expectedResourceDetailEvidencePath(definition),
				string(spec.Kind),
				id,
			),
		}
		return result, operations, nil
	}

	contractOp, err := validateExpectedResourceOpenAPIContract(s.req, definition)
	operations := []LifecycleOperationResult{contractOp}
	if err != nil {
		return ExpectedResourceResult{}, operations, err
	}

	resources, listOperations, err := s.listExpectedResources(ctx, spec, definition)
	operations = append(operations, listOperations...)
	if err != nil {
		return ExpectedResourceResult{}, operations, err
	}

	// A stable lookup must return one record. Multiple records need operator action.
	matches := findExpectedResource(resources, spec, definition)
	switch len(matches) {
	case 0:
		return s.createExpectedResource(ctx, spec, definition, operations)
	case 1:
		return s.reconcileExistingExpectedResource(
			ctx,
			spec,
			definition,
			matches[0],
			operations,
			ExpectedResourceUnchanged,
			false,
		)
	default:
		err := fmt.Errorf(
			"%s stable identity resolved to %d records; expected exactly one",
			expectedResourceDisplayName(spec.Kind),
			len(matches),
		)
		return failLastExpectedResourceOperation(operations, err)
	}
}

// expectedResourceDryRunID makes a repeatable, distinct ID for dry-run output.
func expectedResourceDryRunID(spec ExpectedResourceSpec, definition expectedResourceDefinition) string {
	identity := spec.ManagementMAC
	if definition.lookupField == "rackId" {
		identity = spec.RackID
	}

	identity = strings.NewReplacer(":", "-", "/", "-", " ", "-").Replace(identity)
	return "dry-run-" + string(spec.Kind) + "-" + identity
}

// createExpectedResource POSTs a missing resource and verifies the response by ID.
func (s *MachineFlowSession) createExpectedResource(
	ctx context.Context,
	spec ExpectedResourceSpec,
	definition expectedResourceDefinition,
	operations []LifecycleOperationResult,
) (ExpectedResourceResult, []LifecycleOperationResult, error) {
	var created map[string]any

	createOp, err := s.doJSON(
		ctx,
		"create-"+string(spec.Kind),
		http.MethodPost,
		"/"+string(spec.Kind),
		expectedResourceCollectionEvidencePath(definition),
		expectedResourceCreatePayload(spec, definition),
		[]int{http.StatusCreated},
		&created,
	)
	createOp.ResourceType = string(spec.Kind)
	operations = append(operations, createOp)

	if err == nil {
		return s.readAndVerifyExpectedResource(
			ctx,
			spec,
			definition,
			expectedResourceID(created),
			operations,
			ExpectedResourceCreated,
		)
	}

	if !isExpectedResourceConflict(err) {
		return ExpectedResourceResult{}, operations, err
	}

	// Another worker may have created the record. Re-list; never assume it is ours.
	createIndex := len(operations) - 1
	operations[createIndex].ExpectedTerminal = []string{"HTTP 201", "HTTP 409 conflict recovered"}
	operations[createIndex].Passed = true
	operations[createIndex].ActualTerminal = "HTTP 409; re-reading stable identity"
	operations[createIndex].Message = "Create conflicted; re-reading stable identity"

	resources, listOperations, listErr := s.listExpectedResources(ctx, spec, definition)
	operations = append(operations, listOperations...)
	if listErr != nil {
		return ExpectedResourceResult{}, operations, listErr
	}

	matches := findExpectedResource(resources, spec, definition)
	if len(matches) != 1 {
		conflictErr := fmt.Errorf(
			"create %s conflicted and stable identity resolved to %d records; expected exactly one",
			expectedResourceDisplayName(spec.Kind),
			len(matches),
		)
		return failLastExpectedResourceOperation(operations, conflictErr)
	}

	result, reconciledOperations, reconcileErr := s.reconcileExistingExpectedResource(
		ctx,
		spec,
		definition,
		matches[0],
		operations,
		ExpectedResourceRecovered,
		true,
	)

	if reconcileErr == nil {
		reconciledOperations[createIndex].ResourceID = result.ID
	}

	return result, reconciledOperations, reconcileErr
}

// reconcileExistingExpectedResource leaves a matching record unchanged or PATCHes
// only the fields that differ from spec.
func (s *MachineFlowSession) reconcileExistingExpectedResource(
	ctx context.Context,
	spec ExpectedResourceSpec,
	definition expectedResourceDefinition,
	existing map[string]any,
	operations []LifecycleOperationResult,
	unchangedAction ExpectedResourceAction,
	readWhenUnchanged bool,
) (ExpectedResourceResult, []LifecycleOperationResult, error) {
	id := expectedResourceID(existing)
	if id == "" {
		err := fmt.Errorf("%s stable identity returned an empty id", expectedResourceDisplayName(spec.Kind))
		return failLastExpectedResourceOperation(operations, err)
	}

	changes := expectedResourceChanges(existing, spec.Desired)
	// NICo does not return credentials. Add them only for an explicit rotation.
	if spec.RotateCredentials != nil {
		for field, value := range expectedResourceCredentialFields(*spec.RotateCredentials) {
			changes[field] = value
		}
	}

	if len(changes) == 0 {
		if readWhenUnchanged {
			return s.readAndVerifyExpectedResource(ctx, spec, definition, id, operations, unchangedAction)
		}

		if len(operations) > 0 {
			operations[len(operations)-1].ResourceType = string(spec.Kind)
			operations[len(operations)-1].ResourceID = id
			operations[len(operations)-1].ActualTerminal = "Exact existing resource unchanged"
			operations[len(operations)-1].Message = "No write required"
		}

		return ExpectedResourceResult{
			Kind:     spec.Kind,
			ID:       id,
			SiteID:   spec.SiteID,
			Action:   unchangedAction,
			Resource: redactedExpectedResource(existing),
		}, operations, nil
	}

	patchOp, err := s.doJSON(
		ctx,
		"patch-"+string(spec.Kind),
		http.MethodPatch,
		"/"+string(spec.Kind)+"/"+url.PathEscape(id),
		expectedResourceDetailEvidencePath(definition),
		changes,
		[]int{http.StatusOK},
		nil,
	)
	patchOp.ResourceType, patchOp.ResourceID = string(spec.Kind), id
	operations = append(operations, patchOp)
	if err != nil {
		return ExpectedResourceResult{}, operations, err
	}

	return s.readAndVerifyExpectedResource(ctx, spec, definition, id, operations, ExpectedResourcePatched)
}

// readAndVerifyExpectedResource reads a written record and checks its lookup and
// desired fields before returning it.
func (s *MachineFlowSession) readAndVerifyExpectedResource(
	ctx context.Context,
	spec ExpectedResourceSpec,
	definition expectedResourceDefinition,
	id string,
	operations []LifecycleOperationResult,
	action ExpectedResourceAction,
) (ExpectedResourceResult, []LifecycleOperationResult, error) {
	if id == "" {
		err := fmt.Errorf("%s write returned an empty id", expectedResourceDisplayName(spec.Kind))
		return failLastExpectedResourceOperation(operations, err)
	}

	var resource map[string]any
	getOp, err := s.doJSON(
		ctx,
		"observe-"+string(spec.Kind),
		http.MethodGet,
		"/"+string(spec.Kind)+"/"+url.PathEscape(id),
		expectedResourceDetailEvidencePath(definition),
		nil,
		[]int{http.StatusOK},
		&resource,
	)
	getOp.ResourceType, getOp.ResourceID = string(spec.Kind), id
	operations = append(operations, getOp)
	if err != nil {
		return ExpectedResourceResult{}, operations, err
	}

	if err := verifyExpectedResource(resource, spec, definition); err != nil {
		return failLastExpectedResourceOperation(operations, err)
	}

	operations[len(operations)-1].ActualTerminal = string(action) + " and verified"
	operations[len(operations)-1].Message = string(action) + " and verified"

	return ExpectedResourceResult{
		Kind:     spec.Kind,
		ID:       id,
		SiteID:   spec.SiteID,
		Action:   action,
		Resource: redactedExpectedResource(resource),
	}, operations, nil
}

// listExpectedResources reads all pages for spec's site.
func (s *MachineFlowSession) listExpectedResources(
	ctx context.Context,
	spec ExpectedResourceSpec,
	definition expectedResourceDefinition,
) ([]map[string]any, []LifecycleOperationResult, error) {
	resources := make([]map[string]any, 0, expectedResourcePageSize)
	operations := make([]LifecycleOperationResult, 0, 1)

	// A full page can hide a later match. Stop only after NICo returns a partial page.
	for pageNumber := 1; ; pageNumber++ {
		requestPath := "/" + string(spec.Kind) +
			"?siteId=" + url.QueryEscape(spec.SiteID) +
			"&pageNumber=" + fmt.Sprint(pageNumber) +
			"&pageSize=" + fmt.Sprint(expectedResourcePageSize)

		var page []map[string]any
		op, err := s.doJSON(
			ctx,
			"list-"+string(spec.Kind)+"s",
			http.MethodGet,
			requestPath,
			expectedResourceCollectionEvidencePath(definition),
			nil,
			[]int{http.StatusOK},
			&page,
		)
		op.ResourceType = string(spec.Kind)
		operations = append(operations, op)
		if err != nil {
			return nil, operations, err
		}

		resources = append(resources, page...)

		if len(page) < expectedResourcePageSize {
			return resources, operations, nil
		}
	}
}

// normalizeExpectedResourceSpec trims inputs, checks required fields, and
// returns the REST definition for spec's kind.
func normalizeExpectedResourceSpec(spec *ExpectedResourceSpec) (expectedResourceDefinition, error) {
	definition, ok := expectedResourceDefinitions[spec.Kind]
	if !ok {
		return expectedResourceDefinition{}, fmt.Errorf("unsupported Expected Resource kind %q", spec.Kind)
	}

	spec.SiteID = strings.TrimSpace(spec.SiteID)
	spec.ManagementMAC = strings.ToLower(strings.TrimSpace(spec.ManagementMAC))
	spec.RackID = strings.TrimSpace(spec.RackID)

	if spec.SiteID == "" {
		return expectedResourceDefinition{}, fmt.Errorf(
			"%s reconciliation requires a Site id",
			expectedResourceDisplayName(spec.Kind),
		)
	}
	if definition.lookupField == "bmcMacAddress" && spec.ManagementMAC == "" {
		return expectedResourceDefinition{}, fmt.Errorf(
			"%s reconciliation requires a management MAC",
			expectedResourceDisplayName(spec.Kind),
		)
	}
	if definition.lookupField == "rackId" && spec.RackID == "" {
		return expectedResourceDefinition{}, fmt.Errorf(
			"%s reconciliation requires an operator rack id",
			expectedResourceDisplayName(spec.Kind),
		)
	}
	if spec.Desired == nil {
		return expectedResourceDefinition{}, fmt.Errorf(
			"%s reconciliation requires desired returned fields",
			expectedResourceDisplayName(spec.Kind),
		)
	}

	normalized, err := normalizeExpectedResourceFields(spec.Desired)
	if err != nil {
		return expectedResourceDefinition{}, err
	}

	// These values either identify the record or are write-only. Neither belongs in Desired.
	reservedFields := append(
		[]string{"id", "siteId", definition.lookupField},
		expectedResourceCredentialFieldNames...,
	)
	for _, field := range reservedFields {
		if _, exists := normalized[field]; exists {
			return expectedResourceDefinition{}, fmt.Errorf(
				"%s desired fields must not include immutable or write-only field %q",
				expectedResourceDisplayName(spec.Kind),
				field,
			)
		}
	}

	for _, field := range definition.requiredDesiredFields {
		if !expectedResourceFieldIsPresent(normalized[field]) {
			return expectedResourceDefinition{}, fmt.Errorf(
				"%s reconciliation requires desired field %q",
				expectedResourceDisplayName(spec.Kind),
				field,
			)
		}
	}
	if spec.Kind == ExpectedSwitchResource && !expectedResourceFieldIsPresent(normalized["nvosInterfaces"]) && !expectedResourceFieldIsPresent(normalized["nvosMacAddresses"]) {
		return expectedResourceDefinition{}, fmt.Errorf("Expected Switch reconciliation requires nvosInterfaces or nvosMacAddresses")
	}

	for _, field := range []string{"chassisSerialNumber", "switchSerialNumber", "shelfSerialNumber"} {
		if value, exists := normalized[field]; exists {
			serial, ok := value.(string)
			if !ok || utf8.RuneCountInString(serial) > 32 {
				return expectedResourceDefinition{}, fmt.Errorf("%s must be a string of at most 32 characters", field)
			}
		}
	}
	if err := validateExpectedResourceCredentials(spec.Kind, spec.CreateCredentials); err != nil {
		return expectedResourceDefinition{}, err
	}
	if err := validateExpectedResourceCredentials(spec.Kind, spec.RotateCredentials); err != nil {
		return expectedResourceDefinition{}, err
	}
	if spec.RotateCredentials != nil && len(expectedResourceCredentialFields(*spec.RotateCredentials)) == 0 {
		return expectedResourceDefinition{}, fmt.Errorf(
			"%s credential rotation requires at least one credential value",
			expectedResourceDisplayName(spec.Kind),
		)
	}

	spec.Desired = normalized
	return definition, nil
}

// normalizeExpectedResourceFields copies desired fields through JSON so values
// have the same shapes that NICo returns.
func normalizeExpectedResourceFields(fields map[string]any) (map[string]any, error) {
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("encode Expected Resource desired fields: %w", err)
	}

	var normalized map[string]any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		return nil, fmt.Errorf("decode Expected Resource desired fields: %w", err)
	}
	return normalized, nil
}

// expectedResourceCreatePayload combines mutable fields with immutable lookup
// fields and credentials for a POST request.
func expectedResourceCreatePayload(spec ExpectedResourceSpec, definition expectedResourceDefinition) map[string]any {
	payload := cloneExpectedResourceFields(spec.Desired)
	payload["siteId"] = spec.SiteID
	if definition.lookupField == "bmcMacAddress" {
		payload[definition.lookupField] = spec.ManagementMAC
	} else {
		payload[definition.lookupField] = spec.RackID
	}

	if spec.CreateCredentials != nil {
		for field, value := range expectedResourceCredentialFields(*spec.CreateCredentials) {
			payload[field] = value
		}
	}
	return payload
}

// cloneExpectedResourceFields makes a shallow copy before a caller adds or
// removes fields.
func cloneExpectedResourceFields(fields map[string]any) map[string]any {
	clone := make(map[string]any, len(fields))
	for field, value := range fields {
		clone[field] = value
	}
	return clone
}

// redactedExpectedResource removes write-only credentials from returned evidence.
func redactedExpectedResource(resource map[string]any) map[string]any {
	redacted := cloneExpectedResourceFields(resource)

	for _, field := range expectedResourceCredentialFieldNames {
		delete(redacted, field)
	}
	return redacted
}

// findExpectedResource returns resources with spec's site and stable lookup.
func findExpectedResource(
	resources []map[string]any,
	spec ExpectedResourceSpec,
	definition expectedResourceDefinition,
) []map[string]any {
	matches := make([]map[string]any, 0, 1)
	for _, resource := range resources {
		if stringResourceField(resource, "siteId") != spec.SiteID {
			continue
		}
		if definition.lookupField == "bmcMacAddress" {
			if !strings.EqualFold(stringResourceField(resource, definition.lookupField), spec.ManagementMAC) {
				continue
			}
		} else if stringResourceField(resource, definition.lookupField) != spec.RackID {
			continue
		}

		matches = append(matches, resource)
	}
	return matches
}

// verifyExpectedResource confirms a read-back record kept its lookup and
// desired fields.
func verifyExpectedResource(
	resource map[string]any,
	spec ExpectedResourceSpec,
	definition expectedResourceDefinition,
) error {
	if expectedResourceID(resource) == "" {
		return fmt.Errorf("read %s returned an empty id", expectedResourceDisplayName(spec.Kind))
	}

	matches := findExpectedResource([]map[string]any{resource}, spec, definition)
	if len(matches) != 1 {
		return fmt.Errorf("read %s did not preserve its stable identity", expectedResourceDisplayName(spec.Kind))
	}

	changes := expectedResourceChanges(resource, spec.Desired)
	if len(changes) > 0 {
		// Sort names so the failure is stable across runs.
		fields := make([]string, 0, len(changes))
		for field := range changes {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		return fmt.Errorf(
			"read %s does not match desired fields: %s",
			expectedResourceDisplayName(spec.Kind),
			strings.Join(fields, ", "),
		)
	}
	return nil
}

// expectedResourceChanges returns only desired fields that differ from resource.
func expectedResourceChanges(resource, desired map[string]any) map[string]any {
	changes := make(map[string]any)
	for field, value := range desired {
		if field == "nvosInterfaces" && equivalentExpectedNVOSInterfaces(resource[field], value) {
			continue
		}
		if field == "nvosMacAddresses" && equivalentExpectedMACLists(resource[field], value) {
			continue
		}
		if !expectedResourceFieldMatches(resource[field], value) {
			changes[field] = value
		}
	}
	return changes
}

// expectedResourceFieldMatches compares one desired field with its read-back
// value. A desired object matches when every key it names matches, so keys
// NICo adds to a nested object, such as a newer HostLifecycleProfile setting,
// are not treated as drift.
func expectedResourceFieldMatches(actual, desired any) bool {
	desiredObject, ok := desired.(map[string]any)
	if !ok {
		return reflect.DeepEqual(actual, desired)
	}
	actualObject, ok := actual.(map[string]any)
	if !ok {
		return false
	}
	for key, value := range desiredObject {
		if !expectedResourceFieldMatches(actualObject[key], value) {
			return false
		}
	}
	return true
}

// expectedResourceID returns the trimmed NICo resource ID.
func expectedResourceID(resource map[string]any) string {
	return stringResourceField(resource, "id")
}

// stringResourceField returns one trimmed string field from a NICo response.
func stringResourceField(resource map[string]any, field string) string {
	value, ok := resource[field].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

// expectedResourceFieldIsPresent checks whether a required desired field has a
// value.
func expectedResourceFieldIsPresent(value any) bool {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) != ""
	case []any:
		return len(typed) > 0
	default:
		return value != nil
	}
}

// expectedResourceCredentialFieldNames lists the write-only credential keys.
var expectedResourceCredentialFieldNames = []string{
	"defaultBmcUsername",
	"defaultBmcPassword",
	"nvOsUsername",
	"nvOsPassword",
}

// expectedResourceCredentialFields returns the non-empty credential fields for
// a write.
func expectedResourceCredentialFields(credentials ExpectedResourceCredentials) map[string]any {
	fields := make(map[string]any, 4)

	for field, value := range map[string]string{
		"defaultBmcUsername": credentials.DefaultBMCUsername,
		"defaultBmcPassword": credentials.DefaultBMCPassword,
		"nvOsUsername":       credentials.NvOSUsername,
		"nvOsPassword":       credentials.NvOSPassword,
	} {
		if value != "" {
			fields[field] = value
		}
	}

	return fields
}

// validateExpectedResourceCredentials rejects credentials that the selected API
// does not accept.
func validateExpectedResourceCredentials(kind ExpectedResourceKind, credentials *ExpectedResourceCredentials) error {
	if credentials == nil {
		return nil
	}

	if kind != ExpectedSwitchResource && (credentials.NvOSUsername != "" || credentials.NvOSPassword != "") {
		return fmt.Errorf(
			"%s reconciliation accepts NvOS credentials only for Expected Switches",
			expectedResourceDisplayName(kind),
		)
	}

	if kind == ExpectedRackResource && len(expectedResourceCredentialFields(*credentials)) > 0 {
		return fmt.Errorf("expected Rack reconciliation does not accept credentials")
	}
	return nil
}

// isExpectedResourceConflict reports whether NICo rejected a create as a conflict.
func isExpectedResourceConflict(err error) bool {
	var apiErr *MachineFlowAPIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict
}

// failLastExpectedResourceOperation records err on the last operation before
// returning it.
func failLastExpectedResourceOperation(
	operations []LifecycleOperationResult,
	err error,
) (ExpectedResourceResult, []LifecycleOperationResult, error) {
	if len(operations) > 0 {
		operations[len(operations)-1].Passed = false
		operations[len(operations)-1].Message = err.Error()
	}

	return ExpectedResourceResult{}, operations, err
}

// expectedResourceCollectionEvidencePath is the redacted collection path stored
// in evidence.
func expectedResourceCollectionEvidencePath(definition expectedResourceDefinition) string {
	return definition.collectionRoute +
		"?siteId={siteId}&pageNumber={pageNumber}&pageSize=100"
}

// expectedResourceDetailEvidencePath is the redacted detail path stored in
// evidence.
func expectedResourceDetailEvidencePath(definition expectedResourceDefinition) string {
	return definition.detailRoute
}

// expectedResourceDisplayName returns the human-readable name used in errors.
func expectedResourceDisplayName(kind ExpectedResourceKind) string {
	switch kind {
	case ExpectedMachineResource:
		return "Expected Machine"
	case ExpectedRackResource:
		return "Expected Rack"
	case ExpectedSwitchResource:
		return "Expected Switch"
	case ExpectedPowerShelfResource:
		return "Expected Power Shelf"
	default:
		return "Expected Resource"
	}
}

// Core inventory may canonicalize MAC letter case after REST accepts a write.
// Preserve empty versus omitted and list ordering; compare valid MAC bytes.
func equivalentExpectedMACLists(a, b any) bool {
	if a == nil || b == nil {
		return reflect.DeepEqual(a, b)
	}
	decode := func(v any) ([]string, error) {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		var values []string
		err = json.Unmarshal(raw, &values)
		return values, err
	}
	x, err := decode(a)
	if err != nil {
		return false
	}
	y, err := decode(b)
	if err != nil || len(x) != len(y) {
		return false
	}
	for i, mac := range x {
		left, err := net.ParseMAC(mac)
		if err != nil {
			return false
		}
		right, err := net.ParseMAC(y[i])
		if err != nil || left.String() != right.String() {
			return false
		}
	}
	return true
}
