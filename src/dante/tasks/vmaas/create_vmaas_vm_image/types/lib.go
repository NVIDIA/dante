// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_vmaas_vm_image

// Config controls create-vmaas-vm-image.
type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"If true, skip create-vmaas-vm-image"`
	Name           string `yaml:"name" default:"ubuntu-24" helptext:"Golden image name; the lab-vm profile clones root disks from the PVC of this name in the tenant golden namespace"`
	Source         string `yaml:"source" default:"https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-arm64.img" helptext:"Image URL CDI imports (qcow2/raw); fetched from the tenant workers"`
	Capacity       string `yaml:"capacity" default:"6Gi" helptext:"Golden volume size; must cover the image's virtual size (3.5Gi for noble). CDI needs a scratch volume of the same size during the import, so keep it small on lab-sized worker disks"`
	StorageClass   string `yaml:"storage_class" default:"longhorn" helptext:"Tenant StorageClass for the golden volume"`
	VolumeMode     string `yaml:"volume_mode" default:"Block" helptext:"Block or Filesystem"`
	TimeoutMinutes int    `yaml:"timeout_minutes" default:"30" helptext:"Wait for the image to reach ready"`
}

// Result records the golden image.
type Result struct {
	Done     bool   `yaml:"done"`
	Name     string `yaml:"name"`
	Status   string `yaml:"status"`
	Source   string `yaml:"source"`
	Capacity string `yaml:"capacity"`
	Created  bool   `yaml:"created"`
}
