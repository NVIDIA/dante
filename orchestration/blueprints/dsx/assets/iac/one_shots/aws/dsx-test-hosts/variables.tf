# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

variable "region" {
  type        = string
  description = "Region selected after instance availability, quota and price checks."
}

variable "expected_account_id" {
  type        = string
  description = "Expected AWS account ID; the provider refuses credentials for another account."

  validation {
    condition     = can(regex("^[0-9]{12}$", var.expected_account_id))
    error_message = "expected_account_id must contain exactly 12 digits."
  }
}

variable "name" {
  type        = string
  default     = "dsx-e2e"
  description = "Unique name for this isolated test-host deployment."

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{2,29}$", var.name))
    error_message = "name must be 3–30 lowercase letters, digits or hyphens, starting with a letter."
  }
}

variable "tags" {
  type    = map(string)
  default = {}
}

variable "instances" {
  type = map(object({
    instance_type                 = optional(string, "m8g.metal-24xl")
    architecture                  = optional(string, "arm64")
    availability_zone             = string
    ami_id                        = optional(string)
    root_volume_size              = optional(number, 1024)
    nested_virtualization_enabled = optional(bool, false)
    cpu_core_count                = optional(number)
    threads_per_core              = optional(number)
    ssh_public_key_paths          = optional(list(string), [])
    ssh_allowed_cidrs             = optional(list(string), [])
  }))
  description = "One or more independent test hosts. Match architecture, AMI and CPU options to the selected instance type."

  validation {
    condition     = length(var.instances) >= 1
    error_message = "Configure at least one test host."
  }

  validation {
    condition = alltrue([
      for name, instance in var.instances :
      can(regex("^[a-z][a-z0-9-]{0,31}$", name)) &&
      trimspace(instance.instance_type) != "" &&
      trimspace(instance.availability_zone) != "" &&
      contains(["arm64", "x86_64"], instance.architecture) &&
      instance.root_volume_size >= 500 && instance.root_volume_size == floor(instance.root_volume_size)
    ])
    error_message = "Each host needs a valid name, type, explicit AZ, arm64/x86_64 architecture and an integer disk size of at least 500 GiB."
  }

  validation {
    condition = alltrue([
      for instance in values(var.instances) :
      instance.ami_id == null ? true : can(regex("^ami-[0-9a-f]+$", instance.ami_id))
    ])
    error_message = "An explicit ami_id must be an AMI identifier."
  }

  validation {
    condition = alltrue([
      for instance in values(var.instances) :
      instance.cpu_core_count == null ? true : instance.cpu_core_count > 0 && instance.cpu_core_count == floor(instance.cpu_core_count)
    ])
    error_message = "cpu_core_count must be a positive integer when set."
  }

  validation {
    condition = alltrue([
      for instance in values(var.instances) :
      instance.threads_per_core == null ? true : contains([1, 2], instance.threads_per_core)
    ])
    error_message = "threads_per_core must be 1 or 2 when set."
  }

  validation {
    condition = alltrue([
      for instance in values(var.instances) :
      instance.nested_virtualization_enabled || (instance.cpu_core_count == null && instance.threads_per_core == null)
    ])
    error_message = "CPU overrides are only applied when nested_virtualization_enabled is true; omit them otherwise."
  }

  validation {
    condition = alltrue(flatten([
      for instance in values(var.instances) : [
        for key_path in instance.ssh_public_key_paths :
        endswith(key_path, ".pub") && fileexists(pathexpand(key_path))
      ]
    ]))
    error_message = "Per-host SSH keys must be explicitly selected existing .pub files."
  }

  validation {
    condition = alltrue(flatten([
      for instance in values(var.instances) : [
        for cidr in instance.ssh_allowed_cidrs :
        can(cidrnetmask(cidr)) && try(cidrnetmask(cidr) != "0.0.0.0", false)
      ]
    ]))
    error_message = "Per-host SSH CIDRs must be restricted IPv4 ranges; unrestricted /0 is not accepted."
  }

  validation {
    condition = alltrue([
      for instance in values(var.instances) :
      length(instance.ssh_allowed_cidrs) == 0 || length(instance.ssh_public_key_paths) > 0
    ])
    error_message = "Additional per-host SSH ingress requires explicitly selected per-host public keys."
  }
}

variable "ssh_allowed_cidrs" {
  type        = list(string)
  description = "Explicit IPv4 source ranges permitted to SSH; use the operator's approved narrow CIDRs."

  validation {
    condition = length(var.ssh_allowed_cidrs) > 0 && alltrue([
      for cidr in var.ssh_allowed_cidrs : can(cidrnetmask(cidr)) && try(cidrnetmask(cidr) != "0.0.0.0", false)
    ])
    error_message = "Provide at least one valid IPv4 SSH CIDR; unrestricted 0.0.0.0/0 is not accepted."
  }
}

variable "ssh_public_key_paths" {
  type        = list(string)
  description = "Explicit existing .pub files selected by the operator; no directory scanning or private keys."

  validation {
    condition = length(var.ssh_public_key_paths) > 0 && alltrue([
      for key_path in var.ssh_public_key_paths :
      endswith(key_path, ".pub") && fileexists(pathexpand(key_path))
    ])
    error_message = "Select at least one existing public-key file ending in .pub."
  }
}

variable "extra_ports" {
  type        = set(number)
  default     = []
  description = "Additional TCP ports; leave empty and use SSH/SSM tunnels for dashboards."

  validation {
    condition     = alltrue([for port in var.extra_ports : port >= 1 && port <= 65535 && port == floor(port)])
    error_message = "Extra ports must be integers from 1 through 65535."
  }
}

variable "extra_ports_allowed_cidrs" {
  type        = list(string)
  default     = []
  description = "Explicit IPv4 sources for extra ports; never defaults to public access."

  validation {
    condition     = alltrue([for cidr in var.extra_ports_allowed_cidrs : can(cidrnetmask(cidr)) && try(cidrnetmask(cidr) != "0.0.0.0", false)])
    error_message = "Extra-port CIDRs must be valid restricted IPv4 ranges."
  }
}

variable "vpc_cidr" {
  type    = string
  default = "10.43.0.0/16"

  validation {
    condition     = can(cidrnetmask(var.vpc_cidr)) && can(regex("/16$", var.vpc_cidr))
    error_message = "vpc_cidr must be an IPv4 /16 CIDR; the module allocates /24 subnets."
  }
}

variable "enable_ssm" {
  type        = bool
  default     = true
  description = "Create a dedicated SSM instance role and enable the agent for recovery access."
}

variable "root_volume_iops" {
  type        = number
  default     = 6000
  description = "Provisioned gp3 IOPS for source/image build workloads."

  validation {
    condition     = var.root_volume_iops >= 3000 && var.root_volume_iops <= 16000 && var.root_volume_iops == floor(var.root_volume_iops)
    error_message = "Use an integer gp3 IOPS value from 3000 through 16000."
  }
}

variable "root_volume_throughput" {
  type        = number
  default     = 250
  description = "Provisioned gp3 throughput in MiB/s."

  validation {
    condition     = var.root_volume_throughput >= 125 && var.root_volume_throughput <= 1000 && var.root_volume_throughput == floor(var.root_volume_throughput)
    error_message = "Use integer gp3 throughput from 125 through 1000 MiB/s."
  }
}
