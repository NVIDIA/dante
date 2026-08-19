// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_add_machine_a_tron_instance

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"gotest.tools/v3/assert"
)

type machineATronExampleValues struct {
	CreateNamespace *bool `yaml:"createNamespace"`
	Global          struct {
		NamespaceOverride string `yaml:"namespaceOverride"`
		ImagePullSecrets  []struct {
			Name string `yaml:"name"`
		} `yaml:"imagePullSecrets"`
	} `yaml:"global"`
	Image struct {
		Repository string `yaml:"repository"`
		Tag        string `yaml:"tag"`
	} `yaml:"image"`
	MachineATron struct {
		ConfigureBMCProxyHost string `yaml:"configureBmcProxyHost"`
	} `yaml:"machineATron"`
	MacAddressPool struct {
		Enabled *bool `yaml:"enabled"`
	} `yaml:"macAddressPool"`
	HWMacAddressRanges struct {
		Enabled *bool `yaml:"enabled"`
	} `yaml:"hwMacAddressRanges"`
	Pods map[string]struct {
		MacAddressPool struct {
			Base string `yaml:"base"`
		} `yaml:"macAddressPool"`
		HWMacAddressRanges struct {
			Base string `yaml:"base"`
		} `yaml:"hwMacAddressRanges"`
		Machines map[string]*struct {
			HWType                string `yaml:"hwType"`
			HostCount             int    `yaml:"hostCount"`
			DPUPerHostCount       int    `yaml:"dpuPerHostCount"`
			OOBDHCPRelayAddress   string `yaml:"oobDhcpRelayAddress"`
			AdminDHCPRelayAddress string `yaml:"adminDhcpRelayAddress"`
		} `yaml:"machines"`
		Racks map[string]any `yaml:"racks"`
	} `yaml:"pods"`
	ConfigFiles struct {
		MATConfigs map[string]string `yaml:"matConfigs"`
	} `yaml:"configFiles"`
	UFMMock struct {
		Enabled *bool `yaml:"enabled"`
	} `yaml:"ufmMock"`
	Controller struct {
		Enabled bool `yaml:"enabled"`
	} `yaml:"mat-k8s-controller"`
}

type expectedMachineATronGroup struct {
	HWType          string
	HostCount       int
	DPUPerHostCount int
}

func TestMachineATronExamplesAreInstallerLifecycleCompatible(t *testing.T) {
	examplesDirectory := machineATronExamplesDirectory(t)
	entries, err := os.ReadDir(examplesDirectory)
	assert.NilError(t, err)
	filenames := make([]string, 0, len(entries))
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".yaml" {
			filenames = append(filenames, entry.Name())
		}
	}
	sort.Strings(filenames)
	assert.DeepEqual(t, filenames, []string{"mixed-hosts.yaml", "simple-hosts.yaml"})

	expectedGroups := map[string]map[string]expectedMachineATronGroup{
		"simple-hosts.yaml": {
			"mat-0/standalone-hosts": {
				HWType: "dell_poweredge_r750", HostCount: 3, DPUPerHostCount: 2,
			},
		},
		"mixed-hosts.yaml": {
			"mat-0/gb200-compute": {
				HWType: "wiwynn_gb200_nvl", HostCount: 10, DPUPerHostCount: 2,
			},
			"mat-0/hpe-proliant-compute": {
				HWType: "hpe_proliant_dl380a_gen11", HostCount: 8, DPUPerHostCount: 2,
			},
			"mat-0/dell-compute": {
				HWType: "dell_poweredge_r750", HostCount: 7, DPUPerHostCount: 2,
			},
			"mat-0/generic-ami-compute": {
				HWType: "generic_ami", HostCount: 5, DPUPerHostCount: 2,
			},
		},
	}
	twoDPUCompatibleHardware := map[string]bool{
		"dell_poweredge_r750":       true,
		"generic_ami":               true,
		"hpe_proliant_dl380a_gen11": true,
		"wiwynn_gb200_nvl":          true,
	}

	for _, filename := range filenames {
		t.Run(filename, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(examplesDirectory, filename))
			assert.NilError(t, err)
			values := machineATronExampleValues{}
			assert.NilError(t, yaml.Unmarshal(raw, &values))

			assert.Assert(t, values.CreateNamespace != nil)
			assert.Equal(t, *values.CreateNamespace, false)
			assert.Equal(t, values.Image.Repository, "")
			assert.Equal(t, values.Image.Tag, "")
			assert.DeepEqual(t, values.Global.ImagePullSecrets, []struct {
				Name string `yaml:"name"`
			}{{Name: "machine-a-tron-pull"}})
			assert.Assert(t, values.UFMMock.Enabled != nil)
			assert.Equal(t, *values.UFMMock.Enabled, false)
			assert.Equal(t, len(values.ConfigFiles.MATConfigs), 0,
				"literal matConfigs bypass installer-readable topology")

			actualGroups := map[string]expectedMachineATronGroup{}
			activePods := 0
			totalHosts := 0
			commonDPUPerHost := -1
			commonOOBRelay := ""
			commonAdminRelay := ""
			for podName, pod := range values.Pods {
				assert.Equal(t, len(pod.Racks), 0,
					"rack topology cannot be lifecycle-sized from scalar host counts")
				activeGroups := 0
				for groupName, group := range pod.Machines {
					if group == nil {
						continue
					}
					assert.Assert(t, group.HWType != "", "%s/%s must be a host group", podName, groupName)
					assert.Assert(t, group.HostCount > 0, "%s/%s must have a positive host count", podName, groupName)
					if commonDPUPerHost == -1 {
						commonDPUPerHost = group.DPUPerHostCount
					}
					assert.Equal(t, group.DPUPerHostCount, commonDPUPerHost,
						"all groups must share the lifecycle DPU-per-host ratio")
					if commonOOBRelay == "" {
						commonOOBRelay = group.OOBDHCPRelayAddress
						commonAdminRelay = group.AdminDHCPRelayAddress
					}
					assert.Assert(t, commonOOBRelay != "", "%s/%s must configure an OOB relay", podName, groupName)
					assert.Assert(t, commonAdminRelay != "", "%s/%s must configure an admin relay", podName, groupName)
					assert.Equal(t, group.OOBDHCPRelayAddress, commonOOBRelay,
						"all shared-proxy groups must use the same live OOB gateway")
					assert.Equal(t, group.AdminDHCPRelayAddress, commonAdminRelay,
						"all shared-proxy groups must use the same live admin gateway")
					assert.Assert(t, twoDPUCompatibleHardware[group.HWType],
						"%s/%s uses hardware whose fixed DPU count conflicts with the lifecycle ratio", podName, groupName)
					actualGroups[podName+"/"+groupName] = expectedMachineATronGroup{
						HWType:          group.HWType,
						HostCount:       group.HostCount,
						DPUPerHostCount: group.DPUPerHostCount,
					}
					totalHosts += group.HostCount
					activeGroups++
				}
				if activeGroups > 0 {
					activePods++
				}
			}
			assert.DeepEqual(t, actualGroups, expectedGroups[filename])
			assert.Equal(t, commonDPUPerHost, 2)

			mat0, ok := values.Pods["mat-0"]
			assert.Assert(t, ok)
			removedDefault, ok := mat0.Machines["rack-machines"]
			assert.Assert(t, ok, "the chart's default rack-machines group must be removed")
			assert.Assert(t, removedDefault == nil)

			switch filename {
			case "simple-hosts.yaml":
				assert.Equal(t, activePods, 1)
				assert.Equal(t, totalHosts, 3)
				assert.Equal(t, values.Controller.Enabled, false)
				assert.Equal(t, values.MachineATron.ConfigureBMCProxyHost,
					"nico-machine-a-tron-mat-0-bmc-mock.nico-mat.svc.cluster.local")
			case "mixed-hosts.yaml":
				assert.Equal(t, activePods, 1)
				assert.Equal(t, totalHosts, 30)
				assert.Equal(t, values.Global.NamespaceOverride, "nico-mat")
				assert.Equal(t, values.Controller.Enabled, false)
				assert.Equal(t, values.MachineATron.ConfigureBMCProxyHost,
					"nico-machine-a-tron-mat-0-bmc-mock.nico-mat.svc.cluster.local")
				assert.Assert(t, values.MacAddressPool.Enabled != nil)
				assert.Equal(t, *values.MacAddressPool.Enabled, true)
				assert.Assert(t, values.HWMacAddressRanges.Enabled != nil)
				assert.Equal(t, *values.HWMacAddressRanges.Enabled, true)
				assert.Equal(t, values.Pods["mat-0"].MacAddressPool.Base, "02:00:00:00:00:00")
				assert.Equal(t, values.Pods["mat-0"].HWMacAddressRanges.Base, "02:01:00:00:00:00")
			}
		})
	}
}

func TestMachineATronExamplesRenderAgainstChart(t *testing.T) {
	chartPath := os.Getenv("DANTE_TEST_NICO_MACHINE_A_TRON_CHART")
	if chartPath == "" {
		t.Skip("set DANTE_TEST_NICO_MACHINE_A_TRON_CHART to run chart compatibility validation")
	}
	examples := []struct {
		Filename          string
		Deployments       []string
		TopologySections  []string
		ConfigureBMCProxy bool
	}{
		{
			Filename:    "mixed-hosts.yaml",
			Deployments: []string{"nico-machine-a-tron-mat-0"},
			TopologySections: []string{
				"[machines.dell-compute]",
				"[machines.gb200-compute]",
				"[machines.generic-ami-compute]",
				"[machines.hpe-proliant-compute]",
			},
			ConfigureBMCProxy: true,
		},
		{
			Filename:          "simple-hosts.yaml",
			Deployments:       []string{"nico-machine-a-tron-mat-0"},
			TopologySections:  []string{"[machines.standalone-hosts]"},
			ConfigureBMCProxy: true,
		},
	}
	examplesDirectory := machineATronExamplesDirectory(t)
	for _, example := range examples {
		t.Run(example.Filename, func(t *testing.T) {
			valuesPath := filepath.Join(examplesDirectory, example.Filename)
			lint := exec.Command("helm", "lint", "--strict", chartPath, "--values", valuesPath)
			lintOutput, err := lint.CombinedOutput()
			assert.NilError(t, err, "helm lint output:\n%s", lintOutput)

			template := exec.Command(
				"helm", "template", "nico-machine-a-tron", chartPath,
				"--namespace", "nico-mat", "--values", valuesPath,
				"--set-string", "image.repository=registry.example/nico/machine-a-tron",
				"--set-string", "image.tag=test",
			)
			rendered, err := template.Output()
			assert.NilError(t, err)
			deployments, namespaces, topologySections := renderedMachineATronResources(t, rendered)
			assert.DeepEqual(t, deployments, example.Deployments)
			assert.Equal(t, len(namespaces), 0)
			assert.DeepEqual(t, topologySections, example.TopologySections)
			assert.Assert(t, !bytes.Contains(rendered, []byte("[machines.rack-machines]")))
			assert.Assert(t, !bytes.Contains(rendered, []byte("[racks.")))
			proxyConfigured := bytes.Contains(rendered, []byte("configure_carbide_bmc_proxy_host"))
			assert.Equal(t, proxyConfigured, example.ConfigureBMCProxy)
		})
	}
}

func machineATronExamplesDirectory(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../../../../../docs/examples/dsx/machine-a-tron")
	assert.NilError(t, err)
	return path
}

func renderedMachineATronResources(t *testing.T, rendered []byte) ([]string, []string, []string) {
	t.Helper()
	decoder := yaml.NewDecoder(bytes.NewReader(rendered))
	deployments := []string{}
	namespaces := []string{}
	topologySections := []string{}
	for {
		document := struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
			Data map[string]string `yaml:"data"`
		}{}
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		assert.NilError(t, err)
		switch document.Kind {
		case "Deployment":
			deployments = append(deployments, document.Metadata.Name)
		case "Namespace":
			namespaces = append(namespaces, document.Metadata.Name)
		case "ConfigMap":
			for _, line := range strings.Split(document.Data["mat.toml"], "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "[machines.") {
					topologySections = append(topologySections, line)
				}
			}
		}
	}
	sort.Strings(deployments)
	sort.Strings(topologySections)
	return deployments, namespaces, topologySections
}
