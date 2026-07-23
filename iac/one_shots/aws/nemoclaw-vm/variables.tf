# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

variable "region" {
  type    = string
  default = "us-west-2"
}

variable "instance_type" {
  type    = string
  default = "g5.4xlarge"
}

variable "root_volume_size" {
  type        = number
  default     = 200
  description = "Root EBS volume size in GiB. Keep the default for standard NemoClaw runs; increase for large NIM model caches and engine artifacts."

  validation {
    condition     = var.root_volume_size >= 1
    error_message = "root_volume_size must be at least 1 GiB."
  }
}

variable "availability_zone" {
  type        = string
  default     = ""
  description = "Availability zone for the VM subnet. Leave empty to auto-select an AZ that offers instance_type instead of hardcoding one."
}

variable "name" {
  type        = string
  description = "The base name to use for resources. The module appends a stable timestamp suffix stored in state."
}

variable "ami_id" {
  type        = string
  default     = ""
  description = "Explicit AMI ID to launch. Leave empty to discover the latest GPU DLAMI matching gpu_ami_name_filter via ec2:DescribeImages."
}

variable "gpu_ami_name_filter" {
  type        = string
  default     = "Deep Learning Base OSS Nvidia Driver GPU AMI (Ubuntu 24.04) ????????"
  description = "Name filter used to discover the GPU DLAMI when ami_id is empty. Owned by the amazon account; resolved with ec2:DescribeImages so no ssm:GetParameter permission is required."
}

variable "ami_architecture" {
  type        = string
  default     = ""
  description = "Optional AMI architecture filter, for example x86_64 or arm64. Leave empty to rely on gpu_ami_name_filter alone."

  validation {
    condition     = contains(["", "x86_64", "arm64"], var.ami_architecture)
    error_message = "ami_architecture must be one of: empty, x86_64, or arm64."
  }
}

variable "public_key" {
  type        = string
  description = "The public key to add to the instance"
}

variable "allowed_cidrs" {
  type        = list(string)
  default     = null
  description = "A list of CIDRs to allow into the configured TCP ingress ports."
}

variable "ingress_tcp_ports" {
  type = list(number)
  default = [
    22,    # SSH
    80,    # HTTP
    443,   # HTTPS
    8000,  # vLLM and NIM OpenAI-compatible API
    8080,  # Dante streamer/debug client or app-local HTTP service
    8844,  # Dante signaling proxy
    8888,  # Dante report visualizer
    11434, # Ollama API
    18789, # OpenClaw dashboard
  ]
  description = "TCP ports to open from allowed_cidrs. Defaults cover SSH, HTTP(S), vLLM/NIM, Ollama, Dante, and OpenClaw."
}

variable "associate_public_ip_address" {
  type        = any
  default     = true
  description = "Whether to assign a public IP to the EC2 instance. Set false for private/SSM-based access."
}

variable "enable_ssm" {
  type        = any
  default     = false
  description = "Whether to attach an SSM-capable instance profile to the VM. If iam_instance_profile_name is empty, the module creates one."
}

variable "iam_instance_profile_name" {
  type        = string
  default     = ""
  description = "Existing IAM instance profile to attach when enable_ssm is true. Leave empty to let the module create an SSM profile."
}

variable "create_ssm_vpc_endpoints" {
  type        = any
  default     = false
  description = "Whether to create private Interface VPC endpoints for ssm, ssmmessages, and ec2messages."
}

variable "create_nat_gateway" {
  type        = any
  default     = false
  description = "Whether to create a NAT gateway for private instances that still need outbound internet access for package, container, or model downloads."
}

variable "manage_private_network" {
  type        = any
  default     = true
  description = "Whether this module may create and manage the private subnet, private route table, and NAT egress resources. When true, the module creates them only if a shared private subnet/route table is not already present (discovered by NemoClaw tags) and otherwise reuses the existing one, so a network leaked by a prior hard-killed run does not conflict on private_subnet_cidr. Set false to require and reuse an existing private subnet and route table without ever creating them."
}

variable "private_subnet_cidr" {
  type        = string
  default     = "10.0.1.0/24"
  description = "CIDR block for the private subnet used when associate_public_ip_address is false."
}

variable "tags" {
  type        = map(string)
  default     = {}
  description = "Additional AWS resource tags to apply to the NemoClaw VM infrastructure."
}
