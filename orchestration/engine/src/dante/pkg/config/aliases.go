// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

func applyEnvAliases(config tasks.WorkflowConfig) (tasks.WorkflowConfig, error) {
	queue := []reflect.Value{reflect.ValueOf(&config).Elem()}
	for len(queue) > 0 {
		item := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		fs := item.Type().NumField()
		for i := 0; i < fs; i++ {
			fi := item.Field(i)
			ft := item.Type().Field(i)
			switch fi.Kind() {
			case reflect.Struct:
				queue = append(queue, fi)
			default:
				tag := ft.Tag.Get("envalias")
				if tag == "" {
					continue
				}
				if isExplicitlySet(ft, fi) {
					log.Debug(fmt.Sprintf("Alias %s set explicitly, skipping...", tag))
					continue
				}

				aliases := strings.Split(tag, ",")
				for _, alias := range aliases {
					log.Debug(fmt.Sprintf("Loading value for alias %s...", alias))
					found := loadAlias(alias, fi)
					if found {
						log.Debug(fmt.Sprintf("Loaded value from alias %s.", alias))
						break
					}
				}
			}
		}
	}
	return config, nil
}

func loadAlias(key string, fi reflect.Value) bool {
	v := os.Getenv(key)
	if v == "" {
		return false
	}
	switch fi.Kind() {
	case reflect.String:
		fi.Set(reflect.ValueOf(normalizeAliasedEnvValue(v)))
	default:
		panic("Tried to set alias on non-string type - dev error. Write a handler here.")
	}
	return true
}

func normalizeAliasedEnvValue(v string) string {
	if len(v) >= 2 && strings.HasPrefix(v, "\"") && strings.HasSuffix(v, "\"") {
		return strings.TrimPrefix(strings.TrimSuffix(v, "\""), "\"")
	}
	return v
}

// Some env-file loaders preserve surrounding double quotes in string values.
// Normalize env-sourced config so quoted secrets work the same as unquoted ones.
func normalizeEnvConfiguredValues(v reflect.Value) {
	if !v.IsValid() {
		return
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		normalizeEnvConfiguredValues(v.Elem())
		return
	}
	if v.Kind() != reflect.Struct {
		return
	}

	for i := 0; i < v.NumField(); i++ {
		fi := v.Field(i)
		ft := v.Type().Field(i)

		switch fi.Kind() {
		case reflect.Struct, reflect.Pointer:
			normalizeEnvConfiguredValues(fi)
		case reflect.String:
			if ft.Tag.Get("envconfig") == "" || fi.String() == "" {
				continue
			}
			fi.SetString(normalizeAliasedEnvValue(fi.String()))
		}
	}
}
