# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

test-kit-extensions:
    cd ./tests && \
    for f in $(ls | grep test); do \
        cd "${f}" && pytest --full-trace || true; \
    done
