// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Helm operations use the authoritative RMS chart with bounded ownership checks.
package rms_deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path"
	"regexp"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"gopkg.in/yaml.v3"
)

// Kubernetes is the bounded, dry-run-aware Kubernetes client used by RMS.
type Kubernetes interface {
	Helm(context.Context, []byte, ...string) ([]byte, error)
	HelmWithKustomize(context.Context, []byte, []byte, ...string) ([]byte, error)
	Kubectl(context.Context, []byte, ...string) ([]byte, error)
	Get(context.Context, string, string, string) (map[string]any, error)
	Apply(context.Context, map[string]any) error
	Delete(context.Context, string, string, string) error
	EnsureNamespace(context.Context, string) error
	WaitDeployment(context.Context, string, string) error
	DialContext(context.Context, string, string) (net.Conn, error)
	Diagnostics(context.Context, string, string) string
}

var dnsName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`)
var imageRepository = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*$`)
var imageTag = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}(@sha256:[0-9a-f]{64})?$`)

func releaseDefaults(namespace, release string, seconds int) (string, string, int, error) {
	if namespace == "" {
		namespace = "rms"
	}
	if release == "" {
		release = "rms"
	}
	if seconds == 0 {
		seconds = 600
	}
	if !dnsName.MatchString(namespace) || len(namespace) > 63 || !dnsName.MatchString(release) || len(release) > 53 {
		return "", "", 0, fmt.Errorf("RMS namespace and release must be valid Kubernetes names (release at most 53 characters)")
	}
	if seconds < 1 || seconds > 3600 {
		return "", "", 0, fmt.Errorf("RMS wait_timeout_seconds must be between 1 and 3600")
	}
	return namespace, release, seconds, nil
}

func normalizeDeploy(req Request) (Request, error) {
	var err error
	req.Namespace, req.Release, req.WaitTimeoutSeconds, err = releaseDefaults(req.Namespace, req.Release, req.WaitTimeoutSeconds)
	if err != nil {
		return req, err
	}
	if !path.IsAbs(req.ChartPath) || strings.ContainsAny(req.ChartPath, "\x00\r\n") {
		return req, fmt.Errorf("chart_path must be an absolute remote path to the nv-rms Helm chart")
	}
	if req.ValuesPath != "" && (!path.IsAbs(req.ValuesPath) || strings.ContainsAny(req.ValuesPath, "\x00\r\n")) {
		return req, fmt.Errorf("values_path must be an absolute remote path")
	}
	if !imageRepository.MatchString(req.ImageRepository) || strings.Contains(req.ImageRepository, "://") || strings.HasSuffix(req.ImageRepository, "/") {
		return req, fmt.Errorf("image_repository must be an explicit container repository without a scheme or tag")
	}
	// A registry host may include a port, but a repository component cannot.
	last := req.ImageRepository[strings.LastIndex(req.ImageRepository, "/")+1:]
	if strings.Contains(last, ":") {
		return req, fmt.Errorf("set the RMS image tag separately in image_tag")
	}
	if !imageTag.MatchString(req.ImageTag) {
		return req, fmt.Errorf("image_tag must be an explicit versioned RMS tag")
	}
	switch strings.ToLower(strings.SplitN(req.ImageTag, "@", 2)[0]) {
	case "latest", "main", "master", "dev", "stable", "nightly", "edge":
		return req, fmt.Errorf("image_tag must be an explicit versioned RMS tag; moving aliases are not accepted")
	}
	if req.DatabaseMode == "" {
		req.DatabaseMode = "memory"
	}
	if req.DatabaseMode != "memory" && req.DatabaseMode != "external" {
		return req, fmt.Errorf("database_mode must be memory or external; standalone Postgres is not managed by this task")
	}
	if (req.DatabaseMode == "external" || !req.Insecure || req.SwitchMTLS) && req.ValuesPath == "" && len(req.Values) == 0 {
		return req, fmt.Errorf("values or values_path is required for external Postgres or secure RMS certificate configuration")
	}
	if req.ImagePullSecret != "" && (!dnsName.MatchString(req.ImagePullSecret) || len(req.ImagePullSecret) > 63) {
		return req, fmt.Errorf("image_pull_secret must be a Kubernetes Secret name")
	}
	if _, err := values(req); err != nil {
		return req, err
	}
	return req, nil
}

func markerName(release string) string { return "dante-rms-" + release }

func ownershipMarker(namespace, release string) map[string]any {
	return map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{
		"name": markerName(release), "namespace": namespace,
		"labels": map[string]any{"app.kubernetes.io/managed-by": "DANTE", "dante.nvidia.com/component": "rms"},
	}, "data": map[string]any{"release": release, "namespace": namespace, "version": "1"}}
}

func field(object map[string]any, keys ...string) any {
	var value any = object
	for _, key := range keys {
		m, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = m[key]
	}
	return value
}

func (c Client) ownership(ctx context.Context, namespace, release string) (bool, bool, error) {
	if c.Kube == nil {
		return false, false, fmt.Errorf("RMS Kubernetes client is required")
	}
	owned, err := c.Kube.Get(ctx, namespace, "configmap", markerName(release))
	if err != nil {
		return false, false, err
	}
	if owned != nil && (field(owned, "metadata", "labels", "app.kubernetes.io/managed-by") != "DANTE" || field(owned, "metadata", "labels", "dante.nvidia.com/component") != "rms" || field(owned, "data", "release") != release || field(owned, "data", "namespace") != namespace || field(owned, "data", "version") != "1") {
		return false, false, fmt.Errorf("refusing unrelated RMS ownership ConfigMap %s/%s", namespace, markerName(release))
	}
	out, err := c.Kube.Helm(ctx, nil, "list", "--namespace", namespace, "--all", "--filter", "^"+release+"$", "--output", "json")
	if err != nil {
		return false, false, err
	}
	var releases []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &releases); err != nil {
		return false, false, fmt.Errorf("decode RMS Helm release list: invalid JSON")
	}
	present := false
	for _, item := range releases {
		if item.Name == release {
			present = true
		}
	}
	if present && owned == nil {
		return false, false, fmt.Errorf("refusing to adopt Helm release %s/%s without DANTE RMS ownership", namespace, release)
	}
	deployment, err := c.Kube.Get(ctx, namespace, "deployment", "rms-api-server")
	if err != nil {
		return false, false, err
	}
	if deployment != nil && (owned == nil || field(deployment, "metadata", "annotations", "meta.helm.sh/release-name") != release || field(deployment, "metadata", "annotations", "meta.helm.sh/release-namespace") != namespace) {
		return false, false, fmt.Errorf("refusing unrelated RMS Deployment in namespace %s", namespace)
	}
	if deployment != nil && !present {
		return false, false, fmt.Errorf("RMS Deployment exists without its Helm release; repair release ownership before continuing")
	}
	return present, owned != nil, nil
}

func values(req Request) ([]byte, error) {
	global := map[string]any{"image": map[string]any{"tag": req.ImageTag, "pullPolicy": "IfNotPresent"}}
	if req.ImagePullSecret != "" {
		global["imagePullSecrets"] = []any{map[string]any{"name": req.ImagePullSecret}}
	}
	overrides := map[string]any{
		"namespace": req.Namespace, "createNamespace": false, "databaseMode": req.DatabaseMode, "dropDatabaseOnUninstall": false,
		"global": global, "postgres": map[string]any{"enabled": false},
		"rmsPostgres": map[string]any{"externalSecret": map[string]any{"enabled": false}, "patchExternalCluster": map[string]any{"enabled": false}},
		"grafana":     map[string]any{"dashboard": map[string]any{"enabled": false}},
		"apiServer": map[string]any{
			"enabled": true, "replicaCount": 1, "port": 8801,
			"image":         map[string]any{"repository": req.ImageRepository, "tag": req.ImageTag},
			"allowInsecure": req.Insecure, "insecureSwitch": req.Insecure && !req.SwitchMTLS, "tls": map[string]any{"enabled": !req.Insecure, "caEnabled": true},
			"serviceMonitor": map[string]any{"enabled": false},
		},
	}
	if req.Insecure {
		overrides["certificates"] = map[string]any{"enabled": false}
	}
	if req.Insecure && !req.SwitchMTLS {
		api := overrides["apiServer"].(map[string]any)
		api["switchCertCertificates"] = []any{}
		api["clientTlsCertificates"] = []any{}
		api["defaultSwitchDomain"] = ""
		api["dnsDomain"] = ""
	}
	// Copy inline values before overlaying the managed settings. The same task
	// config can be reused across workflow invocations, so it must stay intact.
	// JSON validation also rejects non-string map keys and unsupported Go values
	// without exposing the potentially sensitive values in an error.
	merged := map[string]any{}
	if len(req.Values) > 0 {
		raw, err := json.Marshal(req.Values)
		if err != nil {
			return nil, fmt.Errorf("RMS values must be a JSON-compatible YAML mapping")
		}
		if err = yaml.Unmarshal(raw, &merged); err != nil {
			return nil, fmt.Errorf("cannot decode RMS inline values")
		}
	}
	mergeManagedValues(merged, overrides)
	return yaml.Marshal(merged)
}

// Only the managed leaves replace inline settings. User-provided siblings,
// including TLS Secret references, firmware storage and application options,
// remain available to the authoritative chart.
func mergeManagedValues(destination, managed map[string]any) {
	for key, value := range managed {
		if nested, ok := value.(map[string]any); ok {
			target, ok := destination[key].(map[string]any)
			if !ok {
				target = map[string]any{}
			}
			mergeManagedValues(target, nested)
			destination[key] = target
		} else {
			destination[key] = value
		}
	}
}

func chartArgs(req Request) []string {
	args := []string{"--namespace", req.Namespace}
	if req.ValuesPath != "" {
		args = append(args, "--values", req.ValuesPath)
	}
	return append(args, "--values", "-")
}

// validateManifest rejects hooks, other namespaces, unexpected workloads and
// placeholder DB settings before the task creates any resource.
func validateManifest(raw []byte, req Request) error {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	deployment, service, config, database := false, false, false, false
	for {
		var object map[string]any
		if err := decoder.Decode(&object); err == io.EOF {
			break
		} else if err != nil {
			return fmt.Errorf("decode RMS chart rendering: invalid YAML")
		}
		if len(object) == 0 {
			continue
		}
		kind, _ := object["kind"].(string)
		name, _ := field(object, "metadata", "name").(string)
		if field(object, "metadata", "namespace") != req.Namespace {
			return fmt.Errorf("RMS chart resource %s/%s is outside the dedicated namespace", kind, name)
		}
		if field(object, "metadata", "annotations", "helm.sh/hook") != nil {
			return fmt.Errorf("RMS chart hooks are not permitted; database and external helpers must be disabled")
		}
		switch kind {
		case "Deployment":
			if name != "rms-api-server" || deployment || fmt.Sprint(field(object, "spec", "replicas")) != "1" {
				return fmt.Errorf("RMS chart must contain exactly one single-replica API Deployment")
			}
			if strategy := field(object, "spec", "strategy", "type"); strategy != nil && strategy != "Recreate" {
				return fmt.Errorf("RMS chart must not explicitly configure a rolling strategy for process-local jobs")
			}
			containers, ok := field(object, "spec", "template", "spec", "containers").([]any)
			if !ok || len(containers) != 1 || fieldMap(containers[0], "image") != req.ImageRepository+":"+req.ImageTag {
				return fmt.Errorf("RMS chart API image does not match the requested pinned image")
			}
			if req.DatabaseMode == "external" {
				envs, _ := fieldMap(containers[0], "env").([]any)
				credentials := map[string]bool{}
				for _, env := range envs {
					entry, _ := env.(map[string]any)
					name, _ := entry["name"].(string)
					if name == "DB_USER" || name == "DB_PASSWORD" {
						secret, _ := field(entry, "valueFrom", "secretKeyRef", "name").(string)
						if secret == "" || strings.Contains(secret, "my-pg-cluster") {
							return fmt.Errorf("external RMS database credentials must reference an explicit Secret")
						}
						credentials[name] = true
					}
				}
				if !credentials["DB_USER"] || !credentials["DB_PASSWORD"] {
					return fmt.Errorf("external RMS database credentials must come from Secret references")
				}
			}
			deployment = true
		case "Service":
			if name != "rms-api-server" || service {
				return fmt.Errorf("unexpected RMS chart Service")
			}
			service = true
		case "ConfigMap":
			if name == "rms-api-config" {
				config = true
			}
			if name == "rms-database-config" {
				database = true
				host, _ := field(object, "data", "DB_HOST").(string)
				db, _ := field(object, "data", "DB_NAME").(string)
				if host == "" || strings.Contains(host, "my-pg-cluster") || db == "" || db == "my_rms_db" {
					return fmt.Errorf("external RMS database host/name must be configured explicitly")
				}
			}
		case "Secret", "Certificate":
		default:
			return fmt.Errorf("unsupported resource in RMS chart: %s/%s", kind, name)
		}
	}
	if !deployment || !service || !config {
		return fmt.Errorf("RMS chart must render the API Deployment, Service and configuration")
	}
	if database != (req.DatabaseMode == "external") {
		return fmt.Errorf("RMS chart database wiring does not match database_mode")
	}
	return nil
}

func fieldMap(value any, key string) any { object, _ := value.(map[string]any); return object[key] }

func (c Client) deploymentError(namespace string, err error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return fmt.Errorf("%w; RMS pod status: %s", err, c.Kube.Diagnostics(ctx, namespace, "app=rms-api-server"))
}

// The upstream chart need not expose lifecycle values. Helm post-rendering
// makes these safeguards part of the stored release and the first Pod template,
// avoiding a second rollout and an initial period with Kubernetes defaults.
func lifecycleKustomization(namespace string) []byte {
	return []byte(fmt.Sprintf(`apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - resources.yaml
patches:
  - target:
      group: apps
      version: v1
      kind: Deployment
      name: rms-api-server
      namespace: %s
    patch: |-
      - op: add
        path: /spec/strategy
        value: {type: Recreate}
      - op: add
        path: /spec/template/spec/terminationGracePeriodSeconds
        value: 330
`, namespace))
}

func validateLifecycle(raw []byte) error {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var object map[string]any
		if err := decoder.Decode(&object); err == io.EOF {
			return fmt.Errorf("RMS post-renderer did not produce its Deployment")
		} else if err != nil {
			return fmt.Errorf("decode RMS post-rendering: invalid YAML")
		}
		if object["kind"] == "Deployment" && field(object, "metadata", "name") == "rms-api-server" {
			if field(object, "spec", "strategy", "type") != "Recreate" || field(object, "spec", "strategy", "rollingUpdate") != nil || fmt.Sprint(field(object, "spec", "template", "spec", "terminationGracePeriodSeconds")) != "330" {
				return fmt.Errorf("RMS post-renderer did not apply the shutdown policy")
			}
			return nil
		}
	}
}

func (c Client) waitForTCP(ctx context.Context, address string) error {
	// Keep the configured deployment deadline while bounding each SSH channel
	// open, so a stale transport can reconnect before the readiness budget ends.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		conn, err := c.Kube.DialContext(attempt, "tcp", address)
		cancel()
		if err == nil {
			return conn.Close()
		}
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("%w: %v", ctx.Err(), err)
		case <-timer.C:
		}
	}
}

func (c Client) deployHelm(ctx context.Context, req Request) (Result, error) {
	req, err := normalizeDeploy(req)
	if err != nil {
		return Result{}, err
	}
	result := Result{Namespace: req.Namespace, Release: req.Release, Endpoint: APIURL(req.Namespace, req.Insecure), Image: req.ImageRepository + ":" + req.ImageTag, DatabaseMode: req.DatabaseMode, Validation: "deployment-rollout-and-tcp"}
	if c.DryRun {
		result.Validation = "dry-run"
		return result, dante_exec.RecordActionEvent("deploy DANTE RMS Helm release", result)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(req.WaitTimeoutSeconds)*time.Second)
	defer cancel()
	log.Info("Checking RMS release ownership and chart", "namespace", req.Namespace, "release", req.Release)
	_, _, err = c.ownership(ctx, req.Namespace, req.Release)
	if err != nil {
		return Result{}, err
	}
	overrides, err := values(req)
	if err != nil {
		return Result{}, err
	}
	args := append([]string{"template", req.Release, req.ChartPath}, chartArgs(req)...)
	lifecycle := lifecycleKustomization(req.Namespace)
	rendered, err := c.Kube.HelmWithKustomize(ctx, overrides, lifecycle, args...)
	if err != nil {
		return Result{}, fmt.Errorf("render RMS chart: %w", err)
	}
	if err = validateManifest(rendered, req); err != nil {
		return Result{}, err
	}
	lifecycle, normalizeLabels, err := chartLabelKustomization(rendered, lifecycle)
	if err != nil {
		return Result{}, err
	}
	if normalizeLabels {
		rendered, err = c.Kube.HelmWithKustomize(ctx, overrides, lifecycle, args...)
		if err != nil {
			return Result{}, fmt.Errorf("render RMS chart with Kubernetes-compatible labels: %w", err)
		}
		if err = validateManifest(rendered, req); err != nil {
			return Result{}, err
		}
		if _, pending, err := chartLabelKustomization(rendered, lifecycle); err != nil || pending {
			return Result{}, fmt.Errorf("RMS post-renderer did not normalize chart version labels")
		}
	}
	if err = validateLifecycle(rendered); err != nil {
		return Result{}, err
	}
	log.Info("Installing RMS release", "namespace", req.Namespace, "release", req.Release, "database_mode", req.DatabaseMode)
	if err = c.Kube.EnsureNamespace(ctx, req.Namespace); err != nil {
		return Result{}, err
	}
	if err = c.Kube.Apply(ctx, ownershipMarker(req.Namespace, req.Release)); err != nil {
		return Result{}, err
	}
	args = append([]string{"upgrade", "--install", req.Release, req.ChartPath, "--reset-values", "--no-hooks", "--wait", "--timeout", fmt.Sprintf("%ds", req.WaitTimeoutSeconds)}, chartArgs(req)...)
	if _, err = c.Kube.HelmWithKustomize(ctx, overrides, lifecycle, args...); err != nil {
		return Result{}, c.deploymentError(req.Namespace, fmt.Errorf("install RMS chart (ownership retained for retry): %w", err))
	}
	log.Info("Waiting for RMS rollout and TCP connectivity", "namespace", req.Namespace)
	if err = c.Kube.WaitDeployment(ctx, req.Namespace, "rms-api-server"); err != nil {
		return Result{}, c.deploymentError(req.Namespace, err)
	}
	service, err := c.Kube.Get(ctx, req.Namespace, "service", "rms-api-server")
	if err != nil {
		return Result{}, err
	}
	ip, _ := field(service, "spec", "clusterIP").(string)
	if net.ParseIP(ip) == nil {
		return Result{}, fmt.Errorf("RMS Service has no routable ClusterIP")
	}
	if err = c.waitForTCP(ctx, net.JoinHostPort(ip, "8801")); err != nil {
		return Result{}, c.deploymentError(req.Namespace, fmt.Errorf("RMS TCP endpoint is unavailable; deployment remains installed for retry: %w", err))
	}
	result.Executed = true
	return result, nil
}

func (c Client) destroyHelm(ctx context.Context, req DestroyRequest) (DestroyResult, error) {
	var err error
	req.Namespace, req.Release, req.WaitTimeoutSeconds, err = releaseDefaults(req.Namespace, req.Release, req.WaitTimeoutSeconds)
	if err != nil {
		return DestroyResult{}, err
	}
	if req.NICoNamespace == "" {
		req.NICoNamespace = "nico-system"
	}
	if !dnsName.MatchString(req.NICoNamespace) || len(req.NICoNamespace) > 63 {
		return DestroyResult{}, fmt.Errorf("invalid nico_namespace")
	}
	result := DestroyResult{Namespace: req.Namespace, Release: req.Release, DataRetained: true}
	if c.DryRun {
		return result, dante_exec.RecordActionEvent("uninstall DANTE RMS Helm release without hooks; retain data", map[string]any{"namespace": req.Namespace, "release": req.Release, "clients_detached": req.ClientsDetached})
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(req.WaitTimeoutSeconds)*time.Second)
	defer cancel()
	log.Info("Checking RMS removal ownership", "namespace", req.Namespace, "release", req.Release)
	present, owned, err := c.ownership(ctx, req.Namespace, req.Release)
	if err != nil {
		return DestroyResult{}, err
	}
	if present {
		if !req.ClientsDetached {
			if err := c.requireDetachedNICo(ctx, req.NICoNamespace); err != nil {
				return DestroyResult{}, err
			}
		}
		// Never execute chart uninstall hooks: some RMS versions drop the DB.
		log.Info("Uninstalling RMS; retaining namespace and persistent data", "namespace", req.Namespace, "release", req.Release)
		if _, err = c.Kube.Helm(ctx, nil, "uninstall", req.Release, "--namespace", req.Namespace, "--no-hooks", "--cascade", "foreground", "--wait", "--timeout", fmt.Sprintf("%ds", req.WaitTimeoutSeconds)); err != nil {
			return DestroyResult{}, fmt.Errorf("uninstall RMS release: %w", err)
		}
		result.Removed = true
		result.Executed = true
	}
	if present || owned {
		// Helm can purge its release record even when its deletion wait fails.
		// Retain ownership on retry until any remaining RMS Pods have stopped.
		live, err := c.hasLivePods(ctx, req.Namespace, "rms-api-server")
		if err != nil {
			return result, fmt.Errorf("verify RMS shutdown: %w", err)
		}
		if live {
			return result, fmt.Errorf("RMS Pods have not stopped; wait for shutdown before retrying removal")
		}
	}
	if owned {
		if err = c.Kube.Delete(ctx, req.Namespace, "configmap", markerName(req.Release)); err != nil {
			return result, err
		}
	}
	return result, nil
}

func (c Client) requireDetachedNICo(ctx context.Context, namespace string) error {
	nico, err := c.Kube.Get(ctx, namespace, "deployment", "nico-api")
	if err != nil {
		return err
	}
	if nico != nil && fmt.Sprint(field(nico, "spec", "replicas")) != "0" {
		return fmt.Errorf("NICo API is still running; stop its RMS callers or explicitly set clients_detached after detaching them")
	}
	// Scaling a Deployment to zero or deleting it does not mean its callers
	// have exited yet. Include terminating and orphaned Pods in this check.
	live, err := c.hasLivePods(ctx, namespace, "nico-api")
	if err != nil {
		return fmt.Errorf("verify NICo RMS callers have stopped: %w", err)
	}
	if live {
		return fmt.Errorf("NICo API Pods have not stopped; wait for caller termination before removing RMS")
	}
	return nil
}

func (c Client) hasLivePods(ctx context.Context, namespace, name string) (bool, error) {
	raw, err := c.Kube.Kubectl(ctx, nil, "get", "pods", "--namespace", namespace, "--output", "json")
	if err != nil {
		return false, err
	}
	var pods struct {
		Items *[]struct {
			Metadata struct {
				Name   string
				Labels map[string]string
			}
			Status struct{ Phase string }
		}
	}
	if err := json.Unmarshal(raw, &pods); err != nil || pods.Items == nil {
		return false, fmt.Errorf("invalid Pod list")
	}
	for _, pod := range *pods.Items {
		matches := pod.Metadata.Labels["app.kubernetes.io/name"] == name || pod.Metadata.Labels["app"] == name || strings.HasPrefix(pod.Metadata.Name, name+"-")
		if matches && pod.Status.Phase != "Succeeded" && pod.Status.Phase != "Failed" {
			return true, nil
		}
	}
	return false, nil
}
