// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package seed_csc_db_credentials

// Config controls seeding the CSC-tier DB credentials.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip seed-csc-db-credentials"`
}

// Result records that the CSC DB credentials were seeded.
type Result struct {
	Done bool `yaml:"done"`
}
