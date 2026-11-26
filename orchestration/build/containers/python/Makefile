# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

TAG?=latest
REPO?=dante-python

login:
	docker login $(REPO)

build:
	cd ../../.. && \
	docker build -f build/containers/python/Dockerfile --network host -t $(REPO):$(TAG) .

push:
	docker push $(REPO):$(TAG)
