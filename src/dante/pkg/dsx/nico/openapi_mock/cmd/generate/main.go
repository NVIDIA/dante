// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	openapi_mock "github.com/nvidia/dante/src/dante/pkg/dsx/nico/openapi_mock"
)

func main() {
	specPath := flag.String("spec", "", "canonical OpenAPI YAML specification")
	outputPath := flag.String("output", "", "generated fixture JSON output")
	check := flag.Bool("check", false, "verify output is current without writing it")
	flag.Parse()
	if *specPath == "" || *outputPath == "" {
		fatalf("--spec and --output are required")
	}

	spec, err := os.ReadFile(*specPath)
	if err != nil {
		fatalf("read specification: %v", err)
	}
	document, err := openapi_mock.GenerateFixtures(spec, "infra-controller/rest-api/openapi/spec.yaml")
	if err != nil {
		fatalf("generate fixtures: %v", err)
	}
	encoded, err := openapi_mock.MarshalFixtures(document)
	if err != nil {
		fatalf("marshal fixtures: %v", err)
	}
	if *check {
		existing, readErr := os.ReadFile(*outputPath)
		if readErr != nil {
			fatalf("read generated fixtures: %v", readErr)
		}
		if !bytes.Equal(existing, encoded) {
			fatalf("generated fixtures are stale: rerun this command without --check")
		}
		fmt.Printf("verified %d OpenAPI mock fixtures\n", document.Source.OperationCount)
		return
	}
	if err := os.MkdirAll(filepath.Dir(*outputPath), 0o755); err != nil {
		fatalf("create output directory: %v", err)
	}
	if err := os.WriteFile(*outputPath, encoded, 0o644); err != nil {
		fatalf("write fixtures: %v", err)
	}
	fmt.Printf("generated %d OpenAPI mock fixtures\n", document.Source.OperationCount)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
