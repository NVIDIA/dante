# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM node:22-alpine AS build
WORKDIR /ui
COPY . .
RUN node scripts/build.js

FROM nginx:stable-alpine
COPY --from=build /ui/dist/ /usr/share/nginx/html/
COPY docker/config.js /usr/share/nginx/html/config.js
COPY docker/default.conf.template /etc/nginx/templates/default.conf.template
EXPOSE 8080
