// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/json"
	"fmt"
	"regexp"

	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

// WithHelperPodImage scopes helper image selection to this client, including
// credential checks repeated by a Helm deployment's preflight retry.
func (c Client) WithHelperPodImage(selection nicotypes.HelperPodImage) Client {
	c.helperPodImage = selection
	return c
}

var helperImagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/@:+-]*$`)
var helperSecretPattern = regexp.MustCompile(`^[a-z0-9](?:[-a-z0-9]*[a-z0-9])?(?:\.[a-z0-9](?:[-a-z0-9]*[a-z0-9])?)*$`)

// HelperPodEnvironment validates selected values before any script executes.
// JSON carries pull-secret names into kubectl overrides and YAML Pod manifests.
func (c Client) HelperPodEnvironment(defaultImage string, environment map[string]string) (map[string]string, error) {
	image := c.helperPodImage.Image
	if image == "" {
		image = defaultImage
	}
	if !helperImagePattern.MatchString(image) {
		return nil, fmt.Errorf("invalid helper Pod image reference")
	}
	secret := c.helperPodImage.PullSecretName
	if secret != "" && (len(secret) > 253 || !helperSecretPattern.MatchString(secret)) {
		return nil, fmt.Errorf("invalid helper Pod pull secret name")
	}
	secrets := []map[string]string{}
	spec := map[string]any{}
	if secret != "" {
		secrets = append(secrets, map[string]string{"name": secret})
		spec["imagePullSecrets"] = secrets
	}
	overrides, err := json.Marshal(map[string]any{"apiVersion": "v1", "spec": spec})
	if err != nil {
		return nil, err
	}
	secretJSON, err := json.Marshal(secrets)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(environment)+4)
	for key, value := range environment {
		result[key] = value
	}
	result["DANTE_HELPER_IMAGE"] = image
	result["DANTE_HELPER_PULL_SECRET_NAME"] = secret
	result["DANTE_HELPER_PULL_SECRETS_JSON"] = string(secretJSON)
	result["DANTE_HELPER_POD_OVERRIDES"] = string(overrides)
	return result, nil
}

// HelperPodShell verifies an explicitly selected existing secret in the actual
// Pod namespace. It neither reads credential contents nor changes service accounts.
const HelperPodShell = `
export DANTE_HELPER_IMAGE DANTE_HELPER_POD_OVERRIDES DANTE_HELPER_PULL_SECRET_NAME
dante_check_helper_pull_secret() {
  [ -n "${DANTE_HELPER_PULL_SECRET_NAME:-}" ] || return 0
  local secret_type
  secret_type=$(microk8s kubectl -n "$1" get secret "$DANTE_HELPER_PULL_SECRET_NAME" -o jsonpath='{.type}') || return 1
  case "$secret_type" in
    kubernetes.io/dockerconfigjson|kubernetes.io/dockercfg) return 0 ;;
    *) echo "helper Pod requires an image pull secret in namespace $1" >&2; return 1 ;;
  esac
}
`
