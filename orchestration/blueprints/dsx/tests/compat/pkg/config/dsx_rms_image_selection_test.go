// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog"
	"gotest.tools/v3/assert"
)

func TestRMSTestExampleMatchesPublicationInventory(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx")
	consumer, err := config.LoadWorkflowConfig(filepath.Join(root, "dante-rms-tests.yaml"))
	assert.NilError(t, err)
	publisher, err := config.LoadWorkflowConfig(filepath.Join(root, "images", "dante.yaml"))
	assert.NilError(t, err)
	selection := publisher.Tasks.PublishDsxImages
	selection.Groups = []string{"rms-tests"}
	selection.ImageRegistry = selection.ImageRegistry.WithDefaults(publisher.Global.ImageRegistry)
	inventory, err := imagecatalog.Inventory(selection)
	assert.NilError(t, err)
	assert.Equal(t, len(inventory), 3)

	for _, task := range []struct {
		name     string
		registry cachetypes.Config
	}{
		{"build-rms-tests", consumer.Tasks.BuildRmsTests.ImageRegistry},
		{"deploy-rms-tests", consumer.Tasks.DeployRmsTests.ImageRegistry},
		{"validate-rms", consumer.Tasks.ValidateRms.ImageRegistry},
	} {
		t.Run(task.name, func(t *testing.T) {
			registry := task.registry.WithDefaults(consumer.Global.ImageRegistry)
			for _, image := range inventory {
				actual, err := registry.Resolve(image.Key, "dsx-"+image.Key, "")
				assert.NilError(t, err)
				assert.Equal(t, actual, image.Reference, image.Key)
			}
		})
	}

	build := consumer.Tasks.BuildRmsTests
	deploy := consumer.Tasks.DeployRmsTests
	assert.Equal(t, build.RMSRevision, selection.Sources["rms-tests"].Revision)
	assert.Equal(t, build.DeviceRevision, selection.Sources["stratum-tests"].Revision)
	assert.Equal(t, deploy.DeviceRevision, build.DeviceRevision)
	assert.Equal(t, build.Platform, selection.Platform)
	assert.Equal(t, deploy.Platform, build.Platform)
	for _, directory := range []string{build.DanteSourcePath, build.DeviceSourcePath, deploy.DanteSourcePath, deploy.DeviceSourcePath} {
		assert.Assert(t, filepath.IsAbs(directory), "missing absolute source fallback path: %q", directory)
	}
	assert.Equal(t, filepath.Base(build.DanteSourcePath), "dante")
	assert.Equal(t, filepath.Base(filepath.Dir(build.DanteSourcePath)), "src")
}
