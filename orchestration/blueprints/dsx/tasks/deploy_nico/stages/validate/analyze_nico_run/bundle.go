// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package analyze_nico_run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

type bundleArtifact struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

type secretFinding struct {
	Path    string `json:"path"`
	Pattern string `json:"pattern"`
}

type portableManifest struct {
	SchemaVersion string           `json:"schema_version"`
	ArtifactType  string           `json:"artifact_type"`
	Title         string           `json:"title"`
	RunID         string           `json:"run_id"`
	Workflow      string           `json:"workflow"`
	CreatedAt     string           `json:"created_at"`
	HTML          string           `json:"html"`
	Evidence      string           `json:"evidence"`
	BundleCheck   string           `json:"bundle_check"`
	Artifacts     []bundleArtifact `json:"artifacts"`
}

type bundleCheckResult struct {
	Status        string            `json:"status"`
	RequiredFiles map[string]bool   `json:"required_files"`
	ParseErrors   map[string]string `json:"json_parse_errors"`
	SecretScan    struct {
		Status   string          `json:"status"`
		Findings []secretFinding `json:"findings"`
	} `json:"secret_scan"`
}

func buildPortableManifest(root string, summary runSummary) (portableManifest, error) {
	artifacts := make([]bundleArtifact, 0)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if relative == "manifest.json" || relative == "bundle-check.json" {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(content)
		artifacts = append(artifacts, bundleArtifact{Path: relative, SHA256: hex.EncodeToString(digest[:]), Bytes: int64(len(content))})
		return nil
	})
	if err != nil {
		return portableManifest{}, fmt.Errorf("inventory NICo analysis bundle: %w", err)
	}
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Path < artifacts[j].Path })
	return portableManifest{
		SchemaVersion: "2.0", ArtifactType: "nico-lifecycle-analysis", Title: summary.Title,
		RunID: summary.RunID, Workflow: summary.Workflow, CreatedAt: summary.CreatedAt,
		HTML: "run-summary.html", Evidence: "nico-lifecycle-evidence.json", BundleCheck: "bundle-check.json",
		Artifacts: artifacts,
	}, nil
}

func checkBundle(root string, required []string) bundleCheckResult {
	result := bundleCheckResult{Status: "pass", RequiredFiles: map[string]bool{}, ParseErrors: jsonParseErrors(root)}
	for _, relative := range required {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative)))
		result.RequiredFiles[relative] = err == nil
		if err != nil {
			result.Status = "incomplete"
		}
	}
	if len(result.ParseErrors) > 0 {
		result.Status = "incomplete"
	}
	result.SecretScan.Findings = scanSecretFindings(root)
	result.SecretScan.Status = "pass"
	if len(result.SecretScan.Findings) > 0 {
		result.SecretScan.Status = "fail"
		result.Status = "unsafe"
	}
	return result
}

func jsonParseErrors(root string) map[string]string {
	errorsByPath := map[string]string{}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".json" || filepath.Base(path) == "bundle-check.json" {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr == nil {
			var decoded any
			decoder := json.NewDecoder(bytes.NewReader(content))
			decoder.UseNumber()
			readErr = decoder.Decode(&decoded)
		}
		if readErr != nil {
			relative, _ := filepath.Rel(root, path)
			errorsByPath[filepath.ToSlash(relative)] = readErr.Error()
		}
		return nil
	})
	return errorsByPath
}

func redactBundle(root string, configuredSecrets []string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 20*1024*1024 {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil || bytes.Contains(content, []byte{0}) || !utf8.Valid(content) {
			return err
		}
		redacted := redactText(string(content), configuredSecrets)
		if redacted == string(content) {
			return nil
		}
		return os.WriteFile(path, []byte(redacted), info.Mode())
	})
}

var (
	secretAssignmentPattern = regexp.MustCompile(`(?i)\b(api[_-]?key|token|password|secret|client[_-]?secret|session[_-]?token|authorization)\b(["']?\s*[:=]\s*["']?)([^"',\s}\\\]]+)`)
	bearerPattern           = regexp.MustCompile(`(?i)\b(authorization["'\s:=]+bearer\s+)([^"',\s}\]]+)`)
	urlTokenPattern         = regexp.MustCompile(`(?i)([?&](?:token|api_key|key)=)([^&\s"']+)`)
	// Kubernetes image-pull errors can include a CDN's entire presigned URL.
	// JSON-encoded logs escape ampersands, and HTML reports encode them as entities.
	urlQueryPattern      = regexp.MustCompile(`(?i)https?://[^\s"'<>?\\]+\?(?:\\+u0026|[^\s"'<>\\])+`)
	signedQueryParameter = regexp.MustCompile(`(?i)(?:[?&]|&amp;|\\+u0026)(?:x-amz-(?:credential|signature|security-token)|akamai_signature)=[a-z0-9%._+~/-]+`)
)

func redactText(value string, configuredSecrets []string) string {
	for _, secret := range configuredSecrets {
		secret = strings.TrimSpace(secret)
		if len(secret) >= 4 {
			value = strings.ReplaceAll(value, secret, "<redacted>")
		}
	}
	if strings.Contains(value, "?") {
		value = urlQueryPattern.ReplaceAllStringFunc(value, func(raw string) string {
			if signedQueryParameter.MatchString(raw) {
				address, _, _ := strings.Cut(raw, "?")
				return address + "?<redacted>"
			}
			return raw
		})
	}
	value = bearerPattern.ReplaceAllString(value, `${1}<redacted>`)
	value = secretAssignmentPattern.ReplaceAllString(value, `${1}${2}<redacted>`)
	return urlTokenPattern.ReplaceAllString(value, `${1}<redacted>`)
}

func scanSecretFindings(root string) []secretFinding {
	patterns := []struct {
		name    string
		pattern *regexp.Regexp
	}{
		{"signed_url_query", signedQueryParameter},
		{"private_key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
		{"aws_access_key", regexp.MustCompile(`\bA(KIA|SIA)[A-Z0-9]{16}\b`)},
		{"nvidia_api_key", regexp.MustCompile(`\bnvapi-[A-Za-z0-9_-]{20,}\b`)},
		{"huggingface_token", regexp.MustCompile(`\bhf_[A-Za-z0-9]{20,}\b`)},
		{"github_token", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9_]{20,}\b`)},
		{"bearer_token", regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{12,}`)},
		{"secret_assignment", regexp.MustCompile(`(?i)\b(api[_-]?key|token|password|secret|client[_-]?secret|session[_-]?token|authorization)\b["']?\s*[:=]\s*["']?([^"',\s}\\\]]{8,})`)},
	}
	findings := make([]secretFinding, 0)
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Base(path) == "bundle-check.json" {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 20*1024*1024 {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil || bytes.Contains(content, []byte{0}) || !utf8.Valid(content) {
			return nil
		}
		relative, _ := filepath.Rel(root, path)
		for _, candidate := range patterns {
			if hasUnredactedSecretMatch(candidate.pattern, string(content)) {
				findings = append(findings, secretFinding{Path: filepath.ToSlash(relative), Pattern: candidate.name})
			}
		}
		return nil
	})
	return findings
}

func hasUnredactedSecretMatch(pattern *regexp.Regexp, value string) bool {
	for _, match := range pattern.FindAllString(value, -1) {
		if !strings.Contains(strings.ToLower(match), "<redacted>") {
			return true
		}
	}
	return false
}
