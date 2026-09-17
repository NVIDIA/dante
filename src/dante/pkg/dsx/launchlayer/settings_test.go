// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"encoding/json"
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

// The v1.1.34 services read cluster_node_profiles (settings-types
// ClusterNodeProfile); the v1.0.x join_cluster_settings block is dead. The
// baremetal-node instance type must point at a profile that exists, in
// both allocators, and the profile must not use the GPU-gated shape.
func TestClusterNodeProfileWiring(t *testing.T) {
	patch, err := SettingsPatchPayload()
	assert.NilError(t, err)
	var payload map[string]any
	assert.NilError(t, json.Unmarshal(patch, &payload))
	_, legacy := payload["join_cluster_settings"]
	assert.Assert(t, !legacy, "join_cluster_settings is not read by v1.1.34")
	for key := range payload {
		assert.Assert(t, !strings.HasPrefix(key, "_"), "anchor holder %q leaked into the patch", key)
	}
	profiles, ok := payload["cluster_node_profiles"].(map[string]any)
	assert.Assert(t, ok, "cluster_node_profiles missing")
	profile, ok := profiles["nke-worker:1.0.0"].(map[string]any)
	assert.Assert(t, ok, "nke-worker:1.0.0 missing: %v", profiles)
	assert.Equal(t, profile["name"], "nke-worker")
	assert.Equal(t, profile["version"], "1.0.0")
	assert.Equal(t, profile["install_script"], "")
	pre, _ := profile["pre_join_script"].(string)
	assert.Assert(t, strings.Contains(pre, "/var/lib/nke/.reboot-complete"))
	assert.Assert(t, strings.Contains(pre, "exit 1"), "the wait must be bounded and fail loudly")
	labels, _ := profile["node_labels"].(map[string]any)
	assert.Assert(t, labels["nodeType"] != "gpu", "nodeType=gpu turns on the GPU ready gates")

	for name, values := range map[string]string{"shard-allocation.yaml": shardAllocationValues, "shard-allocation-pool.yaml": shardAllocationPoolValues} {
		index := strings.Index(values, "spark-arm-node:")
		assert.Assert(t, index >= 0, name)
		block := values[index:]
		if end := strings.Index(block, "full-host:"); end >= 0 {
			block = block[:end]
		}
		assert.Assert(t, strings.Contains(block, "compute-form: baremetal-node"), "%s: %s", name, block)
		assert.Assert(t, strings.Contains(block, "cluster-node-profile: nke-worker:1.0.0"), "%s: %s", name, block)
		assert.Assert(t, strings.Contains(block, "host-os-profile: nke-qcow-dante:2026.06.10"), "%s: %s", name, block)
	}
	gpu, ok := profiles["nke-gpu-worker:1.0.0"].(map[string]any)
	assert.Assert(t, ok, "nke-gpu-worker:1.0.0 missing")
	gpuLabels, _ := gpu["node_labels"].(map[string]any)
	assert.Equal(t, gpuLabels["nodeType"], "gpu")
	gate, _ := gpu["ready_conditions"].(map[string]any)
	required, _ := gate["required_labels"].(map[string]any)
	assert.Equal(t, required["nodeType"], "gpu", "v1.1.34 refuses a nodeType=gpu profile without ready_conditions")
	assert.Equal(t, labels["nodeType"], "cpu", "KubeVirt/CDI/gpu-operator control components pin to nodeType=cpu")
	vmProfiles, _ := payload["vm_profiles"].(map[string]any)
	_, ok = vmProfiles["lab-vm:1.0.0"]
	assert.Assert(t, ok, "lab-vm:1.0.0 VM profile missing")
	for name, values := range map[string]string{"shard-allocation.yaml": shardAllocationValues, "shard-allocation-pool.yaml": shardAllocationPoolValues} {
		assert.Assert(t, strings.Contains(values, "cluster-node-profile: nke-gpu-worker:1.0.0"), name)
		assert.Assert(t, strings.Contains(values, "vm-profile: lab-vm:1.0.0"), name)
		assert.Assert(t, strings.Contains(values, "kubeconfig-path: /opt/launchlayer/admin.conf"), name)
		assert.Assert(t, !strings.Contains(values, "\n      kubevirt:\n"), "%s: the pool key is `vm`, `kubevirt` is never read", name)
	}
	for _, svc := range []string{"virtualInstanceController:", "vmImageController:", "vmImages:", "sgShard:"} {
		assert.Assert(t, strings.Contains(vmaasServicesValues, svc), svc)
	}
	// The pre-join wait (84 x 10 s) must fit the controller's SSH command timeout.
	assert.Assert(t, strings.Contains(baremetalInstanceControllerValues, "ssh_command_timeout_seconds: 900"))
}

// sg-shard opens the shard-registry KV bucket at startup and exits when it
// is missing; the chart's own files/sg/create-nats-streams.sh creates it.
func TestSGNatsStreamsScriptVendored(t *testing.T) {
	assert.Assert(t, strings.Contains(createSGNatsStreamsScript, `kv add "launchlayer_v1_sg_shards"`))
	assert.Assert(t, strings.Contains(createSGNatsStreamsScript, `add_stream "SG_COMMAND"`))
	assert.Assert(t, strings.Contains(createSGNatsStreamsScript, `add_stream "SG_STATUS"`))
}
