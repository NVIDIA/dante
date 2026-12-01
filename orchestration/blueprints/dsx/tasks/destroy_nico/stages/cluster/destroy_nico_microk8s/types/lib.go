// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_microk8s

import management "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management/types"

type Config struct {
	MirageMode    *bool             `yaml:"mirage_mode" default:"false" helptext:"Place the management MicroK8s node in the owned Incus system container"`
	Management    management.Config `yaml:"management" helptext:"Pinned Incus image, storage pool and stable deployment identity"`
	Skip          *bool             `yaml:"skip" default:"false" helptext:"If true, skip MicroK8s cleanup"`
	SudoPassword  string            `yaml:"sudo_password" envalias:"NICO_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for the MicroK8s host; defaults to ssh.password"`
	DeleteStorage *bool             `yaml:"delete_management_storage" default:"false" helptext:"Explicitly delete management volumes after removing the owned instance"`
	Confirm       *bool             `yaml:"confirm" default:"false" helptext:"Required acknowledgement that Dante owns the MicroK8s cluster state"`
	Reset         *bool             `yaml:"reset" default:"true" helptext:"Reset MicroK8s and destroy storage owned by the NICo cluster"`
	RemoveSnap    *bool             `yaml:"remove_snap" default:"false" helptext:"Also remove the MicroK8s snap after resetting the cluster"`
}

type Result struct {
	Management  *management.Selection `yaml:"management,omitempty"`
	Reset       bool                  `yaml:"reset"`
	SnapRemoved bool                  `yaml:"snap_removed"`
}
