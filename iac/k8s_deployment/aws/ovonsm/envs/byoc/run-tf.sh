#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

terraform plan -input=false \
	-var enable_cloudwatch_observability=false \
	-var cluster_name=dante-ci-byoc \
	-out="plan.tfplan"

terraform apply -input=false -auto-approve plan.tfplan

terraform plan -input=false -var cluster_name=dante-ci-byoc -out="plan.tfplan"
terraform destroy -input=false -auto-approve plan.tfplan
