-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
-- SPDX-License-Identifier: Apache-2.0

-- Use folder name to build extension name and tag. Version is specified explicitly.
local ext = get_current_extension_info()
local targetDepsDir = "../../../_build/target-deps"

project_ext (ext)

-- Link only those files and folders into the extension target directory
repo_build.prebuild_link {
    { "data", ext.target_dir.."/data" },
    { "docs", ext.target_dir.."/docs" },
}

-- Build Carbonite plugin to be loaded by the extension. This plugin implements
-- omni::ext::IExt interface to be automatically started by extension system.
project_ext_plugin(ext, "omni.socket_extension.plugin")
    kind "SharedLib"
    local plugin_name = "omni.socket_extension"
    add_files("iface", "%{root}/include/omni/ext", "IExt.h")
    add_files("impl", "plugins/"..plugin_name)
    includedirs { "plugins/"..plugin_name }
    filter { "system:linux", "platforms:x86_64" }
        includedirs { targetDepsDir.."/boost/include" }
    filter { "system:windows", "platforms:x86_64" }
        includedirs { targetDepsDir.."/boost/include/boost-1_68" }
    filter { "system:windows", "platforms:x86_64" }
        libdirs {targetDepsDir..'/boost/lib'}
        links { "boost_system-vc141-mt-x64-1_68"}
        repo_build.copy_to_targetdir(targetDepsDir..'/boost/lib/boost_system-vc141-mt-x64-1_68.dll')
    filter { "system:linux", "platforms:x86_64" }
        libdirs { targetDepsDir..'/boost/lib' }
        links { "boost_system" }
        repo_build.copy_to_targetdir(targetDepsDir..'/boost/lib/libboost_system.so.1.68.0')

-- To write C++ tests, we have to create a shared library with tests to be loaded
-- project_ext_tests(ext, ext.id..".tests")
    -- dependson { ext.id..".plugin" }
    -- add_files("impl", "tests.cpp")
    -- includedirs { "%{target_deps}/doctest/include" }
