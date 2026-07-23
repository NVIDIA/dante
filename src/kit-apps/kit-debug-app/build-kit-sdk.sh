#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -x
set -e

# This value should be something like "107.3.0+feature.199947.b0a86421"
kit_version=$1
# Now extract the following from the above
kit_major=$(echo $kit_version | cut -d '.' -f 1)
kit_minor=$(echo $kit_version | cut -d '.' -f 2)
kit_patch=$(echo $kit_version | cut -d '.' -f 3 | cut -d '+' -f 1)
kit_git_hash=$(echo $kit_version | cut -d '.' -f 4)
kit_build_number=$(echo $kit_version | cut -d '.' -f 5)

# Now update any files that require the kit version

# - tools/VERSION.md
echo $kit_major.$kit_minor > tools/VERSION.md
# - tools/deps/kit-sdk.packman.xml
sed -i "s/version=\"[^\"]*\"/version=\"$kit_version\"/" tools/deps/kit-sdk.packman.xml

# If kit_major is < 108, we need to replace the following strings in repo.toml
# - "${root}/source/apps/omni.dante.app_streaming.kit", with "${root}/source/apps/omni.dante.app_streaming_legacy.kit"
# -"${root}/source/apps/omni.dante.app_precache.kit", with "${root}/source/apps/omni.dante.app_precache_legacy.kit"
if [ $kit_major -lt 108 ]; then
    sed -i "s|${root}/source/apps/omni.dante.app_streaming.kit|${root}/source/apps/omni.dante.app_streaming_legacy.kit|" repo.toml
    sed -i "s|${root}/source/apps/omni.dante.app_precache.kit|${root}/source/apps/omni.dante.app_precache_legacy.kit|" repo.toml
fi

# ./repo.sh build --help to figure out the options
./repo.sh build -u -x -p linux-x86_64 --release

