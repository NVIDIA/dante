# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

TAG?=latest
REPO?=dante-node:$(TAG)

build:
	docker build --network host -t $(REPO) .

push:
	docker push $(REPO)
