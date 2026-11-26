# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

TAG?=latest
REPO?=dante-kit-app-tester:$(TAG)

build:
	docker build -t $(REPO) .

push:
	docker push $(REPO)
	
