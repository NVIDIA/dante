// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kitwebexerciser

import (
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	// variableRe matches ${...} variable references
	variableRe = regexp.MustCompile(`\$\{([^}]+)\}`)

	// rng is a random number generator with a time-based seed
	rng = rand.New(rand.NewSource(time.Now().UnixNano()))
)

// substituteVariablesInStep processes all variables in a test step.
func substituteVariablesInStep(step TestStep, ctx *stepContext) (TestStep, error) {
	// Process payload for sendJson steps
	if step.Action == "sendJson" && step.Payload != nil {
		processed, err := substituteVariables(step.Payload, ctx)
		if err != nil {
			return step, err
		}
		if processedMap, ok := processed.(map[string]interface{}); ok {
			step.Payload = processedMap
		}
	}

	// Process rules for waitForJson steps
	for i := range step.Rules {
		if processedValue, err := substituteVariables(step.Rules[i].Value, ctx); err == nil {
			step.Rules[i].Value = processedValue
		}
	}

	// Process string fields
	if processed, err := substituteInString(step.Filepath, ctx); err == nil {
		step.Filepath = processed
	}
	if processed, err := substituteInString(step.OutputFile, ctx); err == nil {
		step.OutputFile = processed
	}
	if processed, err := substituteInString(step.Description, ctx); err == nil {
		step.Description = processed
	}

	return step, nil
}

// substituteVariables recursively substitutes variables in any data structure.
func substituteVariables(obj interface{}, ctx *stepContext) (interface{}, error) {
	switch v := obj.(type) {
	case string:
		return substituteInString(v, ctx)
	case map[string]interface{}:
		result := make(map[string]interface{})
		for key, value := range v {
			processed, err := substituteVariables(value, ctx)
			if err != nil {
				return nil, err
			}
			result[key] = processed
		}
		return result, nil
	case []interface{}:
		result := make([]interface{}, len(v))
		for i, item := range v {
			processed, err := substituteVariables(item, ctx)
			if err != nil {
				return nil, err
			}
			result[i] = processed
		}
		return result, nil
	default:
		// Primitive values pass through unchanged
		return obj, nil
	}
}

// substituteInString replaces ${...} patterns in a string with their values.
func substituteInString(s string, ctx *stepContext) (string, error) {
	var lastErr error

	result := variableRe.ReplaceAllStringFunc(s, func(match string) string {
		// Extract the content between ${ and }
		content := match[2 : len(match)-1]

		// Try to evaluate the variable reference
		value, err := evaluateVariableReference(content, ctx)
		if err != nil {
			lastErr = err
			return match // Return original on error
		}

		return fmt.Sprintf("%v", value)
	})

	if lastErr != nil {
		return s, lastErr
	}

	return result, nil
}

// evaluateVariableReference evaluates a variable reference and returns its value.
func evaluateVariableReference(ref string, ctx *stepContext) (interface{}, error) {
	// Check for function calls with property access: step('id').field.subfield
	if strings.Contains(ref, "(") && strings.Contains(ref, ")") && strings.Contains(ref, ".") {
		parts := strings.SplitN(ref, ".", 2)
		functionPart := parts[0]
		propertyPath := parts[1]

		// Evaluate the function to get the object
		obj, err := evaluateFunction(functionPart, ctx)
		if err != nil {
			return nil, err
		}

		// Navigate through the property path
		return navigatePropertyPath(obj, propertyPath)
	}

	// Check for simple function call
	if strings.Contains(ref, "(") && strings.Contains(ref, ")") {
		return evaluateFunction(ref, ctx)
	}

	// Legacy step ID reference (deprecated but supported)
	return navigatePropertyPath(ctx.stepResults, ref)
}

// evaluateFunction evaluates a function call and returns its result.
func evaluateFunction(functionCall string, ctx *stepContext) (interface{}, error) {
	// Parse function: functionName(arg1, arg2, ...)
	openParen := strings.Index(functionCall, "(")
	closeParen := strings.LastIndex(functionCall, ")")

	if openParen == -1 || closeParen == -1 {
		return nil, fmt.Errorf("invalid function call: %s", functionCall)
	}

	functionName := strings.TrimSpace(functionCall[:openParen])
	argsString := strings.TrimSpace(functionCall[openParen+1 : closeParen])

	// Parse arguments
	var args []string
	if argsString != "" {
		// Simple argument parsing (doesn't handle nested quotes)
		for _, arg := range strings.Split(argsString, ",") {
			arg = strings.TrimSpace(arg)
			// Remove quotes
			arg = strings.Trim(arg, `"'`)
			args = append(args, arg)
		}
	}

	// Evaluate the function
	switch functionName {
	case "step":
		if len(args) != 1 {
			return nil, fmt.Errorf("step() expects 1 argument, got %d", len(args))
		}
		stepID := args[0]
		result, exists := ctx.stepResults[stepID]
		if !exists {
			availableIDs := make([]string, 0, len(ctx.stepResults))
			for id := range ctx.stepResults {
				availableIDs = append(availableIDs, id)
			}
			return nil, fmt.Errorf("step not found: '%s'. Available step IDs: %s", stepID, strings.Join(availableIDs, ", "))
		}
		return result, nil

	case "timestamp":
		return time.Now().Format(time.RFC3339), nil

	case "timestampMs":
		return fmt.Sprintf("%d", time.Now().UnixMilli()), nil

	case "uuid":
		return uuid.New().String(), nil

	case "random":
		if len(args) == 0 {
			return fmt.Sprintf("%f", rng.Float64()), nil
		} else if len(args) == 1 {
			max, err := strconv.Atoi(args[0])
			if err != nil {
				return nil, fmt.Errorf("invalid argument for random(): %s", args[0])
			}
			return fmt.Sprintf("%d", rng.Intn(max)), nil
		} else if len(args) == 2 {
			min, err1 := strconv.Atoi(args[0])
			max, err2 := strconv.Atoi(args[1])
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("invalid arguments for random(): %s, %s", args[0], args[1])
			}
			return fmt.Sprintf("%d", rng.Intn(max-min+1)+min), nil
		}
		return nil, fmt.Errorf("random() expects 0, 1, or 2 arguments, got %d", len(args))

	case "date":
		if len(args) == 0 {
			return time.Now().Format("2006-01-02"), nil
		} else if len(args) == 1 {
			switch args[0] {
			case "iso":
				return time.Now().Format(time.RFC3339), nil
			case "date":
				return time.Now().Format("2006-01-02"), nil
			case "time":
				return time.Now().Format("15:04:05"), nil
			case "unix":
				return fmt.Sprintf("%d", time.Now().Unix()), nil
			default:
				return nil, fmt.Errorf("unknown date format: %s. Available: iso, date, time, unix", args[0])
			}
		}
		return nil, fmt.Errorf("date() expects 0 or 1 arguments, got %d", len(args))

	case "env":
		if len(args) != 1 {
			return nil, fmt.Errorf("env() expects 1 argument, got %d", len(args))
		}
		value := os.Getenv(args[0])
		if value == "" {
			return nil, fmt.Errorf("environment variable not found: %s", args[0])
		}
		return value, nil

	default:
		return nil, fmt.Errorf("unknown function: %s. Available: step, timestamp, timestampMs, uuid, random, date, env", functionName)
	}
}

// navigatePropertyPath navigates through a nested object structure using dot notation.
func navigatePropertyPath(obj interface{}, path string) (interface{}, error) {
	if path == "" {
		return obj, nil
	}

	parts := strings.Split(path, ".")
	current := obj

	for _, part := range parts {
		switch v := current.(type) {
		case map[string]interface{}:
			val, exists := v[part]
			if !exists {
				return nil, fmt.Errorf("field '%s' not found in object", part)
			}
			current = val
		default:
			return nil, fmt.Errorf("cannot access field '%s' on non-object type %T", part, current)
		}
	}

	return current, nil
}
