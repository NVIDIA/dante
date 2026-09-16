-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
-- SPDX-License-Identifier: Apache-2.0

-- +goose Up
-- Root disk controller model ("" = virtio-blk-pci, or "nvme"). Existing rows
-- keep the virtio default they were created with.
ALTER TABLE machines ADD COLUMN disk_model TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE machines DROP COLUMN disk_model;
