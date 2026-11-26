// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package site_secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// The secrets operator API the rendered site's charts use.
const (
	operatorGroup   = "secrets.hashicorp.com"
	operatorVersion = "v1beta1"

	kindStaticSecret  = "VaultStaticSecret"
	kindDynamicSecret = "VaultDynamicSecret"
	kindAuth          = "VaultAuth"
	kindConnection    = "VaultConnection"
)

// entrylessKinds are the operator kinds that read no store entry to seed:
// login and connection settings, shared templates (an object that uses one
// fails on its own), and certificates, which come from the PKI mounts.
var entrylessKinds = map[string]bool{
	kindAuth: true, kindConnection: true, "VaultAuthGlobal": true, "SecretTransformation": true, "VaultPKISecret": true,
}

// reasonRemoteChart is why the planner does not read a chart that Argo CD
// fetches at sync time.
const reasonRemoteChart = "the chart comes from a Helm repository or OCI registry at sync time"

// reasonTemplatePath is why the planner cannot name an object's store entry.
const reasonTemplatePath = "the store mount or path is empty or still a template"

type application struct {
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Destination struct {
			Namespace string `yaml:"namespace"`
		} `yaml:"destination"`
		Source  *appSource  `yaml:"source"`
		Sources []appSource `yaml:"sources"`
	} `yaml:"spec"`
}

type appSource struct {
	RepoURL string `yaml:"repoURL"`
	Chart   string `yaml:"chart"`
	Path    string `yaml:"path"`
	Ref     string `yaml:"ref"`
	// TargetRevision is a remote chart's version.
	TargetRevision string `yaml:"targetRevision"`
	Helm           *struct {
		ReleaseName  string         `yaml:"releaseName"`
		ValueFiles   []string       `yaml:"valueFiles"`
		Values       string         `yaml:"values"`
		ValuesObject map[string]any `yaml:"valuesObject"`
		Parameters   []struct {
			Name        string `yaml:"name"`
			Value       string `yaml:"value"`
			ForceString bool   `yaml:"forceString"`
		} `yaml:"parameters"`
		IgnoreMissingValueFiles bool `yaml:"ignoreMissingValueFiles"`
	} `yaml:"helm"`
	Directory *struct {
		Recurse bool `yaml:"recurse"`
	} `yaml:"directory"`
}

// unresolvedRef is an operator object whose store entry the planner cannot name.
type unresolvedRef struct {
	Kind, Namespace, Name, Application, Reason string
}

// sourceRef is an Application source the planner did not read.
type sourceRef struct {
	Application, Source, Reason string
}

type sitePlan struct {
	Applications int
	// Stored lists every store entry an operator object reads.
	Stored       []storedEntry
	Unresolved   []unresolvedRef
	NotInspected []sourceRef
}

// planner reads a rendered cluster folder on the target host.
type planner struct {
	host host
	helm helmRunner
	// onChart, when set, receives each chart that an Application fetches at sync time.
	onChart func(app application, source appSource)
	// repoDir is the site repository; clusterDir is its rendered folder for one cluster.
	repoDir    string
	clusterDir string
}

func decodeDocuments(data []byte) ([]map[string]any, error) {
	var documents []map[string]any
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var document map[string]any
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			return documents, nil
		}
		if err != nil {
			return documents, err
		}
		if document != nil {
			documents = append(documents, document)
		}
	}
}

// visitor receives each manifest that an Application's sources render to.
type visitor func(app application, document map[string]any)

// walk reads every rendered Application of the cluster and passes each
// manifest of its sources to visit. It returns the number of Applications and
// the sources it did not read, with the reason.
func (p planner) walk(ctx context.Context, visit visitor) (int, []sourceRef, error) {
	var notInspected []sourceRef
	raw, err := p.host.ReadYAML(ctx, path.Join(p.clusterDir, "apps"), false)
	if err != nil {
		return 0, nil, fmt.Errorf("read the rendered Applications: %w", err)
	}
	documents, err := decodeDocuments(raw)
	if err != nil {
		return 0, nil, fmt.Errorf("the rendered Applications are not valid YAML: %w", err)
	}
	applications := 0
	for _, document := range documents {
		if document["kind"] != "Application" {
			continue
		}
		encoded, _ := yaml.Marshal(document)
		var app application
		if err := yaml.Unmarshal(encoded, &app); err != nil || app.Metadata.Name == "" {
			return applications, notInspected, fmt.Errorf("a rendered Application cannot be read")
		}
		applications++
		sources := app.Spec.Sources
		if app.Spec.Source != nil {
			sources = append([]appSource{*app.Spec.Source}, sources...)
		}
		if len(sources) == 0 {
			notInspected = append(notInspected, sourceRef{Application: app.Metadata.Name, Source: "spec", Reason: "the Application names no source"})
		}
		for _, source := range sources {
			p.walkSource(ctx, app, sources, source, visit, &notInspected)
		}
	}
	sort.Slice(notInspected, func(i, j int) bool {
		return notInspected[i].Application+notInspected[i].Source < notInspected[j].Application+notInspected[j].Source
	})
	if applications == 0 {
		return 0, notInspected, fmt.Errorf("the render has no Applications under %s/apps", p.clusterDir)
	}
	return applications, notInspected, nil
}

// plan lists the store entries that the render's operator objects read.
func (p planner) plan(ctx context.Context) (sitePlan, error) {
	var result sitePlan
	var err error
	result.Applications, result.NotInspected, err = p.walk(ctx, func(app application, document map[string]any) {
		planObject(app, document, &result)
	})
	sort.Slice(result.Unresolved, func(i, j int) bool {
		a, b := result.Unresolved[i], result.Unresolved[j]
		return a.Namespace+"/"+a.Name+a.Reason < b.Namespace+"/"+b.Name+b.Reason
	})
	return result, err
}

// inRepo resolves a repository-relative path and refuses one that leaves the repository.
func (p planner) inRepo(relative string) (string, bool) {
	full := path.Join(p.repoDir, relative)
	return full, full == p.repoDir || strings.HasPrefix(full, p.repoDir+"/")
}

func (p planner) walkSource(ctx context.Context, app application, all []appSource, source appSource, visit visitor, notInspected *[]sourceRef) {
	name := app.Metadata.Name
	skip := func(label, reason string) {
		*notInspected = append(*notInspected, sourceRef{Application: name, Source: label, Reason: reason})
	}
	if source.Chart != "" {
		skip(source.RepoURL+" chart "+source.Chart, reasonRemoteChart)
		if p.onChart != nil {
			p.onChart(app, source)
		}
		return
	}
	if source.Path == "" {
		if source.Ref == "" {
			skip(source.RepoURL, "the source names no path, chart or ref")
		}
		return // a ref-only source carries value files, not manifests
	}
	dir, ok := p.inRepo(source.Path)
	if !ok {
		skip(source.Path, "the path leaves the site repository")
		return
	}
	kind, err := p.host.Kind(ctx, dir)
	if err != nil {
		skip(source.Path, "the folder could not be read")
		return
	}
	var rendered []byte
	switch kind {
	case "missing":
		skip(source.Path, "the folder is not in the site repository")
		return
	case "kustomize":
		skip(source.Path, "Kustomize sources are not rendered")
		return
	case "chart":
		rendered, err = p.helmTemplate(ctx, app, all, source, dir)
		if err != nil {
			skip(source.Path, "helm template failed: "+firstLine(err.Error()))
			return
		}
	default:
		rendered, err = p.host.ReadYAML(ctx, dir, source.Directory != nil && source.Directory.Recurse)
		if err != nil {
			skip(source.Path, "the folder could not be read")
			return
		}
	}
	documents, err := decodeDocuments(rendered)
	if err != nil {
		skip(source.Path, "the manifests are not valid YAML")
	}
	for _, document := range documents {
		visit(app, document)
	}
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if len(line) > 200 {
		line = line[:200]
	}
	return line
}

// helmTemplate renders a chart in the site repository the way Argo CD does:
// its value files, then valuesObject (or values), then parameters.
func (p planner) helmTemplate(ctx context.Context, app application, all []appSource, source appSource, dir string) ([]byte, error) {
	release := app.Metadata.Name
	args := []string{"template", release, dir}
	var stdin []byte
	if helm := source.Helm; helm != nil {
		if helm.ReleaseName != "" {
			args[1] = helm.ReleaseName
		}
		for _, file := range helm.ValueFiles {
			resolved, ok := p.valueFile(all, source, file)
			if !ok {
				return nil, fmt.Errorf("value file %s is outside the site repository", file)
			}
			if helm.IgnoreMissingValueFiles {
				// Only a file that is not there is skipped; a failed check fails the render.
				kind, err := p.host.Kind(ctx, resolved)
				if err != nil {
					return nil, fmt.Errorf("check value file %s: %w", file, err)
				}
				if kind == "missing" {
					continue
				}
				if kind != "file" {
					return nil, fmt.Errorf("value file %s is a %s, not a file", file, kind)
				}
			}
			args = append(args, "--values", resolved)
		}
		switch {
		case len(helm.ValuesObject) > 0:
			stdin, _ = json.Marshal(helm.ValuesObject) // JSON is YAML
		case strings.TrimSpace(helm.Values) != "":
			stdin = []byte(helm.Values)
		}
		if stdin != nil {
			args = append(args, "--values", "-")
		}
		for _, parameter := range helm.Parameters {
			flag := "--set"
			if parameter.ForceString {
				flag = "--set-string"
			}
			args = append(args, flag, parameter.Name+"="+parameter.Value)
		}
	}
	if namespace := app.Spec.Destination.Namespace; namespace != "" {
		args = append(args, "--namespace", namespace)
	}
	return p.helm.Helm(ctx, stdin, args...)
}

// valueFile resolves "$ref/…" against the site repository when a source
// declares that ref, and a relative file against the chart's folder.
func (p planner) valueFile(all []appSource, source appSource, file string) (string, bool) {
	if strings.HasPrefix(file, "$") {
		ref, rest, _ := strings.Cut(strings.TrimPrefix(file, "$"), "/")
		for _, candidate := range all {
			if candidate.Ref == ref {
				return p.inRepo(rest)
			}
		}
		return "", false
	}
	if strings.HasPrefix(file, "/") {
		return p.inRepo(strings.TrimPrefix(file, "/"))
	}
	return p.inRepo(path.Join(source.Path, file))
}

func text(node map[string]any, key string) string {
	switch value := node[key].(type) {
	case string:
		return value
	case nil:
		return ""
	default:
		return fmt.Sprint(value)
	}
}

func child(node map[string]any, key string) map[string]any {
	value, _ := node[key].(map[string]any)
	return value
}

// transformationRefs reports whether a transformation lists shared templates.
func transformationRefs(transform map[string]any) bool {
	refs, _ := transform["transformationRefs"].([]any)
	return len(refs) > 0
}

// planObject records the store entry that one rendered operator object
// reads, or why the render does not name it.
func planObject(app application, document map[string]any, result *sitePlan) {
	apiVersion, kind := text(document, "apiVersion"), text(document, "kind")
	if !strings.HasPrefix(apiVersion, operatorGroup+"/") || kind == kindAuth || kind == kindConnection {
		return
	}
	spec, metadata := child(document, "spec"), child(document, "metadata")
	ref := unresolvedRef{Kind: kind, Namespace: text(metadata, "namespace"), Name: text(metadata, "name"), Application: app.Metadata.Name}
	if ref.Namespace == "" {
		ref.Namespace = app.Spec.Destination.Namespace
	}
	unresolved := func(reason string) {
		ref.Reason = reason
		result.Unresolved = append(result.Unresolved, ref)
	}
	if apiVersion != operatorGroup+"/"+operatorVersion {
		unresolved("unsupported API version " + apiVersion)
		return
	}
	if entrylessKinds[kind] {
		return
	}
	if kind != kindStaticSecret && kind != kindDynamicSecret {
		unresolved("unknown operator kind " + kind)
		return
	}
	engine := "dynamic"
	if kind == kindStaticSecret {
		engine = text(spec, "type")
		if engine != "kv-v1" && engine != "kv-v2" {
			unresolved("unsupported secret engine type " + engine)
			return
		}
	} else if method := text(spec, "requestHTTPMethod"); method != "GET" {
		return // the store computes it on each request; nothing to seed
	}
	// A shared template (transformationRefs) can read fields that the object's own templates do not name.
	if transformationRefs(child(child(spec, "destination"), "transformation")) {
		unresolved("shared transformation templates (transformationRefs) are not read")
		return
	}
	mount, entryPath := text(spec, "mount"), text(spec, "path")
	if mount == "" || entryPath == "" || strings.Contains(mount+entryPath, "{{") {
		unresolved(reasonTemplatePath)
		return
	}
	fields, err := templateFields(child(child(spec, "destination"), "transformation"))
	if err != nil {
		unresolved(err.Error())
		return
	}
	result.Stored = append(result.Stored, storedEntry{Engine: engine, Mount: mount, Path: entryPath, Fields: fields})
}
