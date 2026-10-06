// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package chartcache shares chart publication and strict registry fallback
// between local builders, SSH hosts and upstream Helm installers.
package chartcache

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

//go:embed assets/chart-cache.py
var helper string

type Chart struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	SourceVersion string `json:"source_version,omitempty"`
	SourceDigest  string `json:"source_digest,omitempty"`
}

type operationResult struct {
	Chart
	Path      string `json:"path"`
	Found     bool   `json:"found"`
	Reference string `json:"reference"`
}

// UpstreamHTTPError identifies a failed original chart download, separately
// from destination-registry authentication, transport or integrity failures.
type UpstreamHTTPError struct {
	StatusCode int
	Host       string
	cause      error
}

func (e *UpstreamHTTPError) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return fmt.Sprintf("upstream chart download failed with HTTP %d from %s", e.StatusCode, e.Host)
}
func (e *UpstreamHTTPError) Unwrap() error { return e.cause }

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

// WrapScript scopes a Helm/Helmfile interceptor to one operation. Keys travel
// separately as environment data, then in a private temporary Helm credential
// file, never in a script or command argument. Existing script traps remain
// confined to its subshell.
func WrapScript(script string, config types.Config) (string, map[string]string, error) {
	return wrapScript(script, config, false)
}

func wrapScript(script string, config types.Config, force bool) (string, map[string]string, error) {
	if err := config.Validate(); err != nil {
		return "", nil, err
	}
	if !force && !config.IsEnabled() {
		return script, nil, nil
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return "", nil, err
	}
	env := map[string]string{}
	if config.IsEnabled() && config.UsesNVCR() && config.NGCAPIKey != "" {
		env["DANTE_CHART_NGC_KEY"] = config.NGCAPIKey
	}
	if len(config.SourceCredentials) != 0 {
		credentials, err := json.Marshal(config.SourceCredentials)
		if err != nil {
			return "", nil, err
		}
		env["DANTE_CHART_SOURCE_KEYS"] = string(credentials)
	}
	wrapped := `set +x
set -eu
dante_chart_original_umask=$(umask)
umask 077
dante_chart_work=$(mktemp -d "${TMPDIR:-/tmp}/dante-charts.XXXXXXXX")
trap 'rm -rf -- "$dante_chart_work"' EXIT
trap 'exit 1' HUP INT TERM
export DANTE_CHART_WORK="$dante_chart_work"
export DANTE_CHART_HELPER="$dante_chart_work/chart-cache.py"
cat > "$DANTE_CHART_HELPER" <<'DANTE_CHART_HELPER_PY'
` + helper + `
DANTE_CHART_HELPER_PY
export DANTE_CHART_CONFIG=` + quote(string(raw)) + `
if [ -z "${DANTE_CHART_REAL_HELM:-}" ] && [ -z "${DANTE_CHART_REAL_HELM_JSON:-}" ]; then
  export DANTE_CHART_REAL_HELM="$(command -v helm)"
fi
mkdir -p "$dante_chart_work/bin"
cat > "$dante_chart_work/bin/helm" <<'DANTE_CHART_HELM_WRAPPER'
#!/bin/sh
exec python3 "$DANTE_CHART_HELPER" helm "$@"
DANTE_CHART_HELM_WRAPPER
chmod 700 "$dante_chart_work/bin/helm"
if [ -n "${DANTE_CHART_NGC_KEY:-}" ]; then
  python3 "$DANTE_CHART_HELPER" login
  export HELM_REGISTRY_CONFIG="$dante_chart_work/registry.json"
fi
if [ -n "${DANTE_CHART_SOURCE_KEYS:-}" ]; then
  python3 "$DANTE_CHART_HELPER" source-credentials
fi
unset DANTE_CHART_NGC_KEY DANTE_CHART_SOURCE_KEYS
export PATH="$dante_chart_work/bin:$PATH"
export HELMFILE_HELM_BINARY="$dante_chart_work/bin/helm"
umask "$dante_chart_original_umask"
(
` + script + `
)
`
	return wrapped, env, nil
}

// WrapStdin carries the credential in a one-line SSH stdin header while leaving
// all following bytes available for Helm values or the post-renderer.
func WrapStdin(script string, config types.Config, input []byte) (string, []byte, error) {
	wrapped, env, err := WrapScript(script, config)
	if err != nil {
		return "", nil, err
	}
	if !config.IsEnabled() {
		return script, input, nil
	}
	prefix := "set +x\nIFS= read -r DANTE_CHART_NGC_KEY\nexport DANTE_CHART_NGC_KEY\n"
	payload := append([]byte(env["DANTE_CHART_NGC_KEY"]+"\n"), input...)
	if keys := env["DANTE_CHART_SOURCE_KEYS"]; keys != "" {
		prefix += "IFS= read -r DANTE_CHART_SOURCE_KEYS\nexport DANTE_CHART_SOURCE_KEYS\n"
		payload = append([]byte(env["DANTE_CHART_NGC_KEY"]+"\n"+keys+"\n"), input...)
	}
	return prefix + wrapped, payload, nil
}

// HydrationCommand must run inside WrapScript, after acquiring a pristine
// source tree and before generating site values or applying deployment patches.
func HydrationCommand(root string) string {
	return `python3 "$DANTE_CHART_HELPER" hydrate ` + quote(root) + "\n"
}

func HydrateScript(root string, config types.Config) (string, map[string]string, error) {
	if !config.IsEnabled() {
		return ":\n", nil, nil
	}
	return WrapScript(HydrationCommand(root), config)
}

func operation(ctx context.Context, config types.Config, op string, args ...string) (operationResult, error) {
	var result operationResult
	if danteexec.DefaultExecMode == "dry-run" {
		return result, danteexec.RecordActionEvent("DSX chart "+op, map[string]any{"repository": config.Repository})
	}
	command := `python3 "$DANTE_CHART_HELPER" ` + quote(op)
	for _, arg := range args {
		command += " " + quote(arg)
	}
	script, env, err := wrapScript(command, config, true)
	if err != nil {
		return result, err
	}
	cmd := exec.CommandContext(ctx, "bash", "-c", script)
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		switch name {
		case "DANTE_CHART_NGC_KEY", "DANTE_CHART_SOURCE_KEYS", "NGC_LAUNCHLAYER_API_KEY", "NGC_EXCHANGE_API_KEY", "DSX_NVCR_KEY", "NGC_CLI_API_KEY", "NGC_PERSONAL_API_KEY", "DANTE_NGC_API_KEY":
			continue
		}
		cmd.Env = append(cmd.Env, item)
	}
	for name, value := range env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	RecordEvents(stderr.Bytes())
	if err != nil {
		// The helper reports only bounded credential-free diagnostics. Still
		// redact an operator key defensively before surfacing its error.
		message := strings.TrimSpace(stderr.String())
		if config.NGCAPIKey != "" {
			message = strings.ReplaceAll(message, config.NGCAPIKey, "[REDACTED]")
		}
		for _, key := range config.SourceCredentials {
			if key != "" {
				message = strings.ReplaceAll(message, key, "[REDACTED]")
			}
		}
		failure := fmt.Errorf("chart %s failed: %s: %w", op, message, err)
		var status struct {
			StatusCode int    `json:"upstream_http_status"`
			Host       string `json:"upstream_host"`
		}
		if op == "fetch" && json.Unmarshal(stdout.Bytes(), &status) == nil && status.StatusCode >= 400 && status.StatusCode <= 599 {
			return result, &UpstreamHTTPError{StatusCode: status.StatusCode, Host: status.Host, cause: failure}
		}
		return result, failure
	}
	if err = json.Unmarshal(stdout.Bytes(), &result); err != nil {
		return result, fmt.Errorf("invalid chart %s result", op)
	}
	return result, nil
}

// Metadata distinguishes source directories (content-addressed SemVer variant)
// from existing archives (their original published name and version).
func Metadata(ctx context.Context, path string) (Chart, error) {
	result, err := operation(ctx, types.Config{}, "metadata", path)
	return result.Chart, err
}

func Pull(ctx context.Context, config types.Config, name, version, destination string) (string, bool, error) {
	result, err := operation(ctx, config, "pull", name, version, destination)
	return result.Path, result.Found, err
}

func Publish(ctx context.Context, config types.Config, archive string) (string, error) {
	result, err := operation(ctx, config, "publish", archive)
	return result.Reference, err
}

func PackageSource(ctx context.Context, source, destination string) (string, Chart, error) {
	return PackageSourceWithRegistry(ctx, types.Config{}, source, destination)
}

func PackageSourceWithRegistry(ctx context.Context, config types.Config, source, destination string) (string, Chart, error) {
	result, err := operation(ctx, config, "package", source, destination)
	return result.Path, result.Chart, err
}

// PackageRelease builds a pristine source chart for an explicitly selected
// release version. Its original metadata and source revision remain recorded
// in annotations; normal unversioned source builds use PackageSource instead.
func PackageRelease(ctx context.Context, config types.Config, source, destination, version, repository, revision string) (string, Chart, error) {
	result, err := operation(ctx, config, "package-release", source, destination, version, repository, revision)
	return result.Path, result.Chart, err
}

// Fetch mirrors an existing upstream chart. HTTP repositories use
// "https://repository.example/path#chart-name"; OCI references are unchanged.
func Fetch(ctx context.Context, config types.Config, source, version, destination string) (string, error) {
	result, err := operation(ctx, config, "fetch", source, version, destination)
	return result.Path, err
}
