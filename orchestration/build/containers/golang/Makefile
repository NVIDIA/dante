# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

TAG?=latest
REPO?=dante-golang

login:
	docker login $(REPO)

build:
	cd ../../.. && \
	docker build -f build/containers/golang/Dockerfile --network host -t $(REPO):$(TAG) .

push:
	docker push $(REPO):$(TAG)
