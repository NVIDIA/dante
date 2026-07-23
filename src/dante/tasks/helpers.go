// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"fmt"
	"log"
	"os"
	"reflect"
	"strings"

	"github.com/creasty/defaults"
	"gopkg.in/yaml.v3"
)

type dfsNode struct {
	comp   reflect.Value
	path   []string
	envVar string
}

type ExampleSnippet struct {
	YAML     string
	EnvVars  []string
	HelpText string
}

// GenerateExampleSnippet builds the YAML and environment examples shown with config validation errors.
func (c *WorkflowConfig) GenerateExampleSnippet(fieldPointer interface{}, value interface{}) (snip ExampleSnippet, err error) {
	v := reflect.ValueOf(fieldPointer)
	if v.Kind() != reflect.Pointer {
		return snip, fmt.Errorf("value passed must be of type pointer")
	}
	p := v.Pointer()

	queue := []dfsNode{
		{
			comp:   reflect.ValueOf(c).Elem(),
			path:   []string{},
			envVar: "DANTE",
		},
	}

	var path []string
	var envVars []string
	var helpText string

	for len(queue) > 0 {
		item := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		fs := item.comp.Type().NumField()
		for i := 0; i < fs; i++ {
			fi := item.comp.Field(i)
			ft := item.comp.Type().Field(i)

			// Calculate new yaml tag key
			yamlName := ft.Tag.Get("yaml")
			if yamlName == "" {
				yamlName = ft.Name
			}
			newPath := append(item.path, yamlName)

			// Calculate next part of the env var key
			envAdd := ft.Tag.Get("envconfig")
			if envAdd == "" {
				envAdd = ft.Name
			}
			newEnvVar := fmt.Sprintf("%s_%s", item.envVar, strings.ToUpper(envAdd))

			// If not terminal, recurse on structs.
			switch fi.Kind() {
			case reflect.Struct:
				queue = append(queue, dfsNode{
					comp:   item.comp.Field(i),
					path:   newPath,
					envVar: newEnvVar,
				})
				continue
			default:
			}

			// Check to see if this is our target field
			addr := fi.Addr().Pointer()
			if addr == p {
				path = newPath
				envVars = append([]string{newEnvVar}, stripEmpty(strings.Split(ft.Tag.Get("envalias"), ","))...)
				helpText = ft.Tag.Get("helptext")
				goto Proceed
			}
		}
	}

Proceed:
	if path == nil {
		return snip, fmt.Errorf("first argument must be a pointer to a field in the WorkflowConfig that hosts this method")
	}
	// Env-only fields are tagged yaml:"-"; show their env vars without
	// generating an invalid YAML key named "-".
	if len(path) > 0 && path[len(path)-1] == "-" {
		return ExampleSnippet{
			YAML:     "",
			EnvVars:  envVars,
			HelpText: string(helpText),
		}, nil
	}

	// Turn the path list into a yaml string
	out := make(map[string]interface{})
	node := out
	for _, p := range path[:len(path)-1] {
		n := map[string]interface{}{}
		node[p] = n
		node = n
	}
	node[path[len(path)-1]] = value

	bs, err := yaml.Marshal(out)
	if err != nil {
		return snip, err
	}

	return ExampleSnippet{
		YAML:     string(bs),
		EnvVars:  envVars,
		HelpText: string(helpText),
	}, nil
}

func stripEmpty(ss []string) []string {
	out := make([]string, 0)
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (c WorkflowConfig) GetKubeConfig(r WorkflowResults) string {
	if r.GetKubeConfig != nil && r.GetKubeConfig.KubeConfig != "" {
		return r.GetKubeConfig.KubeConfig
	}
	if c.K8s.KubeConfigPath != "" {
		return c.K8s.KubeConfigPath
	}
	// Fallback for non-consecutive reruns: reuse persisted kubeconfig produced by get-kube-config or deploy-k8s.
	if c.Tasks.GetKubeConfig.OutputKubeConfigPath != "" {
		if _, err := os.Stat(c.Tasks.GetKubeConfig.OutputKubeConfigPath); err == nil {
			return c.Tasks.GetKubeConfig.OutputKubeConfigPath
		}
	}
	if c.Tasks.DeployK8s.OutputKubeConfigPath != "" {
		if _, err := os.Stat(c.Tasks.DeployK8s.OutputKubeConfigPath); err == nil {
			return c.Tasks.DeployK8s.OutputKubeConfigPath
		}
	}
	return c.K8s.KubeConfigPath
}

var DefaultTaskControlConfig TaskControlConfig

func init() {
	err := defaults.Set(&DefaultTaskControlConfig)
	if err != nil {
		log.Fatal(err)
	}
}

func (c WorkflowConfig) GetTaskControlConfig(taskName string) (config TaskControlConfig) {
	config, ok := c.TasksControlConfig[taskName]
	if !ok {
		return DefaultTaskControlConfig
	}
	defaults.Set(&config)
	return config
}

func (c WorkflowConfig) WithTaskInvocationConfig(invocation TaskInvocation) (WorkflowConfig, error) {
	if len(invocation.Config) == 0 {
		return c, nil
	}

	taskConfigs := reflect.ValueOf(&c.Tasks).Elem()
	field, ok := taskConfigField(taskConfigs, invocation.Name)
	if !ok {
		return c, fmt.Errorf("task config not understood: %s", invocation.Name)
	}

	fieldCopy := cloneConfigValue(field)
	raw, err := yaml.Marshal(invocation.Config)
	if err != nil {
		return c, fmt.Errorf("failed to marshal config override for task %s: %w", invocation.Name, err)
	}
	if err := yaml.Unmarshal(raw, fieldCopy.Addr().Interface()); err != nil {
		return c, fmt.Errorf("failed to apply config override for task %s: %w", invocation.Name, err)
	}
	field.Set(fieldCopy)
	return c, nil
}

func taskConfigField(taskConfigs reflect.Value, taskName string) (reflect.Value, bool) {
	taskName = strings.TrimSpace(taskName)
	taskTypes := taskConfigs.Type()
	for i := range taskTypes.NumField() {
		fieldType := taskTypes.Field(i)
		yamlName := strings.Split(fieldType.Tag.Get("yaml"), ",")[0]
		if yamlName == "" {
			yamlName = fieldType.Name
		}
		if yamlName == taskName {
			return taskConfigs.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func cloneConfigValue(v reflect.Value) reflect.Value {
	if !v.IsValid() {
		return v
	}

	switch v.Kind() {
	case reflect.Pointer:
		out := reflect.Zero(v.Type())
		if v.IsNil() {
			return out
		}
		out = reflect.New(v.Type().Elem())
		out.Elem().Set(cloneConfigValue(v.Elem()))
		return out
	case reflect.Interface:
		out := reflect.Zero(v.Type())
		if v.IsNil() {
			return out
		}
		cloned := cloneConfigValue(v.Elem())
		out = reflect.New(v.Type()).Elem()
		out.Set(cloned)
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		for i := range v.NumField() {
			if !out.Field(i).CanSet() {
				continue
			}
			out.Field(i).Set(cloneConfigValue(v.Field(i)))
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(cloneConfigValue(v.Index(i)))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		iter := v.MapRange()
		for iter.Next() {
			out.SetMapIndex(cloneConfigValue(iter.Key()), cloneConfigValue(iter.Value()))
		}
		return out
	default:
		return v
	}
}

func DeepMerge(dst, src map[string]any) map[string]any {
	return deepMerge(dst, src)
}

func deepMerge(dst, src map[string]any) map[string]any {
	if dst == nil && src == nil {
		return nil
	}
	if dst == nil {
		// shallow copy src
		out := map[string]any{}
		for k, v := range src {
			out[k] = v
		}
		return out
	}
	if src == nil {
		return dst
	}
	for k, v := range src {
		if dv, ok := dst[k]; ok {
			dm, dok := dv.(map[string]any)
			sm, sok := v.(map[string]any)
			if dok && sok {
				dst[k] = deepMerge(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
	return dst
}
