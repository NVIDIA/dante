// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

var (
	null = struct{}{}
)

const (
	TaskNameDeclName        = "TaskName"
	TaskDescriptionDeclName = "Description"
	TaskDeprecatedDeclName  = "Deprecated"
	InitTaskDeclName        = "InitTask"
	TypeDirDirName          = "types"

	TaskRegistryPath     = "core/tasks-registry.go"
	TaskRegistryDecl     = "initFuncNames"
	TaskRegistryTypeDecl = "initFunc"

	WorkflowTypesPath       = "./tasks/workflow.go"
	WorkflowConfigDecl      = "TasksConfig"
	WorkflowResultsDecl     = "WorkflowResults"
	TaskDescriptionsMapDecl = "TaskDescriptions"
	TaskDeprecatedMapDecl   = "TaskDeprecated"

	PackageBase = "github.com/nvidia/dante/src/dante"
)

type taskConditions struct {
	path     string
	typesDir string

	packageName string

	taskName    string
	taskNamePos token.Position

	taskDescription    string
	taskDescriptionPos token.Position

	taskDeprecated    bool
	taskDeprecatedPos token.Position

	initTaskPos token.Position
}

func main() {
	td := os.DirFS(".")

	taskList := []taskConditions{}
	nixedDirs := map[string]struct{}{}

	fset := token.NewFileSet()

	err := fs.WalkDir(td, "tasks", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			log.Printf("Error accessing path %s: %v\n", path, err)
			return err
		}
		if !d.IsDir() {
			return nil
		}
		files, err := os.ReadDir(path)
		if err != nil {
			log.Printf("Could not read dir '%s': %v", path, err)
			return err
		}
		_, ok := nixedDirs[path]
		if ok {
			log.Printf("'%s' already marked as 'not a task', skipping...", path)
			return nil
		}

		parsed := map[string]*ast.File{}
		taskConditions := taskConditions{
			path: path,
		}

		for _, file := range files {
			target := filepath.Join(path, file.Name())

			if file.Name() == TypeDirDirName {
				taskConditions.typesDir = target
				nixedDirs[target] = null
				continue
			}

			if filepath.Ext(target) != ".go" {
				continue
			}

			f, err := loadGoFile(fset, target)
			if err != nil {
				return err
			}
			parsed[target] = f
			taskConditions.packageName = f.Name.Name

			for _, d := range f.Decls {
				switch d.(type) {
				case *ast.FuncDecl:
					taskConditions.checkForInitTaskFunc(fset, d.(*ast.FuncDecl))
				case *ast.GenDecl:
					taskConditions.checkForTaskName(fset, d.(*ast.GenDecl))
					taskConditions.checkForTaskDescription(fset, d.(*ast.GenDecl))
					taskConditions.checkForTaskDeprecated(fset, d.(*ast.GenDecl))
				default:
				}
			}
		}

		if taskConditions.allConditionsMet() {
			taskList = append(taskList, taskConditions)
			log.Printf("Added task '%s' from '%s'", taskConditions.taskName, taskConditions.path)
		} else {
			taskConditions.logTaskConditionFailure()
		}
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}

	seenNames := make(map[string]string, len(taskList))
	for _, task := range taskList {
		if previous, exists := seenNames[task.taskName]; exists {
			log.Fatalf("duplicate task registration %s in %s and %s", task.taskName, previous, task.path)
		}
		seenNames[task.taskName] = task.path
	}

	// Now that we have all our task information
	// Let's update our files that require task registration
	// We have 3 places to update:
	// 1. Our task registry -> represent code with data/identify tasks via strings in a yaml file
	// 2. Our WorkflowConfig -> load config data from the user
	// 3. Our WorkflowResults -> pass results from 1 task to another

	// Let's start with the task registry
	err = updateTaskRegistry(fset, taskList)
	if err != nil {
		log.Println(err)
		return
	}
	// Then, the workflow_config
	err = updateWorkflowTypes(fset, taskList)
	if err != nil {
		log.Println(err)
		return
	}
}

func loadGoFile(fset *token.FileSet, path string) (f *ast.File, err error) {
	out, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read go file '%s': %w", path, err)
	}

	f, err = parser.ParseFile(fset, path, string(out), parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("failed to parse go file '%s': %w", path, err)
	}
	return f, nil
}

func (t *taskConditions) checkForTaskName(fset *token.FileSet, g *ast.GenDecl) {
	for _, s := range g.Specs {
		v, ok := s.(*ast.ValueSpec)
		if !ok {
			continue
		}
		found := false
		for _, n := range v.Names {
			if n.Name == TaskNameDeclName {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		for _, f := range v.Values {
			s, ok := f.(*ast.BasicLit)
			if !ok {
				log.Printf("WARNING: %s found but is not a literal. Just make this a simple assignment, please.", TaskNameDeclName)
				return
			}
			if s.Kind != token.STRING {
				log.Printf("WARNING: %s value found but is not of kind 'string', instead is: %s", TaskNameDeclName, s.Kind)
				return
			}
			t.taskName = s.Value
			t.taskNamePos = fset.PositionFor(g.Pos(), false)
		}
	}
	return
}

func (t *taskConditions) checkForTaskDescription(fset *token.FileSet, g *ast.GenDecl) {
	for _, s := range g.Specs {
		v, ok := s.(*ast.ValueSpec)
		if !ok {
			continue
		}
		found := false
		for _, n := range v.Names {
			if n.Name == TaskDescriptionDeclName {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		for _, f := range v.Values {
			s, ok := f.(*ast.BasicLit)
			if !ok {
				log.Printf("WARNING: %s found but is not a literal. Just make this a simple assignment, please.", TaskDescriptionDeclName)
				return
			}
			if s.Kind != token.STRING {
				log.Printf("WARNING: %s value found but is not of kind 'string', instead is: %s", TaskDescriptionDeclName, s.Kind)
				return
			}
			t.taskDescription = s.Value
			t.taskDescriptionPos = fset.PositionFor(g.Pos(), false)
		}
	}
	return
}

func (t *taskConditions) checkForTaskDeprecated(fset *token.FileSet, g *ast.GenDecl) {
	for _, s := range g.Specs {
		v, ok := s.(*ast.ValueSpec)
		if !ok {
			continue
		}
		found := false
		for _, n := range v.Names {
			if n.Name == TaskDeprecatedDeclName {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		for _, f := range v.Values {
			ident, ok := f.(*ast.Ident)
			if !ok {
				log.Printf("WARNING: %s found but is not an identifier. Use 'true' or 'false'.", TaskDeprecatedDeclName)
				return
			}
			if ident.Name == "true" {
				t.taskDeprecated = true
				t.taskDeprecatedPos = fset.PositionFor(g.Pos(), false)
			} else if ident.Name == "false" {
				t.taskDeprecated = false
				t.taskDeprecatedPos = fset.PositionFor(g.Pos(), false)
			} else {
				log.Printf("WARNING: %s value must be 'true' or 'false', got: %s", TaskDeprecatedDeclName, ident.Name)
			}
		}
	}
	return
}

func (t *taskConditions) checkForInitTaskFunc(fset *token.FileSet, f *ast.FuncDecl) {
	if f.Name.Name == InitTaskDeclName {
		t.initTaskPos = fset.PositionFor(f.Pos(), false)
	}
}

func (t *taskConditions) allConditionsMet() bool {
	return t.typesDir != "" && t.taskName != "" && t.taskNamePos.Filename != "" && t.initTaskPos.Filename != ""
}

func (t *taskConditions) logTaskConditionFailure() {
	log.Printf("Directory '%s' marked as not a task", t.path)
	if t.typesDir == "" {
		log.Println("Missing 'types' directory")
	}
	if t.taskName == "" {
		log.Println("TaskName constant missing")
	}
	if t.initTaskPos.Filename == "" {
		log.Println("InitTask function missing")
	}
}

func updateTaskRegistry(fset *token.FileSet, tasks []taskConditions) error {
	taskRegistryBase := `
// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Code generated by ./scripts/generate_workflow_config.go; DO NOT EDIT.

package core

import (
	"github.com/nvidia/dante/src/dante/tasks"
)

type initFunc = func(tasks.WorkflowConfig) (tasks.Task, error)

var (
	initFuncNames = map[string]initFunc{}
)

`
	f, err := parser.ParseFile(fset, TaskRegistryPath, taskRegistryBase, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("failed to parse go file '%s': %w", TaskRegistryPath, err)
	}

	// Let's look for the top-level decl with the right
	// name
	// Where we can add our task init funcs
	var v *ast.ValueSpec

	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range g.Specs {
			s, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, n := range s.Names {
				if n.Name == TaskRegistryDecl {
					v = s
					break
				}
			}
		}
	}

	exps := []ast.Expr{}
	for _, task := range tasks {
		e := &ast.KeyValueExpr{
			Key: &ast.BasicLit{
				Kind:  token.STRING,
				Value: "\n" + task.taskName,
			},
			Value: &ast.SelectorExpr{
				Sel: &ast.Ident{
					Name: InitTaskDeclName,
				},
				X: &ast.Ident{
					Name: task.packageName,
				},
			},
		}
		exps = append(exps, &ast.Ident{
			Name: fmt.Sprintf("\n// %s.%s located at %s", task.packageName, InitTaskDeclName, task.initTaskPos),
		}, e)
	}
	exps = append(exps, &ast.Ident{
		Name: fmt.Sprintf("\n// The above code is autogenerated - do not change\n"),
	})

	*v = ast.ValueSpec{
		Names: []*ast.Ident{
			{
				Name: TaskRegistryDecl,
			},
		},
		Values: []ast.Expr{
			&ast.CompositeLit{
				Type: &ast.MapType{
					Key: &ast.Ident{
						Name: "string",
					},
					Value: &ast.Ident{
						Name: TaskRegistryTypeDecl,
					},
				},
				Elts: exps,
			},
		},
	}

	f, err = addImports(f, tasks, false)
	if err != nil {
		return err
	}

	return writeGoFile(TaskRegistryPath, fset, f)
}

func updateWorkflowTypes(fset *token.FileSet, tasks []taskConditions) error {
	workflowTypesBase := `
// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Code generated by ./scripts/generate_workflow_config.go; DO NOT EDIT.

package tasks

import (
)

type TasksConfig struct {
}

type WorkflowResults struct {
}

var (
	TaskDeprecated = map[string]bool{}

	TaskDescriptions = map[string]string{}
)
`
	f, err := parser.ParseFile(fset, WorkflowTypesPath, workflowTypesBase, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("failed to parse go file '%s': %w", TaskRegistryPath, err)
	}

	var config *ast.FieldList
	var results *ast.FieldList
	var descriptionsVar *ast.ValueSpec
	var deprecatedVar *ast.ValueSpec
	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		if len(g.Specs) == 1 {
			t, ok := g.Specs[0].(*ast.TypeSpec)
			if ok {
				str, ok := t.Type.(*ast.StructType)
				if ok {
					if t.Name.Name == WorkflowConfigDecl {
						config = str.Fields
					}
					if t.Name.Name == WorkflowResultsDecl {
						results = str.Fields
					}
				}
			}
			v, ok := g.Specs[0].(*ast.ValueSpec)
			if ok {
				for _, n := range v.Names {
					if n.Name == TaskDescriptionsMapDecl {
						descriptionsVar = v
						break
					}
					if n.Name == TaskDeprecatedMapDecl {
						deprecatedVar = v
						break
					}
				}
			}
		}
	}

	resultFields := []*ast.Field{}
	configFields := []*ast.Field{}
	for _, task := range tasks {
		resultFields = append(resultFields, &ast.Field{
			Names: []*ast.Ident{
				{
					Name: taskNameToFieldName(task),
				},
			},
			Type: &ast.StarExpr{
				X: &ast.SelectorExpr{
					X:   &ast.Ident{Name: task.packageName},
					Sel: &ast.Ident{Name: "Result"},
				},
			},
			Tag: &ast.BasicLit{
				Value: fmt.Sprintf("`yaml:%s`", task.taskName),
			},
		})
		configFields = append(configFields, &ast.Field{
			Names: []*ast.Ident{
				{
					Name: taskNameToFieldName(task),
				},
			},
			Type: &ast.SelectorExpr{
				X:   &ast.Ident{Name: task.packageName},
				Sel: &ast.Ident{Name: "Config"},
			},
			Tag: &ast.BasicLit{
				Value: fmt.Sprintf("`yaml:%s`", task.taskName),
			},
		})
	}

	*config = ast.FieldList{
		List: configFields,
	}

	*results = ast.FieldList{
		List: resultFields,
	}

	// Build TaskDescriptions map
	descExps := []ast.Expr{}
	for _, task := range tasks {
		if task.taskDescription != "" {
			e := &ast.KeyValueExpr{
				Key: &ast.BasicLit{
					Kind:  token.STRING,
					Value: task.taskName,
				},
				Value: &ast.BasicLit{
					Kind:  token.STRING,
					Value: task.taskDescription,
				},
			}
			descExps = append(descExps, e)
		}
	}

	if descriptionsVar != nil {
		*descriptionsVar = ast.ValueSpec{
			Names: []*ast.Ident{
				{
					Name: TaskDescriptionsMapDecl,
				},
			},
			Values: []ast.Expr{
				&ast.CompositeLit{
					Type: &ast.MapType{
						Key: &ast.Ident{
							Name: "string",
						},
						Value: &ast.Ident{
							Name: "string",
						},
					},
					Elts: descExps,
				},
			},
		}
	}

	// Build TaskDeprecated map
	deprecatedExps := []ast.Expr{}
	for _, task := range tasks {
		if task.taskDeprecated {
			e := &ast.KeyValueExpr{
				Key: &ast.BasicLit{
					Kind:  token.STRING,
					Value: task.taskName,
				},
				Value: &ast.Ident{
					Name: "true",
				},
			}
			deprecatedExps = append(deprecatedExps, e)
		}
	}

	if deprecatedVar != nil {
		*deprecatedVar = ast.ValueSpec{
			Names: []*ast.Ident{
				{
					Name: TaskDeprecatedMapDecl,
				},
			},
			Values: []ast.Expr{
				&ast.CompositeLit{
					Type: &ast.MapType{
						Key: &ast.Ident{
							Name: "string",
						},
						Value: &ast.Ident{
							Name: "bool",
						},
					},
					Elts: deprecatedExps,
				},
			},
		}
	}

	f, err = addImports(f, tasks, true)
	if err != nil {
		return err
	}
	return writeGoFile(WorkflowTypesPath, fset, f)
}

// writeGoFile serializes the AST and gofmt-formats the result before writing
// it. go/printer alone leaves the injected registry comments unindented and
// with trailing spaces, which the CI "Go checks" job (regenerate, gofmt, git
// diff --exit-code) reports as drift whenever a contributor forgets the
// manual gofmt step after running this generator.
func writeGoFile(path string, fset *token.FileSet, f *ast.File) error {
	var buf bytes.Buffer
	c := printer.Config{
		Mode:     printer.UseSpaces | printer.TabIndent,
		Tabwidth: 8,
	}
	if err := c.Fprint(&buf, fset, f); err != nil {
		return fmt.Errorf("failed to serialize '%s': %w", path, err)
	}
	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("failed to gofmt '%s': %w", path, err)
	}
	if err := os.WriteFile(path, formatted, 0600); err != nil {
		return fmt.Errorf("failed to write path '%s': %w", path, err)
	}
	return nil
}

func addImports(f *ast.File, tasks []taskConditions, importTypes bool) (*ast.File, error) {
	var importDecl *ast.GenDecl
	for _, decl := range f.Decls {
		if g, ok := decl.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
			importDecl = g
			break
		}
	}
	if importDecl == nil {
		return f, fmt.Errorf("dev error - no import decl present. Add an empty import to the file prototype")
	}

	imports := importDecl.Specs
	for _, task := range tasks {
		var path string
		if importTypes {
			path = fmt.Sprintf(`"%s/%s/types"`, PackageBase, task.path)
		} else {
			path = fmt.Sprintf(`"%s/%s"`, PackageBase, task.path)
		}
		imports = append(imports, &ast.ImportSpec{
			Name: &ast.Ident{
				Name: task.packageName,
			},
			Path: &ast.BasicLit{
				Kind:  token.STRING,
				Value: path,
			},
		})
	}
	importDecl.Specs = imports

	return f, nil
}

const (
	nom = iota
	upperNext
)

func taskNameToFieldName(t taskConditions) string {
	out := strings.Builder{}
	out.WriteString(strings.ToUpper(t.packageName[:1]))

	state := nom
	for _, c := range t.packageName[1:] {
		switch state {
		case nom:
			if c == '_' {
				state = upperNext
				continue
			}
			out.WriteRune(c)
		case upperNext:
			s := string(c)
			if unicode.IsLetter(c) || unicode.IsDigit(c) {
				out.WriteString(strings.ToUpper(s))
				state = nom
			}
		}
	}
	return out.String()
}
