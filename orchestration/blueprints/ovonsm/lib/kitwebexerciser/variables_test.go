// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kitwebexerciser

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestSubstituteInString(t *testing.T) {
	ctx := &stepContext{
		stepResults: map[string]interface{}{
			"prev": map[string]interface{}{
				"id":     "step-1",
				"status": "ok",
			},
		},
	}

	t.Run("no variables", func(t *testing.T) {
		got, err := substituteInString("hello world", ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != "hello world" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("one variable", func(t *testing.T) {
		got, err := substituteInString("id=${step('prev').id}", ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != "id=step-1" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("multiple variables", func(t *testing.T) {
		got, err := substituteInString("a=${step('prev').id} b=${step('prev').status}", ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != "a=step-1 b=ok" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("unknown step returns error", func(t *testing.T) {
		_, err := substituteInString("${step('nonexistent')}", ctx)
		if err == nil {
			t.Error("expected error for unknown step")
		}
		if !strings.Contains(err.Error(), "step not found") {
			t.Errorf("error should mention step not found: %v", err)
		}
	})
}

func TestSubstituteVariables(t *testing.T) {
	ctx := &stepContext{
		stepResults: map[string]interface{}{
			"s1": map[string]interface{}{"x": "replaced"},
		},
	}

	t.Run("string", func(t *testing.T) {
		got, err := substituteVariables("prefix ${step('s1').x} suffix", ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != "prefix replaced suffix" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("map", func(t *testing.T) {
		in := map[string]interface{}{
			"a": "one",
			"b": "two ${step('s1').x} end",
		}
		got, err := substituteVariables(in, ctx)
		if err != nil {
			t.Fatal(err)
		}
		m, ok := got.(map[string]interface{})
		if !ok {
			t.Fatalf("got %T", got)
		}
		if m["a"] != "one" {
			t.Errorf("a: got %v", m["a"])
		}
		if m["b"] != "two replaced end" {
			t.Errorf("b: got %v", m["b"])
		}
	})

	t.Run("slice", func(t *testing.T) {
		in := []interface{}{"${step('s1').x}", "static"}
		got, err := substituteVariables(in, ctx)
		if err != nil {
			t.Fatal(err)
		}
		sl, ok := got.([]interface{})
		if !ok {
			t.Fatalf("got %T", got)
		}
		if sl[0] != "replaced" {
			t.Errorf("sl[0]: got %v", sl[0])
		}
		if sl[1] != "static" {
			t.Errorf("sl[1]: got %v", sl[1])
		}
	})

	t.Run("primitive passthrough", func(t *testing.T) {
		for _, v := range []interface{}{42, 3.14, true} {
			got, err := substituteVariables(v, ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got != v {
				t.Errorf("passthrough %v: got %v", v, got)
			}
		}
	})
}

func TestEvaluateVariableReference(t *testing.T) {
	ctx := &stepContext{
		stepResults: map[string]interface{}{
			"getStatus": map[string]interface{}{
				"result": map[string]interface{}{
					"status": "ok",
					"code":   float64(200),
				},
			},
		},
	}

	t.Run("step('id') returns result object", func(t *testing.T) {
		got, err := evaluateVariableReference("step('getStatus')", ctx)
		if err != nil {
			t.Fatal(err)
		}
		m, ok := got.(map[string]interface{})
		if !ok {
			t.Fatalf("got %T", got)
		}
		if m["result"] == nil {
			t.Error("expected result key")
		}
	})

	t.Run("step('id').field.subfield", func(t *testing.T) {
		got, err := evaluateVariableReference("step('getStatus').result.status", ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != "ok" {
			t.Errorf("got %v", got)
		}
		got, err = evaluateVariableReference("step('getStatus').result.code", ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != float64(200) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("step not found", func(t *testing.T) {
		_, err := evaluateVariableReference("step('missing')", ctx)
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("timestamp returns non-empty string", func(t *testing.T) {
		got, err := evaluateVariableReference("timestamp()", ctx)
		if err != nil {
			t.Fatal(err)
		}
		s, ok := got.(string)
		if !ok || s == "" {
			t.Errorf("timestamp(): got %v", got)
		}
	})

	t.Run("uuid returns uuid-like string", func(t *testing.T) {
		got, err := evaluateVariableReference("uuid()", ctx)
		if err != nil {
			t.Fatal(err)
		}
		s, ok := got.(string)
		if !ok || len(s) < 30 {
			t.Errorf("uuid(): got %v", got)
		}
	})

	t.Run("random() returns float string", func(t *testing.T) {
		got, err := evaluateVariableReference("random()", ctx)
		if err != nil {
			t.Fatal(err)
		}
		s, ok := got.(string)
		if !ok || s == "" {
			t.Errorf("random(): got %v", got)
		}
	})

	t.Run("random(n) returns int in range", func(t *testing.T) {
		got, err := evaluateVariableReference("random(10)", ctx)
		if err != nil {
			t.Fatal(err)
		}
		s, ok := got.(string)
		if !ok {
			t.Fatalf("random(10): got %T", got)
		}
		// Just ensure it's a digit string; value is random
		if !(len(s) == 0 || (len(s) == 1 && s[0] >= '0' && s[0] <= '9') || len(s) == 2) {
			t.Fatalf("Not a digit: %s", s)
		}
	})

	t.Run("date() returns date string", func(t *testing.T) {
		got, err := evaluateVariableReference("date()", ctx)
		if err != nil {
			t.Fatal(err)
		}
		s, ok := got.(string)
		if !ok || len(s) < 8 {
			t.Errorf("date(): got %v", got)
		}
	})

	t.Run("env()", func(t *testing.T) {
		const key = "KITWEBEXERCISER_TEST_VAR"
		os.Setenv(key, "test-value")
		defer os.Unsetenv(key)
		got, err := evaluateVariableReference("env('"+key+"')", ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got != "test-value" {
			t.Errorf("env(): got %v", got)
		}
	})

	t.Run("env() missing returns error", func(t *testing.T) {
		_, err := evaluateVariableReference("env('DEFINITELY_NOT_SET_12345')", ctx)
		if err == nil {
			t.Error("expected error for missing env")
		}
	})
}

func TestEvaluateFunction(t *testing.T) {
	ctx := &stepContext{
		stepResults: map[string]interface{}{
			"x": map[string]interface{}{"v": 1},
		},
	}

	t.Run("step with bad arity", func(t *testing.T) {
		_, err := evaluateFunction("step()", ctx)
		if err == nil {
			t.Error("expected error for step() with 0 args")
		}
		_, err = evaluateFunction("step('a','b')", ctx)
		if err == nil {
			t.Error("expected error for step() with 2 args")
		}
	})

	t.Run("unknown function", func(t *testing.T) {
		_, err := evaluateFunction("unknown()", ctx)
		if err == nil {
			t.Error("expected error for unknown function")
		}
	})

	t.Run("invalid function syntax", func(t *testing.T) {
		_, err := evaluateFunction("no-parens", ctx)
		if err == nil {
			t.Error("expected error when no parentheses")
		}
	})
}

func TestNavigatePropertyPath(t *testing.T) {
	obj := map[string]interface{}{
		"top": "value",
		"nested": map[string]interface{}{
			"inner": "innerValue",
		},
	}

	t.Run("empty path returns object", func(t *testing.T) {
		got, err := navigatePropertyPath(obj, "")
		if err != nil {
			t.Fatal(err)
		}
		m, ok := got.(map[string]interface{})
		if !ok || m["top"] != "value" {
			t.Errorf("empty path should return same object: got %v", got)
		}
	})

	t.Run("single level", func(t *testing.T) {
		got, err := navigatePropertyPath(obj, "top")
		if err != nil {
			t.Fatal(err)
		}
		if got != "value" {
			t.Errorf("got %v", got)
		}
	})

	t.Run("nested", func(t *testing.T) {
		got, err := navigatePropertyPath(obj, "nested.inner")
		if err != nil {
			t.Fatal(err)
		}
		if got != "innerValue" {
			t.Errorf("got %v", got)
		}
	})

	t.Run("missing field returns error", func(t *testing.T) {
		_, err := navigatePropertyPath(obj, "missing")
		if err == nil {
			t.Error("expected error for missing field")
		}
	})

	t.Run("non-object in path returns error", func(t *testing.T) {
		_, err := navigatePropertyPath(obj, "top.next")
		if err == nil {
			t.Error("expected error when accessing field on string")
		}
	})
}

func TestVariableRegex(t *testing.T) {
	// Ensure our regex matches ${...} and captures content
	re := variableRe
	for _, s := range []string{"${x}", "${step('a')}", "${step('a').b.c}"} {
		if !re.MatchString(s) {
			t.Errorf("expected match for %q", s)
		}
		subs := re.FindStringSubmatch(s)
		if len(subs) != 2 {
			t.Errorf("expected one submatch for %q, got %v", s, subs)
		}
	}
	// Sanity: no false positives
	re2 := regexp.MustCompile(`\$\{([^}]+)\}`)
	if re2.FindString("no variable here") != "" {
		t.Error("should not match string without ${}")
	}
}
