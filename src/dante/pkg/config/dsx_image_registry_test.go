// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"gotest.tools/v3/assert"
)

func TestDSXImageRegistryWorkflowAndTaskOverrides(t *testing.T) {
	conf, err := LoadWorkflowConfigFromLiteral(`
global:
  image_registry:
    repository: nvcr.io/0494871591892252/devtech-core
    images:
      mono-settings:
        path: dsx-mono-settings
        tag: v1.1.0-rc.11
tasks:
  deploy-launch-layer-csc:
    image_registry:
      repository: registry.example.com/test
      images:
        mono-settings:
          tag: 0.0.2
  deploy-event-bus:
    image_registry:
      images:
        auth-callout:
          repository: registry.example.com/exchange
          path: auth-callout
          tag: v2.9.0
`)
	assert.NilError(t, err)
	csc := conf.Tasks.DeployLaunchLayerCsc.ImageRegistry.WithDefaults(conf.Global.ImageRegistry)
	image, err := csc.Resolve("mono-settings", "unused", "unused")
	assert.NilError(t, err)
	assert.Equal(t, image, "registry.example.com/test/dsx-mono-settings:0.0.2")
	exchange := conf.Tasks.DeployEventBus.ImageRegistry.WithDefaults(conf.Global.ImageRegistry)
	image, err = exchange.Resolve("auth-callout", "unused", "unused")
	assert.NilError(t, err)
	assert.Equal(t, image, "registry.example.com/exchange/auth-callout:v2.9.0")
	assert.Equal(t, conf.Global.ImageRegistry.Images["mono-settings"].Tag, "v1.1.0-rc.11")
}

func TestDSXRegistryCredentialUsesNGCConfigWithoutSerializingRuntimeCopy(t *testing.T) {
	for _, variable := range []string{"DANTE_NGC_API_KEY", "NGC_CLI_API_KEY", "NGC_PERSONAL_API_KEY"} {
		t.Setenv(variable, "")
	}
	t.Setenv("NGC_PERSONAL_API_KEY", "environment-test-key")
	for _, selected := range []struct{ yamlKey, expected string }{
		{"yaml-test-key", "yaml-test-key"},
		{"", "environment-test-key"},
	} {
		t.Run(selected.expected, func(t *testing.T) {
			conf, err := LoadWorkflowConfigFromLiteral("ngc:\n  api_key: \"" + selected.yamlKey + "\"\nglobal:\n  image_registry:\n    repository: nvcr.io/example/team\ntasks:\n  deploy-event-bus:\n    image_registry:\n      repository: registry.example/custom\n")
			assert.NilError(t, err)
			assert.Equal(t, conf.NGC.APIKey, selected.expected)
			selection := conf.Tasks.DeployEventBus.ImageRegistry.WithDefaults(conf.ImageRegistryDefaults())
			assert.Equal(t, selection.NGCAPIKey, selected.expected)
			assert.Equal(t, selection.Repository, "registry.example/custom")
			assert.Equal(t, conf.Global.ImageRegistry.NGCAPIKey, "")
			for _, marshal := range []func(any) ([]byte, error){json.Marshal, yaml.Marshal} {
				encoded, err := marshal(selection)
				assert.NilError(t, err)
				assert.Assert(t, !strings.Contains(string(encoded), selected.expected), "runtime credential must not be serialized")
			}
		})
	}
}

func TestDSXImageExamplesDeclareSharedRepository(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx")
	for _, filename := range []string{"dante-nico-microk8s.yaml", "dante-acwrenn-full-stack.yaml", "dante-rms-tests.yaml", "images/dante.yaml"} {
		conf, err := LoadWorkflowConfig(filepath.Join(root, filename))
		assert.NilError(t, err, filename)
		assert.Equal(t, conf.Global.ImageRegistry.Repository, "nvcr.io/0494871591892252/devtech-core", filename)
		assert.Equal(t, conf.Global.ImageRegistry.Tag, "", "known image versions must remain available to the resolver")
		assert.Equal(t, conf.Global.BlockOnExit, "always")
		assert.Assert(t, conf.Global.Visualizer.Enabled != nil && *conf.Global.Visualizer.Enabled)
	}
}

func TestDSXPackagingBuilderConfiguration(t *testing.T) {
	conf, err := LoadWorkflowConfigFromLiteral(`
tasks:
  publish-dsx-images:
    builder_name: native-workers
    packaging_builder_name: default
    bfb_kernel_version: 6.8.0-1064-nvidia-64k
  deploy-nico:
    build-nico-images:
      builder_name: native-deployment-workers
      packaging_builder_name: local-packaging
      bfb_kernel_version: 6.8.0-1064-nvidia-64k
workflows:
  publish:
    - name: publish-dsx-images
      config:
        packaging_builder_name: alternate-packaging
`)
	assert.NilError(t, err)
	assert.Equal(t, conf.Tasks.PublishDsxImages.PackagingBuilderName, "default")
	assert.Equal(t, conf.Tasks.PublishDsxImages.BFBKernelVersion, "6.8.0-1064-nvidia-64k")
	assert.Equal(t, conf.Tasks.DeployNico.BuildNicoImages.PackagingBuilderName, "local-packaging")
	assert.Equal(t, conf.Tasks.DeployNico.BuildNicoImages.BFBKernelVersion, "6.8.0-1064-nvidia-64k")
	assert.Equal(t, conf.Tasks.DeployNico.BuildNicoImages.BuilderName, "native-deployment-workers")
	invocation, err := conf.WithTaskInvocationConfig(conf.Workflows["publish"][0])
	assert.NilError(t, err)
	assert.Equal(t, invocation.Tasks.PublishDsxImages.PackagingBuilderName, "alternate-packaging")
	assert.Equal(t, invocation.Tasks.PublishDsxImages.BuilderName, "native-workers")
	assert.Equal(t, conf.Tasks.PublishDsxImages.PackagingBuilderName, "default")
}
