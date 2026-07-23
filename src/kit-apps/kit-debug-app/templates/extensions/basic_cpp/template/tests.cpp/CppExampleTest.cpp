// SPDX-FileCopyrightText: Copyright (c) 2024 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

#include <carb/BindingsUtils.h>
#include <doctest/doctest.h>

CARB_BINDINGS("{{ extension_name }}.tests")

TEST_SUITE("{{ extension_name }}.tests Test Suite") {
    TEST_CASE("Sample Test Case") {
        CHECK(5 == 5);
    }
}