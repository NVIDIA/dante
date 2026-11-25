// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kitwebexerciser

import (
	"encoding/json"
	"fmt"
	"strings"
)

// validateResponse checks if a message matches all validation rules.
func validateResponse(data interface{}, rules []ValidationRule) bool {
	if len(rules) == 0 {
		return true // No rules means any message is valid
	}

	for _, rule := range rules {
		if !validateRule(data, rule) {
			return false
		}
	}

	return true
}

// validateRule checks if data satisfies a single validation rule.
func validateRule(data interface{}, rule ValidationRule) bool {
	fieldValue := getNestedValue(data, rule.Field)

	switch rule.Operator {
	case "equals":
		return equals(fieldValue, rule.Value)
	case "notNull":
		return fieldValue != nil
	case "isArray":
		_, ok := fieldValue.([]interface{})
		return ok
	case "greaterThan":
		return greaterThan(fieldValue, rule.Value)
	case "lessThan":
		return lessThan(fieldValue, rule.Value)
	default:
		// Unknown operator, treat as passing
		return true
	}
}

// getNestedValue retrieves a value from a nested object using dot notation.
// Example: "result.status" retrieves obj["result"]["status"]
func getNestedValue(obj interface{}, path string) interface{} {
	if path == "" {
		return obj
	}

	parts := strings.Split(path, ".")
	current := obj

	for _, part := range parts {
		// Try to access as map
		if m, ok := current.(map[string]interface{}); ok {
			val, exists := m[part]
			if !exists {
				return nil
			}
			current = val
		} else {
			// Path doesn't exist
			return nil
		}
	}

	return current
}

// equals compares two values for equality, handling different numeric types.
func equals(a, b interface{}) bool {
	if a == nil || b == nil {
		return a == b
	}

	// Direct comparison
	if a == b {
		return true
	}

	// Try numeric comparison for different numeric types
	aFloat, aOk := toFloat64(a)
	bFloat, bOk := toFloat64(b)
	if aOk && bOk {
		return aFloat == bFloat
	}

	// Try string comparison
	aStr := fmt.Sprintf("%v", a)
	bStr := fmt.Sprintf("%v", b)
	return aStr == bStr
}

// greaterThan checks if a is greater than b, handling numeric types.
func greaterThan(a, b interface{}) bool {
	aFloat, aOk := toFloat64(a)
	bFloat, bOk := toFloat64(b)

	if !aOk || !bOk {
		return false
	}

	return aFloat > bFloat
}

// lessThan checks if a is less than b, handling numeric types.
func lessThan(a, b interface{}) bool {
	aFloat, aOk := toFloat64(a)
	bFloat, bOk := toFloat64(b)

	if !aOk || !bOk {
		return false
	}

	return aFloat < bFloat
}

// toFloat64 converts various numeric types to float64.
func toFloat64(v interface{}) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, true
	case float32:
		return float64(val), true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	case int32:
		return float64(val), true
	case int16:
		return float64(val), true
	case int8:
		return float64(val), true
	case uint:
		return float64(val), true
	case uint64:
		return float64(val), true
	case uint32:
		return float64(val), true
	case uint16:
		return float64(val), true
	case uint8:
		return float64(val), true
	case json.Number:
		f, err := val.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
