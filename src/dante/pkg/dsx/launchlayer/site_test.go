// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"strings"
	"testing"
)

func TestSingleSiteID(t *testing.T) {
	id, err := singleSiteID("noise\n" + `[{"id":"abc","name":"lab","status":"Ready"}]` + "\n")
	if err != nil || id != "abc" {
		t.Fatalf("got %q, %v", id, err)
	}
	if _, err := singleSiteID(`[]`); err == nil {
		t.Fatal("expected error for no sites")
	}
	if _, err := singleSiteID(`[{"id":"a","name":"x"},{"id":"b","name":"y"}]`); err == nil || !strings.Contains(err.Error(), "x=a") {
		t.Fatalf("expected ambiguity error naming the sites, got %v", err)
	}
}

// The DH values name the NICo organization, site, inventory node type and
// site fabric prefix only through placeholders; a lab's real values are
// substituted at deploy time, so nothing station-specific is baked in.
func TestWithNICoSite(t *testing.T) {
	site := NICoSite{Organization: "ncx", SiteID: "11111111-2222-3333-4444-555555555555", NodeType: "Tenant-Host", SitePrefix: "10.123.0.0/24"}
	for name, values := range map[string]string{"inventory": inventoryValues, "shard-allocation": shardAllocationValues, "vpc-shard": vpcShardValues, "vmaas-services": vmaasServicesValues} {
		got := withNICoSite([]string{values}, site)[0]
		if strings.Contains(got, "__NICO_") {
			t.Fatalf("%s: placeholder left in values", name)
		}
		if !strings.Contains(got, "org: ncx") || !strings.Contains(got, site.SiteID) {
			t.Fatalf("%s: org/site not substituted", name)
		}
		if name == "shard-allocation" && (!strings.Contains(got, "- Tenant-Host\n") || strings.Contains(got, "- KVM-Virtual-Machine\n")) {
			t.Fatalf("%s: node type not substituted", name)
		}
		if name == "vpc-shard" && (!strings.Contains(got, "site-prefix: 10.123.0.0/24") || strings.Contains(got, "7.243.100.0/25")) {
			t.Fatalf("%s: site prefix not substituted", name)
		}
		if strings.Contains(values, "test-org") || strings.Contains(values, "219a8094") {
			t.Fatalf("%s: hardcoded org or site id remains", name)
		}
	}
}

// deploy-launch-layer-dh must not point any DH service at the tenant
// cluster: the kubeconfig only exists after the VMaaS phase, so those
// clients are switched on by enable-vmaas-dh-services alone.
func TestTenantKubeconfigClientsLiveInVMaaSLayer(t *testing.T) {
	if !strings.Contains(baremetalInstanceControllerValues, "config_path: \"\"") {
		t.Fatal("base controller values must leave tenant-cluster.config_path empty")
	}
	if strings.Contains(shardAllocationValues, "kubeconfig-path: /opt/launchlayer/admin.conf") && !strings.Contains(shardAllocationValues, "vm:\n        enabled: false") {
		t.Fatal("base shard-allocation values must keep nodepool.vm disabled")
	}
	if !strings.Contains(vpcShardValues, "udn:\n          enabled: false") {
		t.Fatal("base vpc-shard values must keep clients.udn disabled")
	}
	for _, want := range []string{"config_path: /opt/launchlayer/admin.conf", "vm:\n        enabled: true", "udn:\n          enabled: true"} {
		if !strings.Contains(vmaasServicesValues, want) {
			t.Fatalf("vmaas-services values missing %q", want)
		}
	}
}
