// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"reflect"
	"strconv"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

func applyConfiguredDefaults(c tasks.WorkflowConfig) (tasks.WorkflowConfig, error) {
	defaults := c.Global.Defaults
	tasks := make([]string, 0)
	sVal := reflect.ValueOf(&c.Tasks)

	// First, get all the tasks by name
	t := sVal.Elem().Type()
	for i := range t.NumField() {
		field := t.Field(i)
		tasks = append(tasks, field.Name)
	}

	keys := getKeys(defaults)
	for _, path := range keys {
		var err error
		srcVal, err := getSrcValue(defaults, path)
		if err != nil {
			return c, fmt.Errorf("could not load src value for %v: %w", path, err)
		}
		// Set this value in every task, if it exists
		for _, task := range tasks {
			s := sVal.Elem().FieldByName(task)
			setValue(s, srcVal, path)
		}
	}

	return c, nil
}

// initializeStructDefaults recursively initializes nil map fields in the provided struct
// to empty maps, ensuring safe access without panics.

func initializeStructDefaults(config interface{}) error {
	return processStructDefaults(reflect.ValueOf(config))
}

// Initialize nil maps to prevent panics

func processStructDefaults(v reflect.Value) error {
	// Handle pointers
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}

	if v.Kind() != reflect.Struct {
		return nil
	}

	// Some configuration types must defer pointer initialization until YAML and
	// environment values have merged so that unset remains distinguishable.
	if v.CanAddr() {
		if initializer, ok := v.Addr().Interface().(interface{ InitializeDefaults() }); ok {
			initializer.InitializeDefaults()
		}
	}

	t := v.Type()
	for i := range t.NumField() {
		field := t.Field(i)
		fieldValue := v.Field(i)

		// Skip unexported fields
		if !fieldValue.CanSet() {
			continue
		}

		switch fieldValue.Kind() {
		case reflect.Map:
			if fieldValue.IsNil() {
				// Initialize the map regardless of the default value
				mapType := fieldValue.Type()
				newMap := reflect.MakeMap(mapType)
				fieldValue.Set(newMap)
				log.Debug(fmt.Sprintf("Initialized map field %s", field.Name))
			}
		case reflect.Slice:
			if fieldValue.IsNil() {
				newSlice := reflect.MakeSlice(fieldValue.Type(), 0, 0)
				fieldValue.Set(newSlice)
				log.Debug(fmt.Sprintf("Initialized slice field %s", field.Name))
			}
		case reflect.Bool:
			// No initialization required; zero-value is safe
		case reflect.String,
			reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
			reflect.Float32, reflect.Float64,
			reflect.Interface,
			reflect.Pointer:
			// No initialization required; zero-value or nil pointers/interfaces are acceptable
		case reflect.Struct:
			// Recursively process nested structs
			if err := processStructDefaults(fieldValue); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported field kind %s for field %s in config initialization", fieldValue.Kind(), field.Name)
		}
	}

	return nil
}

func getKeys(i map[string]any) (keys [][]string) {
	// Make a unique set of keys
	// That are in our configured defaults
	// Then, we can do a little DFS to grab all the unique paths to navigate the config struct
	keys = [][]string{}
	type dfsNode struct {
		key     []string
		remTree map[string]any
	}
	queue := []dfsNode{
		{
			key:     []string{},
			remTree: i,
		},
	}
	for len(queue) > 0 {
		item := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for k, v := range item.remTree {
			newKey := append(item.key, k)
			switch vt := v.(type) {
			case map[string]any:
				queue = append(queue, dfsNode{
					key:     newKey,
					remTree: vt,
				})
			default:
				keys = append(keys, newKey)
			}
		}
	}
	return keys
}

func getSrcValue(m map[string]any, path []string) (reflect.Value, error) {
	r := reflect.ValueOf(-1)
	for _, p := range path[:len(path)-1] {
		mi, ok := m[p]
		if !ok {
			return r, fmt.Errorf("failed to find key %v", path)
		}
		m, ok = mi.(map[string]any)
		if !ok {
			return r, fmt.Errorf("failed to find key %v", path)
		}
	}
	v := reflect.ValueOf(m[path[len(path)-1]])
	return v, nil
}

func setValue(r reflect.Value, newVal reflect.Value, path []string) {
	t := r.Type()
	var lastField reflect.StructField // Store the last field info for tag access

	for _, p := range path {
		fs := t.NumField()
		found := false
		for i := range fs {
			f := t.Field(i)
			key := f.Tag.Get("yaml")
			if key == p {
				lastField = f // Save the field info
				if r.Kind() == reflect.Pointer {
					r = r.Elem().Field(i)
				} else {
					r = r.Field(i)
				}
				t = r.Type()
				found = true
				break
			}
		}
		if !found {
			// This path doesn't exist in this task, skip
			return
		}
	}

	// Only update if the value isn't explicitly set
	if !isExplicitlySet(lastField, r) {
		// We have different set rules for different types!
		switch {
		// If we found a slice - we need to case it to the type of the dst list.
		case newVal.Kind() == reflect.Slice:
			r.Set(reflect.MakeSlice(r.Type(), newVal.Len(), newVal.Len()))
			for i := 0; i < newVal.Len(); i++ {
				target := r.Type().Elem()
				elem := newVal.Index(i)
				if !elem.Elem().Type().AssignableTo(target) {
					log.Info(fmt.Sprintf("Type not assignable: %s cannot be assigned to %s", elem.Type(), target))
					continue
				}
				r.Index(i).Set(elem.Elem())
			}
		default:
			r.Set(newVal)
		}
	}
}

func isExplicitlySet(lastField reflect.StructField, r reflect.Value) bool {
	// Check if the field has an explicit value set (not just a default tag value)
	switch r.Kind() {
	case reflect.String:
		// For string fields, check if the current value matches the default tag
		if defaultVal, ok := lastField.Tag.Lookup("default"); ok {
			return r.String() != defaultVal
		} else {
			return !r.IsZero()
		}
	case reflect.Int:
		def, ok := lastField.Tag.Lookup("default")
		if !ok {
			return !r.IsZero()
		}
		defaultVal, err := strconv.Atoi(def)
		if err != nil {
			log.Fatal(err, "DEV ERROR - default value not a valid int on int field.")
		}
		return int(r.Int()) == defaultVal
	case reflect.Struct:
		// Structs are always explicitly set - they cannot be affected by defaults or aliases
		return true
	default:
		log.Warn("No special handling for this type, using IsZero() check", "kind", r.Kind())
		fallthrough
	case reflect.Bool, reflect.Pointer, reflect.Slice, reflect.Map:
		// enumerate all options that we WANT using the default behavior here to avoid warnings
		return !r.IsZero()
	}
}
