// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"path"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/openapi_mock"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

const (
	// DefaultOpenAPIImage is the digest-pinned Swagger UI image used by the
	// infra-controller OpenAPI mock environment.
	DefaultOpenAPIImage = "swaggerapi/swagger-ui:v5.32.12@sha256:c6d205b1bb00c697ef55390d49aeddaecc13f672423ffc16ec2c3b602161ed18"
	openAPIOwnerLabel   = "com.nvidia.dante.component=nico-openapi"
)

// DeployOpenAPI starts an idempotent Swagger UI container on the remote NICo host.
func (c Client) DeployOpenAPI(req OpenAPIRequest) (OpenAPIResult, error) {
	if !c.remote {
		return OpenAPIResult{}, fmt.Errorf("NICo OpenAPI deployment requires a remote client")
	}
	req = normalizeOpenAPIRequest(req)
	if err := validateOpenAPIRequest(req); err != nil {
		return OpenAPIResult{}, err
	}
	assets, err := openapi_mock.LoadAssets()
	if err != nil {
		return OpenAPIResult{}, fmt.Errorf("load NICo OpenAPI mock assets: %w", err)
	}
	fixturesArchive, err := encodeOpenAPIAsset(assets.FixturesJSON)
	if err != nil {
		return OpenAPIResult{}, fmt.Errorf("compress NICo OpenAPI mock fixtures: %w", err)
	}

	specPath := req.SpecPath
	if !path.IsAbs(specPath) {
		specPath = path.Join(path.Clean(req.SourcePath), specPath)
	}
	endpoint := "http://" + net.JoinHostPort(req.BindHost, strconv.Itoa(req.Port))
	assetsPath := openAPIAssetsPath(req.ContainerName)
	assetsOwner := "nico-openapi:" + req.ContainerName
	script := fmt.Sprintf(`
name=%s
spec_path=%s
owner_label=%s
assets_path=%s
assets_owner=%s
if docker container inspect "${name}" >/dev/null 2>&1; then
  existing_owner="$(docker container inspect --format '{{ index .Config.Labels "com.nvidia.dante.component" }}' "${name}")"
  if [ "${existing_owner}" != "nico-openapi" ]; then
    echo "refusing to replace container ${name}: it is not owned by DANTE NICo OpenAPI" >&2
    exit 1
  fi
  docker rm -f "${name}" >/dev/null
fi
[ -f "${spec_path}" ] || { echo "NICo OpenAPI specification not found: ${spec_path}" >&2; exit 1; }
if [ -e "${assets_path}" ]; then
  existing_assets_owner="$(cat "${assets_path}/.dante-owner" 2>/dev/null || true)"
  if [ "${existing_assets_owner}" != "${assets_owner}" ]; then
    echo "refusing to replace OpenAPI assets ${assets_path}: they are not owned by DANTE NICo OpenAPI" >&2
    exit 1
  fi
  rm -rf -- "${assets_path}"
fi
install -d -m 0755 "${assets_path}"
printf '%%s' "${DANTE_NICO_OPENAPI_INDEX_HTML}" >"${assets_path}/index.html"
printf '%%s' "${DANTE_NICO_OPENAPI_PLUGIN_JS}" >"${assets_path}/mock-plugin.js"
printf '%%s' "${DANTE_NICO_OPENAPI_BOOTSTRAP_JS}" >"${assets_path}/mock-bootstrap.js"
printf '%%s' "${DANTE_NICO_OPENAPI_FIXTURES_GZIP_BASE64}" | base64 --decode | gzip --decompress >"${assets_path}/mock-fixtures.json"
printf '%%s' "${DANTE_NICO_OPENAPI_OVERRIDES_JSON}" >"${assets_path}/mock-overrides.json"
printf '%%s\n' "${assets_owner}" >"${assets_path}/.dante-owner"
cleanup_assets=true
trap 'if [ "${cleanup_assets}" = true ] && [ "$(cat "${assets_path}/.dante-owner" 2>/dev/null || true)" = "${assets_owner}" ]; then rm -rf -- "${assets_path}"; fi' EXIT
docker run --rm -d \
  --name "${name}" \
  --label "${owner_label}" \
  -p %s:8080 \
  -e SWAGGER_JSON=/spec/spec.yaml \
  --mount type=bind,source="${spec_path}",target=/spec/spec.yaml,readonly \
  --mount type=bind,source="${assets_path}/index.html",target=/usr/share/nginx/html/index.html,readonly \
  --mount type=bind,source="${assets_path}/mock-plugin.js",target=/usr/share/nginx/html/mock-plugin.js,readonly \
  --mount type=bind,source="${assets_path}/mock-bootstrap.js",target=/usr/share/nginx/html/mock-bootstrap.js,readonly \
  --mount type=bind,source="${assets_path}/mock-fixtures.json",target=/spec/mock-fixtures.json,readonly \
  --mount type=bind,source="${assets_path}/mock-overrides.json",target=/spec/mock-overrides.json,readonly \
  %s >/dev/null
ready=false
for _ in $(seq 1 30); do
  if curl --fail --silent --show-error %s >/dev/null; then
    ready=true
    break
  fi
  sleep 1
done
[ "${ready}" = true ] || { docker logs "${name}" >&2 || true; exit 1; }
cleanup_assets=false
trap - EXIT
printf 'DANTE_NICO_OPENAPI_CONTAINER=%%s\n' "${name}"
printf 'DANTE_NICO_OPENAPI_ENDPOINT=%%s\n' %s
`, shellQuote(req.ContainerName), shellQuote(specPath), shellQuote(openAPIOwnerLabel), shellQuote(assetsPath), shellQuote(assetsOwner),
		shellQuote(net.JoinHostPort(req.BindHost, strconv.Itoa(req.Port))), shellQuote(req.Image),
		shellQuote(endpoint+"/"), shellQuote(endpoint))
	output, err := c.remoteScript(script, map[string]string{
		"DANTE_NICO_OPENAPI_INDEX_HTML":           assets.IndexHTML,
		"DANTE_NICO_OPENAPI_PLUGIN_JS":            assets.PluginJS,
		"DANTE_NICO_OPENAPI_BOOTSTRAP_JS":         assets.BootstrapJS,
		"DANTE_NICO_OPENAPI_FIXTURES_GZIP_BASE64": fixturesArchive,
		"DANTE_NICO_OPENAPI_OVERRIDES_JSON":       assets.OverridesJSON,
	})
	if err != nil {
		return OpenAPIResult{}, fmt.Errorf("deploy NICo OpenAPI UI on remote host: %w", err)
	}
	result := OpenAPIResult{
		ContainerName: remoteMarker(output, "DANTE_NICO_OPENAPI_CONTAINER"),
		Endpoint:      remoteMarker(output, "DANTE_NICO_OPENAPI_ENDPOINT"),
		SpecPath:      specPath,
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		result.ContainerName = req.ContainerName
		result.Endpoint = endpoint
	}
	return result, nil
}

// DestroyOpenAPI removes the DANTE-owned Swagger UI container and its staged mock assets.
func (c Client) DestroyOpenAPI(containerName string) (bool, error) {
	if !c.remote {
		return false, fmt.Errorf("NICo OpenAPI cleanup requires a remote client")
	}
	if err := validateOpenAPIContainerName(containerName); err != nil {
		return false, err
	}
	script := fmt.Sprintf(`
name=%s
assets_path=%s
assets_owner=%s
removed=false
if docker container inspect "${name}" >/dev/null 2>&1; then
  existing_owner="$(docker container inspect --format '{{ index .Config.Labels "com.nvidia.dante.component" }}' "${name}")"
  if [ "${existing_owner}" != "nico-openapi" ]; then
    echo "refusing to remove container ${name}: it is not owned by DANTE NICo OpenAPI" >&2
    exit 1
  fi
  docker rm -f "${name}" >/dev/null
  removed=true
fi
if [ -e "${assets_path}" ]; then
  existing_assets_owner="$(cat "${assets_path}/.dante-owner" 2>/dev/null || true)"
  if [ "${existing_assets_owner}" != "${assets_owner}" ]; then
    echo "refusing to remove OpenAPI assets ${assets_path}: they are not owned by DANTE NICo OpenAPI" >&2
    exit 1
  fi
  rm -rf -- "${assets_path}"
fi
printf 'DANTE_NICO_OPENAPI_REMOVED=%%s\n' "${removed}"
`, shellQuote(containerName), shellQuote(openAPIAssetsPath(containerName)), shellQuote("nico-openapi:"+containerName))
	output, err := c.remoteScript(script, nil)
	if err != nil {
		return false, fmt.Errorf("destroy NICo OpenAPI UI on remote host: %w", err)
	}
	return remoteMarker(output, "DANTE_NICO_OPENAPI_REMOVED") == "true" || dante_exec.DefaultExecMode == "dry-run", nil
}

func normalizeOpenAPIRequest(req OpenAPIRequest) OpenAPIRequest {
	if strings.TrimSpace(req.SpecPath) == "" {
		req.SpecPath = "rest-api/openapi/spec.yaml"
	}
	if strings.TrimSpace(req.ContainerName) == "" {
		req.ContainerName = "dante-nico-openapi"
	}
	if strings.TrimSpace(req.Image) == "" {
		req.Image = DefaultOpenAPIImage
	}
	if strings.TrimSpace(req.BindHost) == "" {
		req.BindHost = "127.0.0.1"
	}
	if req.Port == 0 {
		req.Port = 8091
	}
	return req
}

func validateOpenAPIRequest(req OpenAPIRequest) error {
	if strings.TrimSpace(req.SourcePath) == "" && !path.IsAbs(req.SpecPath) {
		return fmt.Errorf("source path is required when the OpenAPI specification path is relative")
	}
	if err := validateOpenAPIContainerName(req.ContainerName); err != nil {
		return err
	}
	if strings.TrimSpace(req.Image) == "" || strings.ContainsAny(req.Image, " \t\r\n") {
		return fmt.Errorf("OpenAPI image must be a non-empty reference without whitespace")
	}
	if req.BindHost != "127.0.0.1" && req.BindHost != "0.0.0.0" {
		return fmt.Errorf("OpenAPI bind host must be 127.0.0.1 or 0.0.0.0")
	}
	if req.Port < 1 || req.Port > 65535 {
		return fmt.Errorf("OpenAPI port must be between 1 and 65535")
	}
	return nil
}

func validateOpenAPIContainerName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t\r\n/") {
		return fmt.Errorf("OpenAPI container name must be non-empty and contain no whitespace or slashes")
	}
	return nil
}

func openAPIAssetsPath(containerName string) string {
	sum := sha256.Sum256([]byte(containerName))
	return "/tmp/dante-nico-openapi-assets-" + hex.EncodeToString(sum[:8])
}

func encodeOpenAPIAsset(value string) (string, error) {
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write([]byte(value)); err != nil {
		return "", fmt.Errorf("write gzip stream: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("close gzip stream: %w", err)
	}
	return base64.StdEncoding.EncodeToString(compressed.Bytes()), nil
}
