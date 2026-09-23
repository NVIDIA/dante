// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"reflect"
	"testing"

	"github.com/creasty/defaults"
	exchange "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/deploy_event_bus/types"
	csc "github.com/nvidia/dante/src/dante/tasks/launch-layer/deploy_launch_layer_csc/types"
	dh "github.com/nvidia/dante/src/dante/tasks/launch-layer/deploy_launch_layer_dh/types"
	vmaas "github.com/nvidia/dante/src/dante/tasks/vmaas/enable_vmaas_dh_services/types"
	"gopkg.in/yaml.v3"
)

func TestTaskYAMLDefaultsAndBuildOptions(t *testing.T) {
	for _, config := range []interface{}{&exchange.Config{}, &csc.Config{}, &dh.Config{}, &vmaas.Config{}} {
		if err := defaults.Set(config); err != nil {
			t.Fatal(err)
		}
		v := reflect.ValueOf(config).Elem()
		if v.FieldByName("BuildImages").IsNil() || v.FieldByName("BuildImages").Elem().Bool() {
			t.Fatalf("build_images must default false: %T", config)
		}
		if v.FieldByName("ImageBuild").FieldByName("Registry").String() != DefaultRegistry {
			t.Fatalf("wrong registry default: %T", config)
		}
		if err := yaml.Unmarshal([]byte("build_images: true\ngitlab_repo: git@gitlab.example.com:team/services.git\nimage_build:\n  git_ref: feature/build\n  platform: linux/amd64\n"), config); err != nil {
			t.Fatal(err)
		}
		if !v.FieldByName("BuildImages").Elem().Bool() || v.FieldByName("ImageBuild").FieldByName("GitRef").String() != "feature/build" || v.FieldByName("ImageBuild").FieldByName("Platform").String() != "linux/amd64" {
			t.Fatalf("YAML options not loaded: %#v", config)
		}
	}
}
