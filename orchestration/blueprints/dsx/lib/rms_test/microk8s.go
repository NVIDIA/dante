// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

const microK8sJobName = "rms-tests"

var kubernetesLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
var registryDigest = regexp.MustCompile(`^localhost:32000/[a-z0-9-]+@sha256:[0-9a-f]{64}$`)

// MicroK8sPublishRequest selects the local sources for test images.
type MicroK8sPublishRequest struct {
	ImageRegistry    cachetypes.Config
	Platform         string
	RuntimeDir       string
	DanteSourcePath  string
	DeviceSourcePath string
	DeviceRevision   string
	Timeout          time.Duration
}

// MicroK8sPublishResult records the exact images used by validation.
type MicroK8sPublishResult struct {
	Executed       bool
	Published      bool
	RuntimeSHA256  string
	DeviceRevision string
	DeviceImage    string
	RunnerImage    string
}

// MicroK8sRequest selects pre-published images for one test Job.
type MicroK8sRequest struct {
	Request
	RuntimeSHA256  string
	DeviceRevision string
	RMSImage       string
	DeviceImage    string
	RunnerImage    string
	Namespace      string
}

type microK8sRemote interface {
	Run(string, map[string]string) ([]byte, error)
	Input(string, []byte) ([]byte, error)
	Stream(string, io.Reader) ([]byte, error)
}

type microK8sSSHRemote struct{ client dante_ssh.Client }

func (r microK8sSSHRemote) Run(script string, env map[string]string) ([]byte, error) {
	return dante_ssh.RunScriptStreamingWithEnv(r.client, script, env)
}

func (r microK8sSSHRemote) Input(command string, input []byte) ([]byte, error) {
	return dante_ssh.RunCommandStreamingInput(r.client, command, input)
}

func (r microK8sSSHRemote) Stream(command string, input io.Reader) ([]byte, error) {
	return dante_ssh.RunCommandStreamingReader(r.client, command, input)
}

// MicroK8sClient runs the RMS procedure in a fresh Kubernetes Job.
type MicroK8sClient struct{ remote microK8sRemote }

func NewMicroK8sClient(client dante_ssh.Client) MicroK8sClient {
	return MicroK8sClient{remote: microK8sSSHRemote{client: client}}
}

// Destroy removes only the DANTE-owned test Job and configuration in a namespace.
func (c MicroK8sClient) Destroy(namespace string) (DestroyResult, error) {
	result := DestroyResult{ProjectName: namespace}
	if !kubernetesLabel.MatchString(namespace) || len(namespace) > 63 {
		return result, fmt.Errorf("RMS test namespace must be a Kubernetes DNS label")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("destroy RMS MicroK8s tests", map[string]interface{}{
			"namespace": namespace, "job": microK8sJobName,
		}); err != nil {
			return result, err
		}
		return result, nil
	}
	_, err := c.remote.Run(microK8sDestroyScript, map[string]string{"RMS_TEST_NAMESPACE": namespace})
	result.Executed = true
	result.Destroyed = err == nil
	if err != nil {
		return result, fmt.Errorf("destroy RMS test Job: %w", err)
	}
	return result, nil
}

// Publish builds test images and publishes their immutable digests to MicroK8s.
func (c MicroK8sClient) Publish(ctx context.Context, req MicroK8sPublishRequest) (MicroK8sPublishResult, error) {
	result := MicroK8sPublishResult{}
	if dante_exec.DefaultExecMode == "dry-run" {
		err := dante_exec.RecordActionEvent("publish RMS MicroK8s test images", map[string]interface{}{
			"device_revision": req.DeviceRevision,
		})
		return result, err
	}
	if req.ImageRegistry.Enabled() {
		return c.publishCachedImages(ctx, req)
	}
	if req.RuntimeDir == "" || req.DanteSourcePath == "" || req.DeviceSourcePath == "" || req.DeviceRevision == "" {
		return result, fmt.Errorf("runtime, DANTE source, device source, and device revision are required")
	}
	ctx, cancel := context.WithTimeout(ctx, durationOrDefault(req.Timeout, 4*time.Hour))
	defer cancel()
	deviceRevision, err := validateCheckout(ctx, "device environment", req.DeviceSourcePath, req.DeviceRevision)
	if err != nil {
		return result, err
	}
	req.DeviceRevision = deviceRevision
	runtime, digest, err := stageRuntime(Request{RuntimeDir: req.RuntimeDir})
	if err != nil {
		return result, err
	}
	result.RuntimeSHA256 = digest
	result.DeviceRevision = deviceRevision
	deviceTag := "localhost:32000/dante-rms-device:" + deviceRevision[:12] + "-" + digest[:12]
	runnerTag := "localhost:32000/dante-rms-test-runner:" + digest[:12]
	result.Executed = true
	log.Notice("Building RMS test device image", "revision", deviceRevision)
	if err := prepareMicroK8sImage(ctx, req, runtime, deviceTag, "rms-test-device-environment"); err != nil {
		return result, err
	}
	log.Notice("Building RMS test runner image", "runtime_sha256", digest)
	if err := prepareMicroK8sImage(ctx, req, runtime, runnerTag, "rms-test-runner"); err != nil {
		return result, err
	}
	result.DeviceImage, err = c.publishImage(ctx, deviceTag)
	if err != nil {
		return result, err
	}
	result.RunnerImage, err = c.publishImage(ctx, runnerTag)
	if err != nil {
		return result, err
	}
	result.Published = true
	return result, nil
}

func durationOrDefault(duration, fallback time.Duration) time.Duration {
	if duration > 0 {
		return duration
	}
	return fallback
}

// Run launches a fresh Job from published images and reports every test step.
func (c MicroK8sClient) Run(_ context.Context, req MicroK8sRequest) (Result, error) {
	result := newRunResult(req.Request)
	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("run RMS MicroK8s tests", map[string]interface{}{
			"namespace": req.Namespace, "job": microK8sJobName,
		}); err != nil {
			return result, err
		}
		return result, nil
	}
	if err := validateMicroK8sRequest(req); err != nil {
		return result, err
	}

	runtime, digest, err := stageRuntime(req.Request)
	if err != nil {
		return result, err
	}
	if digest != req.RuntimeSHA256 {
		return result, fmt.Errorf("RMS test runtime changed since deploy-rms-tests; rerun deployment")
	}
	result.RuntimeSHA256 = digest
	result.RMSRevision = req.RMSRevision
	result.DeviceRevision = req.DeviceRevision
	result.RMSImage = req.RMSImage
	result.DeviceImage = req.DeviceImage
	result.RunnerImage = req.RunnerImage
	result.ProcedureSHA256, err = fileSHA256(filepath.Join(runtime, procedurePath))
	if err != nil {
		return result, err
	}
	result.ConfigSHA256, err = fileSHA256(filepath.Join(runtime, runtimeConfigPath))
	if err != nil {
		return result, err
	}
	result.TestGroups, result.TotalProcedureSections, err = loadProcedureTestGroups(filepath.Join(runtime, procedurePath), req.TestGroup)
	if err != nil {
		return result, err
	}
	summarizeTestGroups(&result)
	logTestGroupPlan(result.TestGroups)
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return result, fmt.Errorf("create RMS test output directory: %w", err)
	}

	manifest, err := microK8sManifest(req, runtime)
	if err != nil {
		return result, err
	}
	if _, err := c.remote.Run(microK8sResetScript, map[string]string{"RMS_TEST_NAMESPACE": req.Namespace}); err != nil {
		return result, fmt.Errorf("remove prior RMS test Job: %w", err)
	}
	if _, err := c.remote.Input("microk8s kubectl apply -f -", manifest); err != nil {
		return result, fmt.Errorf("apply RMS test Job: %w", err)
	}
	result.Executed = true
	output, runErr := c.remote.Run(microK8sWatchScript, map[string]string{
		"RMS_TEST_NAMESPACE":       req.Namespace,
		"RMS_TEST_TIMEOUT_SECONDS": fmt.Sprint(int(requestTimeout(req.Request, 4*time.Hour).Seconds())),
	})
	if err := os.WriteFile(result.ComposeLog, output, 0o644); err != nil {
		return result, fmt.Errorf("write RMS test log: %w", err)
	}
	var reportErr error
	if err := applyTestLog(result.TestGroups, result.ComposeLog); err != nil {
		reportErr = fmt.Errorf("parse RMS test results: %w", err)
	}
	summarizeTestGroups(&result)
	logTestGroupResults(result.TestGroups)
	if runErr != nil || reportErr != nil {
		diagnostics, _ := c.remote.Run(microK8sDiagnosticsScript, map[string]string{"RMS_TEST_NAMESPACE": req.Namespace})
		_ = os.WriteFile(result.DiagnosticsLog, diagnostics, 0o644)
	}
	result.Passed = runErr == nil && reportErr == nil && result.FailedTests == 0 && result.NotRunTests == 0
	if !result.Passed {
		failure := errors.Join(runErr, reportErr)
		if failure == nil {
			failure = fmt.Errorf("%d failed steps and %d unreported steps", result.FailedTests, result.NotRunTests)
		}
		return result, fmt.Errorf("RMS MicroK8s tests failed: %w", failure)
	}
	return result, nil
}

func validateMicroK8sRequest(req MicroK8sRequest) error {
	if req.RMSPath == "" {
		req.RMSPath = "remote"
	}
	if err := validateRequest(req.Request); err != nil {
		return err
	}
	if !kubernetesLabel.MatchString(req.Namespace) || len(req.Namespace) > 63 {
		return fmt.Errorf("RMS test namespace must be a Kubernetes DNS label")
	}
	if !registryDigest.MatchString(req.RMSImage) {
		return fmt.Errorf("RMS image must be a pinned MicroK8s registry digest")
	}
	if !registryDigest.MatchString(req.DeviceImage) || !registryDigest.MatchString(req.RunnerImage) {
		return fmt.Errorf("device and runner images must be pinned MicroK8s registry digests")
	}
	if req.RuntimeSHA256 == "" || req.DeviceRevision == "" {
		return fmt.Errorf("runtime digest and device revision are required")
	}
	return nil
}

func buildDeviceImage(ctx context.Context, req MicroK8sPublishRequest, runtime, tag string) error {
	platform := req.Platform
	if platform == "" {
		platform = "linux/arm64"
	}
	inspect := dante_exec.CommandContext(ctx, "docker", "image", "inspect", tag, "--format", "{{index .Config.Labels \"org.opencontainers.image.revision\"}} {{.Os}}/{{.Architecture}}")
	if output, err := inspect.Output(); err == nil && strings.TrimSpace(string(output)) == req.DeviceRevision+" "+platform {
		return nil
	}

	args := []string{"build", "--platform", platform, "--ssh", "default", "--build-arg", "SOURCE_REVISION=" + req.DeviceRevision,
		"-f", filepath.Join(runtime, "docker", "Dockerfile.device-environment"), "-t", tag, req.DeviceSourcePath}
	output, err := dante_exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("build device environment image: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func buildRunnerImage(ctx context.Context, req MicroK8sPublishRequest, runtime, tag string) error {
	buildContext, err := os.MkdirTemp("", "dante-rms-runner-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(buildContext)
	binary := filepath.Join(buildContext, "rms-test-runner")
	build := dante_exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/rms-test-runner")
	build.Dir = req.DanteSourcePath
	platform := req.Platform
	if platform == "" {
		platform = "linux/arm64"
	}
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+strings.TrimPrefix(platform, "linux/"))
	if output, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build RMS test runner: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if err := copyRuntime(runtime, filepath.Join(buildContext, "automation")); err != nil {
		return err
	}
	buildImage := dante_exec.CommandContext(ctx, "docker", "build", "--platform", platform, "-f", filepath.Join(runtime, "docker", "Dockerfile.runner"), "-t", tag, buildContext)
	if output, err := buildImage.CombinedOutput(); err != nil {
		return fmt.Errorf("build RMS test runner image: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func copyRuntime(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("runtime contains non-regular file %s", path)
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			_ = input.Close()
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			_ = input.Close()
			return err
		}
		_, copyErr := io.Copy(output, input)
		closeErr := output.Close()
		return errors.Join(copyErr, closeErr, input.Close())
	})
}

func (c MicroK8sClient) publishImage(ctx context.Context, tag string) (string, error) {
	archive, err := os.CreateTemp("", "dante-rms-image-*.tar")
	if err != nil {
		return "", err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	save := dante_exec.CommandContext(ctx, "docker", "save", tag)
	save.Stdout = archive
	var saveErrors bytes.Buffer
	save.Stderr = &saveErrors
	if err := save.Run(); err != nil {
		return "", fmt.Errorf("save RMS test image %s: %w: %s", tag, err, strings.TrimSpace(saveErrors.String()))
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if _, err := c.remote.Stream("docker load", archive); err != nil {
		return "", fmt.Errorf("transfer RMS test image %s: %w", tag, err)
	}
	output, err := c.remote.Run(microK8sPushScript, map[string]string{"RMS_TEST_IMAGE_TAG": tag})
	if err != nil {
		return "", fmt.Errorf("publish RMS test image %s: %w", tag, err)
	}
	for _, line := range strings.Split(string(output), "\n") {
		if image, found := strings.CutPrefix(line, "DANTE_RMS_TEST_IMAGE="); found && registryDigest.MatchString(strings.TrimSpace(image)) {
			return strings.TrimSpace(image), nil
		}
	}
	return "", fmt.Errorf("registry did not report a pinned digest for %s", tag)
}

const microK8sPushScript = `set -euo pipefail
docker push "$RMS_TEST_IMAGE_TAG"
repository="${RMS_TEST_IMAGE_TAG%:*}"
image="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$RMS_TEST_IMAGE_TAG" | awk -v prefix="$repository@sha256:" 'index($0,prefix)==1 { print; exit }')"
printf 'DANTE_RMS_TEST_IMAGE=%s\n' "$image"
`

const microK8sResetScript = `set -euo pipefail
microk8s kubectl create namespace "$RMS_TEST_NAMESPACE" --dry-run=client -o yaml | microk8s kubectl apply -f -
microk8s kubectl -n "$RMS_TEST_NAMESPACE" delete job rms-tests --ignore-not-found --wait=true
`

const microK8sDestroyScript = `set -euo pipefail
if microk8s kubectl get namespace "$RMS_TEST_NAMESPACE" >/dev/null 2>&1; then
  microk8s kubectl -n "$RMS_TEST_NAMESPACE" delete job rms-tests --ignore-not-found --wait=true
  microk8s kubectl -n "$RMS_TEST_NAMESPACE" delete configmap rms-test-config --ignore-not-found
fi
`

const microK8sWatchScript = `set -euo pipefail
deadline=$((SECONDS + RMS_TEST_TIMEOUT_SECONDS))
while [ "$SECONDS" -lt "$deadline" ]; do
  pod="$(microk8s kubectl -n "$RMS_TEST_NAMESPACE" get pods -l job-name=rms-tests -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
  if [ -n "$pod" ]; then
    started="$(microk8s kubectl -n "$RMS_TEST_NAMESPACE" get pod "$pod" -o jsonpath='{.status.containerStatuses[?(@.name=="rms-test-runner")].state.running.startedAt}' 2>/dev/null || true)"
    terminated="$(microk8s kubectl -n "$RMS_TEST_NAMESPACE" get pod "$pod" -o jsonpath='{.status.containerStatuses[?(@.name=="rms-test-runner")].state.terminated.exitCode}' 2>/dev/null || true)"
    if [ -n "$started" ] || [ -n "$terminated" ]; then
      microk8s kubectl -n "$RMS_TEST_NAMESPACE" logs -f "$pod" -c rms-test-runner || true
      exit_code="$(microk8s kubectl -n "$RMS_TEST_NAMESPACE" get pod "$pod" -o jsonpath='{.status.containerStatuses[?(@.name=="rms-test-runner")].state.terminated.exitCode}')"
      [ "$exit_code" = 0 ]
      exit
    fi
    failed="$(microk8s kubectl -n "$RMS_TEST_NAMESPACE" get pod "$pod" -o jsonpath='{range .status.initContainerStatuses[*]}{.name}:{.state.terminated.exitCode}{" "}{end}' 2>/dev/null || true)"
    case "$failed" in *:1*|*:2*|*:3*|*:4*|*:5*|*:6*|*:7*|*:8*|*:9*) echo "RMS test setup failed: $failed" >&2; exit 1;; esac
  fi
  sleep 5
done
echo 'RMS test Job timed out before the runner started' >&2
exit 1
`

const microK8sDiagnosticsScript = `set +e
microk8s kubectl -n "$RMS_TEST_NAMESPACE" get job,pods -l job-name=rms-tests -o wide
microk8s kubectl -n "$RMS_TEST_NAMESPACE" describe job rms-tests
pod="$(microk8s kubectl -n "$RMS_TEST_NAMESPACE" get pods -l job-name=rms-tests -o jsonpath='{.items[0].metadata.name}' 2>/dev/null)"
if [ -n "$pod" ]; then
  microk8s kubectl -n "$RMS_TEST_NAMESPACE" describe pod "$pod"
  for container in device-environment deploy-device-environment tls-setup seed-selected-rack rms-primary rms-secure-switch rms-test-runner; do
    microk8s kubectl -n "$RMS_TEST_NAMESPACE" logs "$pod" -c "$container" --tail=300 2>&1
  done
fi
`

func microK8sManifest(req MicroK8sRequest, runtime string) ([]byte, error) {
	primary, err := os.ReadFile(filepath.Join(runtime, "docker", "rms-primary.toml"))
	if err != nil {
		return nil, err
	}
	secure, err := os.ReadFile(filepath.Join(runtime, "docker", "rms-secure-switch.toml"))
	if err != nil {
		return nil, err
	}
	labels := map[string]string{"app.kubernetes.io/name": microK8sJobName, "app.kubernetes.io/managed-by": "dante"}
	mount := func(name, path string) map[string]any { return map[string]any{"name": name, "mountPath": path} }
	volume := func(name string) map[string]any { return map[string]any{"name": name, "emptyDir": map[string]any{}} }
	setup := func(name, script string, args ...string) map[string]any {
		return map[string]any{"name": name, "image": req.RunnerImage, "imagePullPolicy": "Always", "command": append([]string{"/bin/bash", "/automation/scripts/" + script}, args...)}
	}
	device := map[string]any{
		"name": "device-environment", "image": req.DeviceImage, "imagePullPolicy": "Always",
		"restartPolicy": "Always", "args": []string{"--db-mode", "memory"},
		"securityContext": map[string]any{"runAsUser": 0, "capabilities": map[string]any{"add": []string{"NET_ADMIN", "NET_BIND_SERVICE"}}},
		"startupProbe":    map[string]any{"httpGet": map[string]any{"path": "/api/v1/health", "port": 8088}, "periodSeconds": 2, "failureThreshold": 600},
	}
	tls := setup("tls-setup", "generate-switch-tls.sh", "/switch-tls", "rms-switch.example.com")
	tls["volumeMounts"] = []any{mount("switch-tls", "/switch-tls")}
	rms := func(name, configKey string, port int, firmwareName, firmwarePath string) map[string]any {
		return map[string]any{
			"name": name, "image": req.RMSImage, "imagePullPolicy": "Always", "restartPolicy": "Always",
			"args":         []string{"--config", "/etc/rms/config.toml"},
			"env":          []any{map[string]any{"name": "RMS_ALLOW_INSECURE", "value": "1"}},
			"startupProbe": map[string]any{"tcpSocket": map[string]any{"port": port}, "periodSeconds": 5, "failureThreshold": 120},
			"volumeMounts": []any{
				map[string]any{"name": "rms-config", "mountPath": "/etc/rms/config.toml", "subPath": configKey, "readOnly": true},
				mount(firmwareName, firmwarePath),
			},
		}
	}
	primaryRMS := rms("rms-primary", "rms-primary.toml", 8801, "primary-firmware", "/var/lib/rack-management/firmware")
	primaryRMS["volumeMounts"] = append(primaryRMS["volumeMounts"].([]any), mount("outside-firmware", "/tmp/rms-test-outside-firmware"))
	secureRMS := rms("rms-secure-switch", "rms-secure-switch.toml", 8802, "secure-firmware", "/var/lib/rack-management/secure-switch-firmware")
	secureRMS["volumeMounts"] = append(secureRMS["volumeMounts"].([]any), map[string]any{"name": "switch-tls", "mountPath": "/switch-tls", "readOnly": true})
	runnerEnv := map[string]string{
		"RMS_TEST_GROUP": req.TestGroup, "RMS_TEST_STATE_DIR": "/var/lib/rms-tests",
		"RMS_TEST_ARTIFACT_ADVERTISE_HOST": "127.0.0.1", "RMS_TEST_ARTIFACT_BIND_ADDRESS": "127.0.0.1",
		"RMS_TEST_FIRMWARE_JOB_POLL_INTERVAL_MILLIS": "250", "RMS_TEST_OUTSIDE_FIRMWARE_DIR": "/tmp/rms-test-outside-firmware",
		"RMS_TEST_RACK_FAMILY": "vr_nvl72", "RMS_TEST_RACK_ID": req.RackID, "RMS_TEST_RACK_LABEL": req.RackLabel,
		"RMS_TEST_RACK_NAME": req.RackName, "RMS_TEST_RACK_PROFILE": req.RackProfile,
		"RMS_TEST_READINESS_TIMEOUT_SECONDS": "1200", "RMS_TEST_RMS_FIRMWARE_DIR": "/var/lib/rack-management/firmware",
		"RMS_TEST_RMS_TARGET": "127.0.0.1:8801", "RMS_TEST_SECURE_SWITCH_FIRMWARE_DIR": "/var/lib/rack-management/secure-switch-firmware",
		"RMS_TEST_SECURE_SWITCH_RMS_TARGET": "127.0.0.1:8802", "RMS_TEST_SWITCH_TLS_DOMAIN": "rms-switch.example.com",
		"RMS_TEST_SWITCH_TLS_ROOT": "/switch-tls/runner",
	}
	envNames := make([]string, 0, len(runnerEnv))
	for name := range runnerEnv {
		envNames = append(envNames, name)
	}
	sort.Strings(envNames)
	env := make([]any, 0, len(envNames))
	for _, name := range envNames {
		env = append(env, map[string]any{"name": name, "value": runnerEnv[name]})
	}
	items := []any{
		map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": req.Namespace}},
		map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": "rms-test-config", "namespace": req.Namespace}, "data": map[string]string{"rms-primary.toml": string(primary), "rms-secure-switch.toml": string(secure)}},
		map[string]any{
			"apiVersion": "batch/v1", "kind": "Job", "metadata": map[string]any{"name": microK8sJobName, "namespace": req.Namespace, "labels": labels},
			"spec": map[string]any{"backoffLimit": 0, "activeDeadlineSeconds": int(requestTimeout(req.Request, 4*time.Hour).Seconds()),
				"template": map[string]any{"metadata": map[string]any{"labels": labels}, "spec": map[string]any{
					"restartPolicy": "Never",
					"initContainers": []any{device,
						setup("deploy-device-environment", "deploy-device-environment.sh", "/automation/configs/vr_nvl72_42_racks.json"),
						tls,
						setup("seed-selected-rack", "seed-selected-rack.sh", "/automation/configs/rack-manifest.json", fmt.Sprint(req.RackIndex)),
						primaryRMS, secureRMS,
					},
					"containers": []any{map[string]any{
						"name": "rms-test-runner", "image": req.RunnerImage, "imagePullPolicy": "Always",
						"args": []string{"--procedure", "/automation/" + procedurePath}, "env": env,
						"volumeMounts": []any{mount("outside-firmware", "/tmp/rms-test-outside-firmware"),
							mount("primary-firmware", "/var/lib/rack-management/firmware"), mount("secure-firmware", "/var/lib/rack-management/secure-switch-firmware"),
							mount("runner-state", "/var/lib/rms-tests"), map[string]any{"name": "switch-tls", "mountPath": "/switch-tls", "readOnly": true}},
					}},
					"volumes": []any{volume("outside-firmware"), volume("primary-firmware"), volume("secure-firmware"), volume("runner-state"), volume("switch-tls"),
						map[string]any{"name": "rms-config", "configMap": map[string]any{"name": "rms-test-config"}}},
				}},
			},
		},
	}
	return json.Marshal(map[string]any{"apiVersion": "v1", "kind": "List", "items": items})
}
