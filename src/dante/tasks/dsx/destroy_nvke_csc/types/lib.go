// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvke_csc

import (
	nvke_types "github.com/nvidia/dante/src/dante/pkg/dsx/nvke/types"
)

// Config removes the NVKE common-services cluster that provision-nvke-csc
// created. The identifying settings take the same values as provision-nvke-csc's;
// what to remove comes from the record provision-nvke-csc keeps in dir.
type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"Skip the cluster teardown"`
	HostContainer  string `yaml:"host_container" default:"dsx-site-host" helptext:"dsx-site host container that runs the site's vm CLI; empty when the site runs on the host itself"`
	Operator       string `yaml:"operator" default:"ubuntu" helptext:"Site operator user that owns the VM daemon"`
	Guest          string `yaml:"guest" default:"csc-host" helptext:"VM that is the cluster's node"`
	GuestDir       string `yaml:"guest_dir" default:"/opt/dante-nvke" helptext:"provision-nvke-csc's guest_dir; removed from the guest"`
	Dir            string `yaml:"dir" default:"/var/lib/dante/nvke" helptext:"provision-nvke-csc's dir; the cluster's kubeconfig, CA and etcd encryption key are removed from it, the tool cache is kept"`
	ClusterName    string `yaml:"cluster_name" default:"dsx-sim-csc" helptext:"Cluster to remove"`
	ConfirmCluster string `yaml:"confirm_cluster" helptext:"Must equal cluster_name; guards against removing the wrong cluster"`
	ResetNode      *bool  `yaml:"reset_node" default:"true" helptext:"Run kubeadm reset -f in the guest; false skips only the reset; the rest of teardown still runs"`
}

type Result = nvke_types.DestroyResult
