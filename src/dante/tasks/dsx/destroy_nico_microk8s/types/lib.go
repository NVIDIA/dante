// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_microk8s

type Config struct {
	Skip         *bool  `yaml:"skip" default:"false" helptext:"If true, skip MicroK8s cleanup"`
	SudoPassword string `yaml:"sudo_password" envalias:"NICO_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for the MicroK8s host; defaults to ssh.password"`
	Confirm      *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement that Dante owns the MicroK8s cluster state"`
	Reset        *bool  `yaml:"reset" default:"true" helptext:"Reset MicroK8s and destroy storage owned by the NICo cluster"`
	RemoveSnap   *bool  `yaml:"remove_snap" default:"false" helptext:"Also remove the MicroK8s snap after resetting the cluster"`
}

type Result struct {
	Reset       bool `yaml:"reset"`
	SnapRemoved bool `yaml:"snap_removed"`
}
