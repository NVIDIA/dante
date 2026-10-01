// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
)

type helmKustomizeRunner interface {
	RunHelmWithKustomize(context.Context, []byte, []byte, ...string) ([]byte, error)
}

type postRenderRunner struct {
	runner        Runner
	kustomization []byte
}

func (r postRenderRunner) Run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	runner, ok := r.runner.(helmKustomizeRunner)
	if !ok {
		return nil, fmt.Errorf("cluster runner does not support Helm post-rendering")
	}
	return runner.RunHelmWithKustomize(ctx, input, r.kustomization, args[1:]...)
}

// HelmWithKustomize applies a caller-owned Kustomization to Helm's manifests
// before installation. The Kustomization must reference resources.yaml. Values
// and rendered Secrets stay on stdin or in a private temporary directory;
// neither appears in command arguments, logs or task results.
func (c *Client) HelmWithKustomize(ctx context.Context, input, kustomization []byte, args ...string) ([]byte, error) {
	copy := *c
	copy.runner = postRenderRunner{runner: c.runner, kustomization: kustomization}
	return copy.Helm(ctx, input, args...)
}

func (r remoteRunner) RunHelmWithKustomize(ctx context.Context, input, kustomization []byte, args ...string) ([]byte, error) {
	command, err := helmKustomizeCommand(args, r.microk8s)
	if err != nil {
		return nil, err
	}
	// One newline-delimited header leaves the remaining stdin untouched for
	// Helm's --values -. It also keeps the overlay out of process arguments.
	payload := append([]byte(base64.StdEncoding.EncodeToString(kustomization)+"\n"), input...)
	command, payload, err = r.wrapChartCommand(command, payload, r.chartRegistry)
	if err != nil {
		return nil, err
	}
	return r.runCommand(ctx, payload, command, "helm", args[0])
}

func helmKustomizeCommand(args []string, microk8s bool) (string, error) {
	if len(args) == 0 || (args[0] != "template" && args[0] != "upgrade" && args[0] != "install") {
		return "", fmt.Errorf("Helm post-rendering requires template, upgrade or install")
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "--post-renderer") {
			return "", fmt.Errorf("Helm post-renderer is managed by the cluster client")
		}
	}
	helm, err := clusterCommandLine(append([]string{"helm"}, args...), microk8s)
	if err != nil {
		return "", err
	}
	kubectl, err := clusterCommandLine([]string{"kubectl", "kustomize"}, microk8s)
	if err != nil {
		return "", err
	}
	renderer := "#!/bin/sh\nset -eu\ndante_render_dir=$(dirname \"$0\")\ncat > \"$dante_render_dir/resources.yaml\"\n" + kubectl + " \"$dante_render_dir\"\n"
	quotedRenderer, err := quoteArg(renderer)
	if err != nil {
		return "", err
	}
	return `set -eu
umask 077
dante_helm_dir=$(mktemp -d "${TMPDIR:-/tmp}/dante-helm.XXXXXXXX")
trap 'rm -rf "$dante_helm_dir"' EXIT
trap 'exit 1' HUP INT TERM
IFS= read -r dante_kustomization
printf '%s' "$dante_kustomization" | base64 -d > "$dante_helm_dir/kustomization.yaml"
printf '%s' ` + quotedRenderer + ` > "$dante_helm_dir/render"
chmod 700 "$dante_helm_dir/render"
(` + helm + ` --post-renderer "$dante_helm_dir/render")`, nil
}
