// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kitwebexerciser

import (
	"encoding/json"
	"testing"
)

func TestValidateResponse(t *testing.T) {
	data := map[string]interface{}{
		"result": map[string]interface{}{
			"status": "ok",
			"count":  float64(42),
		},
		"items": []interface{}{"a", "b"},
	}

	t.Run("no rules means valid", func(t *testing.T) {
		if !validateResponse(data, nil) {
			t.Error("expected true for nil rules")
		}
		if !validateResponse(data, []ValidationRule{}) {
			t.Error("expected true for empty rules")
		}
	})

	t.Run("all rules pass", func(t *testing.T) {
		rules := []ValidationRule{
			{Field: "result.status", Operator: "equals", Value: "ok"},
			{Field: "result", Operator: "notNull", Value: nil},
			{Field: "items", Operator: "isArray", Value: nil},
			{Field: "result.count", Operator: "greaterThan", Value: float64(10)},
			{Field: "result.count", Operator: "lessThan", Value: float64(100)},
		}
		if !validateResponse(data, rules) {
			t.Error("expected true when all rules pass")
		}
	})

	t.Run("one rule fails", func(t *testing.T) {
		rules := []ValidationRule{
			{Field: "result.status", Operator: "equals", Value: "ok"},
			{Field: "result.status", Operator: "equals", Value: "fail"},
		}
		if validateResponse(data, rules) {
			t.Error("expected false when second rule fails")
		}
	})
}

func TestValidateRule(t *testing.T) {
	data := map[string]interface{}{
		"status": "ok",
		"count":  float64(5),
		"nested": map[string]interface{}{
			"value": float64(10),
		},
		"arr": []interface{}{1, 2, 3},
	}

	t.Run("equals", func(t *testing.T) {
		if !validateRule(data, ValidationRule{Field: "status", Operator: "equals", Value: "ok"}) {
			t.Error("equals: expected true for matching string")
		}
		if validateRule(data, ValidationRule{Field: "status", Operator: "equals", Value: "bad"}) {
			t.Error("equals: expected false for non-matching string")
		}
		if !validateRule(data, ValidationRule{Field: "count", Operator: "equals", Value: 5}) {
			t.Error("equals: expected true for int 5 vs float64 5")
		}
		if validateRule(data, ValidationRule{Field: "missing", Operator: "equals", Value: "x"}) {
			t.Error("equals: expected false when field missing (nil)")
		}
	})

	t.Run("notNull", func(t *testing.T) {
		if !validateRule(data, ValidationRule{Field: "status", Operator: "notNull", Value: nil}) {
			t.Error("notNull: expected true for present field")
		}
		if validateRule(data, ValidationRule{Field: "missing", Operator: "notNull", Value: nil}) {
			t.Error("notNull: expected false for missing field")
		}
	})

	t.Run("isArray", func(t *testing.T) {
		if !validateRule(data, ValidationRule{Field: "arr", Operator: "isArray", Value: nil}) {
			t.Error("isArray: expected true for slice")
		}
		if validateRule(data, ValidationRule{Field: "status", Operator: "isArray", Value: nil}) {
			t.Error("isArray: expected false for string")
		}
		if validateRule(data, ValidationRule{Field: "missing", Operator: "isArray", Value: nil}) {
			t.Error("isArray: expected false for missing field")
		}
	})

	t.Run("greaterThan", func(t *testing.T) {
		if !validateRule(data, ValidationRule{Field: "count", Operator: "greaterThan", Value: float64(0)}) {
			t.Error("greaterThan: expected true for 5 > 0")
		}
		if validateRule(data, ValidationRule{Field: "count", Operator: "greaterThan", Value: float64(10)}) {
			t.Error("greaterThan: expected false for 5 > 10")
		}
		if validateRule(data, ValidationRule{Field: "status", Operator: "greaterThan", Value: float64(0)}) {
			t.Error("greaterThan: expected false for non-numeric field")
		}
	})

	t.Run("lessThan", func(t *testing.T) {
		if !validateRule(data, ValidationRule{Field: "count", Operator: "lessThan", Value: float64(10)}) {
			t.Error("lessThan: expected true for 5 < 10")
		}
		if validateRule(data, ValidationRule{Field: "count", Operator: "lessThan", Value: float64(0)}) {
			t.Error("lessThan: expected false for 5 < 0")
		}
	})

	t.Run("unknown operator passes", func(t *testing.T) {
		if !validateRule(data, ValidationRule{Field: "status", Operator: "unknownOp", Value: nil}) {
			t.Error("unknown operator is treated as pass")
		}
	})
}

func TestGetNestedValue(t *testing.T) {
	obj := map[string]interface{}{
		"a": "va",
		"b": map[string]interface{}{
			"c": "vc",
			"d": map[string]interface{}{
				"e": "ve",
			},
		},
	}

	t.Run("empty path returns object", func(t *testing.T) {
		got := getNestedValue(obj, "")
		if got == nil {
			t.Error("getNestedValue(\"\"): got nil")
		}
		// Same object: navigating from result should give same values
		if getNestedValue(got, "a") != "va" {
			t.Errorf("getNestedValue(\"\"): returned object should have a=va")
		}
	})

	t.Run("single level", func(t *testing.T) {
		got := getNestedValue(obj, "a")
		if got != "va" {
			t.Errorf("getNestedValue(\"a\"): got %v", got)
		}
	})

	t.Run("nested", func(t *testing.T) {
		got := getNestedValue(obj, "b.c")
		if got != "vc" {
			t.Errorf("getNestedValue(\"b.c\"): got %v", got)
		}
		got = getNestedValue(obj, "b.d.e")
		if got != "ve" {
			t.Errorf("getNestedValue(\"b.d.e\"): got %v", got)
		}
	})

	t.Run("missing key returns nil", func(t *testing.T) {
		got := getNestedValue(obj, "missing")
		if got != nil {
			t.Errorf("getNestedValue(\"missing\"): got %v", got)
		}
		got = getNestedValue(obj, "b.missing")
		if got != nil {
			t.Errorf("getNestedValue(\"b.missing\"): got %v", got)
		}
	})
}

func TestEquals(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		if !equals(nil, nil) {
			t.Error("nil == nil")
		}
		if equals(nil, "x") || equals("x", nil) {
			t.Error("nil != non-nil")
		}
	})
	t.Run("same value different numeric types", func(t *testing.T) {
		if !equals(float64(5), 5) {
			t.Error("float64(5) == 5")
		}
		if !equals(json.Number("42"), float64(42)) {
			t.Error("json.Number(42) == float64(42)")
		}
	})
	t.Run("string comparison", func(t *testing.T) {
		if !equals("hello", "hello") {
			t.Error("strings equal")
		}
		if equals("a", "b") {
			t.Error("strings not equal")
		}
	})
}

func TestGreaterThanLessThan(t *testing.T) {
	t.Run("greaterThan non-numeric", func(t *testing.T) {
		if greaterThan("x", float64(0)) {
			t.Error("greaterThan with non-numeric a should be false")
		}
		if greaterThan(float64(1), "y") {
			t.Error("greaterThan with non-numeric b should be false")
		}
	})
	t.Run("lessThan non-numeric", func(t *testing.T) {
		if lessThan("x", float64(0)) {
			t.Error("lessThan with non-numeric a should be false")
		}
	})
	t.Run("greaterThan int and float", func(t *testing.T) {
		if !greaterThan(10, float64(5)) {
			t.Error("10 > 5")
		}
	})
	t.Run("lessThan int and float", func(t *testing.T) {
		if !lessThan(3, float64(7)) {
			t.Error("3 < 7")
		}
	})
}

func TestToFloat64(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    interface{}
		want float64
		ok   bool
	}{
		{"float64", float64(3.14), 3.14, true},
		{"int", 42, 42, true},
		{"int64", int64(100), 100, true},
		{"json.Number", json.Number("99.5"), 99.5, true},
		{"string", "x", 0, false},
		{"nil", nil, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := toFloat64(tc.v)
			if ok != tc.ok || (tc.ok && got != tc.want) {
				t.Errorf("toFloat64(%v): got (%v, %v), want (%v, %v)", tc.v, got, ok, tc.want, tc.ok)
			}
		})
	}
}
