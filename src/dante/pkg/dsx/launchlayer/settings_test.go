// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"gotest.tools/v3/assert"
)

// settingsBootstrapProfiles decodes the settings bootstrap payload embedded
// in values/settings.yaml and returns its host_os_profiles.
func settingsBootstrapProfiles(t *testing.T) map[string]map[string]any {
	t.Helper()
	var values struct {
		Settings struct {
			BootstrapJob struct {
				PayloadYaml string `yaml:"payloadYaml"`
			} `yaml:"bootstrapJob"`
		} `yaml:"settings"`
	}
	assert.NilError(t, yaml.Unmarshal([]byte(settingsValues), &values))
	assert.Assert(t, values.Settings.BootstrapJob.PayloadYaml != "", "settings.bootstrapJob.payloadYaml missing")
	var payload struct {
		HostOSProfiles map[string]map[string]any `yaml:"host_os_profiles"`
	}
	assert.NilError(t, yaml.Unmarshal([]byte(values.Settings.BootstrapJob.PayloadYaml), &payload))
	return payload.HostOSProfiles
}

func chainLine(t *testing.T, profile map[string]any) string {
	t.Helper()
	template, _ := profile["ipxe_script_template"].(string)
	for _, line := range strings.Split(template, "\n") {
		if strings.HasPrefix(line, "chain ") {
			return line
		}
	}
	t.Fatalf("no chain line in template:\n%s", template)
	return ""
}

// The VM lab's tenant hosts expose a virtio root disk (/dev/vda); the NKE
// qcow imager only auto-selects /dev/nvme* and /dev/sd* and otherwise fails
// with "No suitable disk found", but honors an explicit image_disk=. That
// device knowledge belongs in a lab derivative, never in the production-
// shaped nke-qcow profile, and spark-arm (the lab instance type) must use the
// derivative in both allocators.
func TestNKEQcowDanteProfileIsTheLabDerivative(t *testing.T) {
	profiles := settingsBootstrapProfiles(t)
	base, ok := profiles["nke-qcow:2026.06.10"]
	assert.Assert(t, ok, "nke-qcow:2026.06.10 missing")
	dante, ok := profiles["nke-qcow-dante:2026.06.10"]
	assert.Assert(t, ok, "nke-qcow-dante:2026.06.10 missing")

	assert.Assert(t, !strings.Contains(chainLine(t, base), "image_disk="), "production profile must not name a disk")
	assert.Assert(t, strings.Contains(chainLine(t, dante), " image_disk=/dev/vda disk_strategy=${disk-strategy} "), chainLine(t, dante))

	// Everything except the device hint is identical to the base profile.
	for _, key := range []string{"base_image_url", "network_interface", "host_pf_mtu", "cloudinit_url", "ntp_server", "userdata_template"} {
		assert.DeepEqual(t, dante[key], base[key])
	}
	baseTemplate, _ := base["ipxe_script_template"].(string)
	danteTemplate, _ := dante["ipxe_script_template"].(string)
	assert.Equal(t, strings.Replace(danteTemplate, " image_disk=/dev/vda", "", 1), baseTemplate)

	for name, values := range map[string]string{"shard-allocation.yaml": shardAllocationValues, "shard-allocation-pool.yaml": shardAllocationPoolValues} {
		index := strings.Index(values, "spark-arm:")
		assert.Assert(t, index >= 0, name)
		block := values[index:]
		if end := strings.Index(block, "full-host:"); end >= 0 {
			block = block[:end]
		}
		assert.Assert(t, strings.Contains(block, "host-os-profile: nke-qcow-dante:2026.06.10"), "%s spark-arm block:\n%s", name, block)
	}
}
