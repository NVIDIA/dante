// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package config handles loading and parsing of Dante workflow configuration files.
// It supports YAML files, environment variables, and default values.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/tasks"

	"dario.cat/mergo"
	"github.com/kelseyhightower/envconfig"
)

type pointerTransformer struct{}

func (pointerTransformer) Transformer(typ reflect.Type) func(dst, src reflect.Value) error {
	if typ.Kind() != reflect.Pointer {
		return nil
	}

	return func(dst, src reflect.Value) error {
		if dst.IsNil() && !src.IsNil() {
			dst.Set(src)
		}
		return nil
	}
}

func LoadWorkflowConfig(path string) (tasks.WorkflowConfig, error) {
	yamlFile, err := os.ReadFile(path)
	if err != nil {
		return tasks.WorkflowConfig{}, fmt.Errorf("executeWorkflow failed to load config from %s with error %w", path, err)
	}
	config, err := LoadWorkflowConfigFromLiteral(string(yamlFile))
	if err != nil {
		return tasks.WorkflowConfig{}, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return tasks.WorkflowConfig{}, fmt.Errorf("failed to make workflow config path absolute: %w", err)
	}

	config, err = resolveRelativePaths(config, path)
	if err != nil {
		return config, err
	}

	// Store the workspace directory for later report path resolution
	config.Global.WorkspaceDir = filepath.Dir(path)

	return config, nil
}

// resolveRelativePaths resolves any relative paths in config, relative to configPath
func resolveRelativePaths(config tasks.WorkflowConfig, configPath string) (tasks.WorkflowConfig, error) {
	// Get the reflect.Value of the config struct
	v := reflect.ValueOf(&config).Elem()

	// Helper function to recursively process struct fields
	var processStruct func(v reflect.Value) error
	processStruct = func(v reflect.Value) error {
		switch v.Kind() {
		case reflect.Slice:
			// Handle slice types by processing each element
			for i := range v.Len() {
				if err := processStruct(v.Index(i)); err != nil {
					return err
				}
			}
			return nil
		case reflect.Struct:
			// Process struct fields as before
			t := v.Type()
			for i := range t.NumField() {
				field := t.Field(i)
				fieldValue := v.Field(i)

				// Check if field has path="true" tag
				if pathTag := field.Tag.Get("path"); pathTag == "true" {
					if fieldValue.Kind() == reflect.String && fieldValue.String() != "" {
						resolvedPath, err := resolvePathValue(filepath.Dir(configPath), fieldValue.String())
						if err != nil {
							return err
						}
						fieldValue.SetString(resolvedPath)
					}
				}

				// Recursively process nested structs
				if err := processStruct(fieldValue); err != nil {
					return err
				}
			}
		}
		return nil
	}

	// Process the entire config struct
	if err := processStruct(v); err != nil {
		return config, fmt.Errorf("failed to resolve relative paths: %w", err)
	}

	return config, nil
}

func resolvePathValue(baseDir, raw string) (string, error) {
	if raw == "" {
		return raw, nil
	}
	if filepath.IsAbs(raw) {
		return raw, nil
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("failed to resolve home directory for path %s: %w", raw, err)
		}
		if raw == "~" {
			return home, nil
		}
		return filepath.Join(home, raw[2:]), nil
	}
	return filepath.Join(baseDir, raw), nil
}

func LoadWorkflowConfigFromLiteral(literal string) (tasks.WorkflowConfig, error) {
	var config tasks.WorkflowConfig

	var yamlConfig tasks.WorkflowConfig
	err := utils.LoadYamlBytes(&yamlConfig, []byte(literal))
	if err != nil {
		return config, fmt.Errorf("failed to parse yaml: %w", err)
	}

	if err := normalizeBlueprintConfig(literal, &yamlConfig); err != nil {
		return config, err
	}

	var envConfig tasks.WorkflowConfig
	err = envconfig.Process("dante", &envConfig)
	if err != nil {
		return config, fmt.Errorf("failed to load dante env var config options: %w", err)
	}
	normalizeEnvConfiguredValues(reflect.ValueOf(&envConfig).Elem())

	err = mergo.Merge(&config, yamlConfig, mergo.WithTransformers(pointerTransformer{}))
	if err != nil {
		return config, fmt.Errorf("failed to accept workflow file config options: %w", err)
	}
	err = mergo.Merge(&config, envConfig, mergo.WithTransformers(pointerTransformer{}))
	if err != nil {
		return config, fmt.Errorf("failed to accept env config options: %w", err)
	}
	applyExplicitEnvOverrides(&config)
	config, err = applyEnvAliases(config)
	if err != nil {
		return config, fmt.Errorf("could not apply env alisases to workflow config: %w", err)
	}
	config, err = applyConfiguredDefaults(config)
	if err != nil {
		return config, fmt.Errorf("could not apply workflow defaults: %w", err)
	}
	// Initialize struct fields with default tags (including maps)
	err = initializeStructDefaults(&config)
	if err != nil {
		return config, fmt.Errorf("could not initialize struct defaults: %w", err)
	}

	var taskConfigLoader struct {
		Tasks map[string]tasks.TaskControlConfig `yaml:"tasks"`
	}
	err = utils.LoadYamlBytes(&taskConfigLoader, []byte(literal))
	if err != nil {
		return config, fmt.Errorf("failed to parse yaml: %w", err)
	}
	if taskConfigLoader.Tasks == nil {
		config.TasksControlConfig = map[string]tasks.TaskControlConfig{}
	} else {
		config.TasksControlConfig = taskConfigLoader.Tasks
	}

	return config, nil
}

func applyExplicitEnvOverrides(config *tasks.WorkflowConfig) {
	if v, ok := lookupNormalizedEnv("DANTE_GLOBAL_EXECUTIONMODE"); ok {
		config.Global.ExecutionMode = v
	}
	if v, ok := lookupNormalizedEnv("DANTE_GLOBAL_BLOCKONEXIT"); ok {
		config.Global.BlockOnExit = v
	}
	if v, ok := lookupNormalizedEnv("DANTE_TOFU_IACDIRECTORY"); ok {
		config.Tofu.IACDirectory = v
	}
}

func lookupNormalizedEnv(key string) (string, bool) {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return "", false
	}
	return normalizeAliasedEnvValue(v), true
}
