// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// ReadExpectedInventory loads a bounded manifest. Parse failures omit source
// contents because the manifest can include write-only enrollment credentials.
func ReadExpectedInventory(path string) ([]ExpectedResourceSpec, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open expected inventory file")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return nil, fmt.Errorf("inventory must be a regular file no larger than 32 MiB")
	}
	dec := json.NewDecoder(io.LimitReader(f, 32<<20+1))
	dec.DisallowUnknownFields()
	var records []ExpectedResourceSpec
	if err := dec.Decode(&records); err != nil {
		return nil, fmt.Errorf("invalid expected inventory JSON")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return nil, fmt.Errorf("inventory must contain one JSON document")
	}
	if len(records) < 1 || len(records) > 20000 {
		return nil, fmt.Errorf("inventory must contain 1 to 20000 records")
	}
	return records, nil
}
