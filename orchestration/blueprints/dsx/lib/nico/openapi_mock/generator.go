// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package openapi_mock generates and embeds deterministic browser-side NICo
// OpenAPI mock fixtures.
package openapi_mock

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	fixtureSchemaVersion = 1
	maxSchemaDepth       = 64
)

var supportedMethods = []string{"get", "post", "put", "patch", "delete"}

// FixtureDocument is the generated browser asset consumed by the Swagger UI
// mock plugin. Fixtures are keyed by operationId, with method/path aliases for
// operations whose identifiers are missing or unavailable at runtime.
type FixtureDocument struct {
	SchemaVersion int                `json:"schemaVersion"`
	Source        FixtureSource      `json:"source"`
	Fixtures      map[string]Fixture `json:"fixtures"`
	ByMethodPath  map[string]string  `json:"byMethodPath"`
}

// FixtureSource identifies the canonical specification used for generation.
type FixtureSource struct {
	Path           string `json:"path"`
	SHA256         string `json:"sha256"`
	OperationCount int    `json:"operationCount"`
}

// Fixture is one complete Swagger-compatible mock response.
type Fixture struct {
	OperationID string            `json:"operationId,omitempty"`
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Status      int               `json:"status"`
	StatusText  string            `json:"statusText"`
	Headers     map[string]string `json:"headers"`
	ContentType string            `json:"contentType"`
	Body        any               `json:"body"`
}

// GenerateFixtures derives deterministic mock responses from an OpenAPI YAML
// document. Only local references are supported because the canonical NICo
// specification is self-contained.
func GenerateFixtures(specYAML []byte, sourcePath string) (FixtureDocument, error) {
	document := map[string]any{}
	if err := yaml.Unmarshal(specYAML, &document); err != nil {
		return FixtureDocument{}, fmt.Errorf("decode OpenAPI specification: %w", err)
	}
	paths, ok := asStringMap(document["paths"])
	if !ok {
		return FixtureDocument{}, fmt.Errorf("OpenAPI specification does not contain a paths object")
	}

	generator := schemaGenerator{document: document}
	result := FixtureDocument{
		SchemaVersion: fixtureSchemaVersion,
		Source: FixtureSource{
			Path:   sourcePath,
			SHA256: sha256Hex(specYAML),
		},
		Fixtures:     map[string]Fixture{},
		ByMethodPath: map[string]string{},
	}

	pathNames := sortedKeys(paths)
	for _, pathName := range pathNames {
		pathItem, ok := generator.resolveMap(paths[pathName], nil)
		if !ok {
			continue
		}
		for _, method := range supportedMethods {
			operation, ok := asStringMap(pathItem[method])
			if !ok {
				continue
			}
			operationID, _ := operation["operationId"].(string)
			operationID = strings.TrimSpace(operationID)
			fixtureKey := operationID
			methodPath := strings.ToUpper(method) + " " + pathName
			if fixtureKey == "" {
				fixtureKey = methodPath
			}
			if _, exists := result.Fixtures[fixtureKey]; exists {
				return FixtureDocument{}, fmt.Errorf("duplicate OpenAPI fixture key %q", fixtureKey)
			}

			fixture, err := generator.fixtureForOperation(operationID, strings.ToUpper(method), pathName, operation)
			if err != nil {
				return FixtureDocument{}, err
			}
			result.Fixtures[fixtureKey] = fixture
			result.ByMethodPath[methodPath] = fixtureKey
		}
	}
	result.Source.OperationCount = len(result.Fixtures)
	if result.Source.OperationCount == 0 {
		return FixtureDocument{}, fmt.Errorf("OpenAPI specification contains no supported operations")
	}
	return result, nil
}

// MarshalFixtures emits stable, reviewable JSON. encoding/json sorts map keys,
// so repeated generation from identical inputs is byte-for-byte deterministic.
func MarshalFixtures(document FixtureDocument) ([]byte, error) {
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode OpenAPI mock fixtures: %w", err)
	}
	return append(encoded, '\n'), nil
}

type schemaGenerator struct {
	document map[string]any
}

func (g schemaGenerator) fixtureForOperation(operationID, method, pathName string, operation map[string]any) (Fixture, error) {
	responses, ok := asStringMap(operation["responses"])
	if !ok || len(responses) == 0 {
		return Fixture{}, fmt.Errorf("OpenAPI operation %q has no documented responses", fixtureName(operationID, method, pathName))
	}
	statusKey, status, responseValue, err := g.selectResponse(responses)
	if err != nil {
		return Fixture{}, fmt.Errorf("select response for %s: %w", fixtureName(operationID, method, pathName), err)
	}
	response, ok := g.resolveMap(responseValue, nil)
	if !ok {
		return Fixture{}, fmt.Errorf("response %s for %s is not an object", statusKey, fixtureName(operationID, method, pathName))
	}

	contentType, body := g.responseBody(response, status)
	headers := g.responseHeaders(response)
	if contentType == "" {
		contentType = "application/json"
	}
	headers["Content-Type"] = contentType
	headers["X-DANTE-Mock"] = "true"
	statusText := http.StatusText(status)
	if statusText == "" {
		statusText = "Mock Response"
	}
	return Fixture{
		OperationID: operationID,
		Method:      method,
		Path:        pathName,
		Status:      status,
		StatusText:  statusText,
		Headers:     headers,
		ContentType: contentType,
		Body:        body,
	}, nil
}

func (g schemaGenerator) selectResponse(responses map[string]any) (string, int, any, error) {
	for _, preferred := range []string{"200", "201", "202", "204"} {
		if response, ok := responses[preferred]; ok {
			status, _ := strconv.Atoi(preferred)
			return preferred, status, response, nil
		}
	}

	type candidate struct {
		key    string
		status int
		value  any
	}
	candidates := make([]candidate, 0)
	for key, response := range responses {
		status, err := strconv.Atoi(key)
		if err == nil && status >= 200 && status < 300 {
			candidates = append(candidates, candidate{key: key, status: status, value: response})
		}
	}
	if len(candidates) > 0 {
		sort.Slice(candidates, func(i, j int) bool { return candidates[i].status < candidates[j].status })
		selected := candidates[0]
		return selected.key, selected.status, selected.value, nil
	}
	for _, wildcard := range []string{"2XX", "2xx"} {
		if response, ok := responses[wildcard]; ok {
			return wildcard, http.StatusOK, response, nil
		}
	}
	if response, ok := responses["default"]; ok {
		return "default", http.StatusOK, response, nil
	}

	keys := sortedKeys(responses)
	for _, key := range keys {
		status, err := strconv.Atoi(key)
		if err == nil {
			return key, status, responses[key], nil
		}
	}
	return "", 0, nil, fmt.Errorf("no usable response status")
}

func (g schemaGenerator) responseBody(response map[string]any, status int) (string, any) {
	if status == http.StatusNoContent {
		return "application/json", nil
	}
	content, ok := asStringMap(response["content"])
	if !ok || len(content) == 0 {
		return "application/json", map[string]any{}
	}
	contentType := selectContentType(content)
	media, ok := g.resolveMap(content[contentType], nil)
	if !ok {
		return contentType, map[string]any{}
	}
	if example, ok := g.explicitExample(media); ok {
		return contentType, normalizeJSONExample(example)
	}
	if schema, ok := asStringMap(media["schema"]); ok {
		return contentType, g.generateSchema(schema, nil, 0)
	}
	return contentType, map[string]any{}
}

func (g schemaGenerator) responseHeaders(response map[string]any) map[string]string {
	result := map[string]string{}
	headers, ok := asStringMap(response["headers"])
	if !ok {
		return result
	}
	for _, name := range sortedKeys(headers) {
		header, ok := g.resolveMap(headers[name], nil)
		if !ok {
			continue
		}
		var value any
		if example, exists := header["example"]; exists {
			value = example
		} else if schema, exists := asStringMap(header["schema"]); exists {
			value = g.generateSchema(schema, nil, 0)
		}
		if value != nil {
			result[name] = stringifyHeader(value)
		}
	}
	return result
}

func (g schemaGenerator) explicitExample(media map[string]any) (any, bool) {
	if example, ok := media["example"]; ok {
		return example, true
	}
	examples, ok := asStringMap(media["examples"])
	if !ok || len(examples) == 0 {
		return nil, false
	}
	for _, name := range sortedKeys(examples) {
		example := examples[name]
		if resolved, ok := g.resolveMap(example, nil); ok {
			if value, exists := resolved["value"]; exists {
				return value, true
			}
			if _, external := resolved["externalValue"]; external {
				continue
			}
			return resolved, true
		}
		return example, true
	}
	return nil, false
}

func (g schemaGenerator) generateSchema(schema map[string]any, seenRefs map[string]bool, depth int) any {
	if depth > maxSchemaDepth {
		return nil
	}
	if seenRefs == nil {
		seenRefs = map[string]bool{}
	}
	if ref, _ := schema["$ref"].(string); ref != "" {
		if seenRefs[ref] {
			return nil
		}
		resolved, ok := g.resolveLocalRef(ref)
		if !ok {
			return nil
		}
		nextSeen := copySeenRefs(seenRefs)
		nextSeen[ref] = true
		if resolvedMap, ok := asStringMap(resolved); ok {
			return g.generateSchema(resolvedMap, nextSeen, depth+1)
		}
		return nil
	}
	if value, ok := schema["example"]; ok {
		return normalizeJSONExample(value)
	}
	if examples, ok := asSlice(schema["examples"]); ok && len(examples) > 0 {
		return normalizeJSONExample(examples[0])
	}
	if value, ok := schema["default"]; ok {
		return normalizeJSONExample(value)
	}
	if value, ok := schema["const"]; ok {
		return normalizeJSONExample(value)
	}
	if values, ok := asSlice(schema["enum"]); ok && len(values) > 0 {
		for _, value := range values {
			if value != nil {
				return normalizeJSONExample(value)
			}
		}
		return nil
	}

	if allOf, ok := asSlice(schema["allOf"]); ok {
		merged := map[string]any{}
		for _, part := range allOf {
			partMap, ok := asStringMap(part)
			if !ok {
				continue
			}
			mergeGenerated(merged, g.generateSchema(partMap, copySeenRefs(seenRefs), depth+1))
		}
		sibling := copyMapWithout(schema, "allOf")
		mergeGenerated(merged, g.generateSchemaWithoutComposition(sibling, seenRefs, depth+1))
		if len(merged) > 0 {
			return merged
		}
	}
	for _, keyword := range []string{"oneOf", "anyOf"} {
		if variants, ok := asSlice(schema[keyword]); ok && len(variants) > 0 {
			if variant, ok := asStringMap(variants[0]); ok {
				return g.generateSchema(variant, copySeenRefs(seenRefs), depth+1)
			}
		}
	}
	return g.generateSchemaWithoutComposition(schema, seenRefs, depth)
}

func (g schemaGenerator) generateSchemaWithoutComposition(schema map[string]any, seenRefs map[string]bool, depth int) any {
	typeName := schemaType(schema)
	switch typeName {
	case "object":
		result := map[string]any{}
		if properties, ok := asStringMap(schema["properties"]); ok {
			for _, name := range sortedKeys(properties) {
				property, ok := asStringMap(properties[name])
				if !ok {
					continue
				}
				result[name] = g.generateSchema(property, copySeenRefs(seenRefs), depth+1)
			}
		}
		if len(result) == 0 {
			if additional, ok := asStringMap(schema["additionalProperties"]); ok {
				result["key"] = g.generateSchema(additional, copySeenRefs(seenRefs), depth+1)
			}
		}
		return result
	case "array":
		items, ok := asStringMap(schema["items"])
		if !ok {
			return []any{}
		}
		return []any{g.generateSchema(items, copySeenRefs(seenRefs), depth+1)}
	case "integer":
		return 1
	case "number":
		return 1.0
	case "boolean":
		return true
	case "null":
		return nil
	default:
		return primitiveString(schema)
	}
}

func (g schemaGenerator) resolveMap(value any, seenRefs map[string]bool) (map[string]any, bool) {
	object, ok := asStringMap(value)
	if !ok {
		return nil, false
	}
	ref, _ := object["$ref"].(string)
	if ref == "" {
		return object, true
	}
	if seenRefs == nil {
		seenRefs = map[string]bool{}
	}
	if seenRefs[ref] {
		return nil, false
	}
	seenRefs = copySeenRefs(seenRefs)
	seenRefs[ref] = true
	resolved, ok := g.resolveLocalRef(ref)
	if !ok {
		return nil, false
	}
	return g.resolveMap(resolved, seenRefs)
}

func (g schemaGenerator) resolveLocalRef(ref string) (any, bool) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	var current any = g.document
	for _, encodedToken := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		token := strings.ReplaceAll(strings.ReplaceAll(encodedToken, "~1", "/"), "~0", "~")
		object, ok := asStringMap(current)
		if !ok {
			return nil, false
		}
		current, ok = object[token]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func schemaType(schema map[string]any) string {
	if raw, ok := schema["type"].(string); ok && raw != "" {
		return raw
	}
	if types, ok := asSlice(schema["type"]); ok {
		for _, value := range types {
			if typeName, ok := value.(string); ok && typeName != "null" {
				return typeName
			}
		}
		return "null"
	}
	if _, ok := schema["properties"]; ok {
		return "object"
	}
	if _, ok := schema["additionalProperties"]; ok {
		return "object"
	}
	if _, ok := schema["items"]; ok {
		return "array"
	}
	return "string"
}

func primitiveString(schema map[string]any) string {
	format, _ := schema["format"].(string)
	switch format {
	case "uuid":
		return "00000000-0000-4000-8000-000000000001"
	case "date-time":
		return "2026-01-01T00:00:00Z"
	case "date":
		return "2026-01-01"
	case "time":
		return "00:00:00Z"
	case "email":
		return "mock@example.com"
	case "uri", "url", "uri-reference":
		return "https://example.invalid/mock"
	case "hostname":
		return "mock.example.invalid"
	case "ipv4":
		return "192.0.2.10"
	case "ipv6":
		return "2001:db8::10"
	case "byte":
		return "bW9jaw=="
	case "binary":
		return "mock-binary"
	case "password":
		return "mock-secret"
	default:
		return "mock-value"
	}
}

func selectContentType(content map[string]any) string {
	if _, ok := content["application/json"]; ok {
		return "application/json"
	}
	keys := sortedKeys(content)
	for _, key := range keys {
		if strings.Contains(strings.ToLower(key), "+json") {
			return key
		}
	}
	return keys[0]
}

func normalizeJSONExample(value any) any {
	text, ok := value.(string)
	if !ok {
		return value
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || (!strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[")) {
		return value
	}
	var decoded any
	if json.Unmarshal([]byte(trimmed), &decoded) == nil {
		return decoded
	}
	return value
}

func stringifyHeader(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

func mergeGenerated(target map[string]any, value any) {
	object, ok := value.(map[string]any)
	if !ok {
		return
	}
	for key, child := range object {
		if existing, ok := target[key].(map[string]any); ok {
			if childObject, ok := child.(map[string]any); ok {
				mergeGenerated(existing, childObject)
				continue
			}
		}
		target[key] = child
	}
}

func asStringMap(value any) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	return object, ok
}

func asSlice(value any) ([]any, bool) {
	values, ok := value.([]any)
	return values, ok
}

func sortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func copySeenRefs(source map[string]bool) map[string]bool {
	result := make(map[string]bool, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func copyMapWithout(source map[string]any, excluded string) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		if key != excluded {
			result[key] = value
		}
	}
	return result
}

func fixtureName(operationID, method, pathName string) string {
	if operationID != "" {
		return operationID
	}
	return method + " " + pathName
}

func sha256Hex(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}
