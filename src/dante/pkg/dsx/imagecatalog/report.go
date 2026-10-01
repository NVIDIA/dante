// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecatalog

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog/types"
)

func writePublicationResult(directory string, result types.Result) error {
	content, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal publication report: %w", err)
	}
	temporary, err := os.CreateTemp(directory, ".publication-*.json")
	if err != nil {
		return fmt.Errorf("create publication report: %w", err)
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.Write(append(content, '\n')); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write publication report: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("flush publication report: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close publication report: %w", err)
	}
	if err := os.Rename(temporary.Name(), filepath.Join(directory, "publication.json")); err != nil {
		return fmt.Errorf("replace publication report: %w", err)
	}
	return nil
}

func validateSource(source types.Source) error {
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`).MatchString(source.Revision) || strings.Contains(source.Revision, "..") {
		return fmt.Errorf("revision must be a Git ref or commit without option prefixes or control characters")
	}
	repository := source.Repository
	if strings.ContainsAny(repository, "\x00\r\n") || strings.HasPrefix(repository, "-") {
		return fmt.Errorf("invalid source repository")
	}
	if regexp.MustCompile(`^git@[A-Za-z0-9.-]+:[A-Za-z0-9_./-]+$`).MatchString(repository) {
		return nil
	}
	parsed, err := url.Parse(repository)
	if err != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("source repository must not contain credentials, query parameters, or fragments")
	}
	validUser := parsed.User == nil || (parsed.Scheme == "ssh" && parsed.User.String() == "git")
	validRemote := (parsed.Scheme == "https" || parsed.Scheme == "ssh") && parsed.Hostname() != "" && parsed.Path != ""
	if !validUser || !validRemote {
		return fmt.Errorf("source repository must be HTTPS or Git SSH without embedded credentials")
	}
	return nil
}
