#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FILE_ROOT=/usr/share/nginx/html

for e in $(env | grep OVAS_); do
    echo "window.${e};" >> ${FILE_ROOT}/config.js
done
echo 'console.log("Succeeded in loading config")' >> ${FILE_ROOT}/config.js
