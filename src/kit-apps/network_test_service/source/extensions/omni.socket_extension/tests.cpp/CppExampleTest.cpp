// SPDX-FileCopyrightText: Copyright (c) 2024 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

#include <carb/BindingsUtils.h>
#include <doctest/doctest.h>

CARB_BINDINGS("omni.socket_extension.tests")

TEST_SUITE("omni.socket_extension.tests Test Suite") {
    TEST_CASE("Sample Test Case") {
        CHECK(5 == 5);
    }
}