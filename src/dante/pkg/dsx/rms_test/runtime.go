// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/topology"
	"gopkg.in/yaml.v3"
)

const runtimeMarkerName = ".dante-runtime-sha256"

// embeddedRuntime contains the complete RMS test execution runtime.
//
//go:embed runtime
var embeddedRuntime embed.FS

func runtimeSHA256() (string, error) {
	generated, err := generatedRuntimeFiles()
	if err != nil {
		return "", err
	}

	paths := []string{}
	err = fs.WalkDir(embeddedRuntime, "runtime", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && !isGeneratedRuntimePath(path) {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("enumerate embedded RMS test runtime: %w", err)
	}

	sort.Strings(paths)
	hash := sha256.New()

	for _, path := range paths {
		contents, err := embeddedRuntime.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read embedded RMS test runtime file %s: %w", path, err)
		}
		_, _ = hash.Write([]byte(path))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write(contents)
		_, _ = hash.Write([]byte{0})
	}

	generatedPaths := make([]string, 0, len(generated))
	for path := range generated {
		generatedPaths = append(generatedPaths, path)
	}
	sort.Strings(generatedPaths)

	for _, path := range generatedPaths {
		_, _ = hash.Write([]byte("runtime/" + filepath.ToSlash(path)))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write(generated[path])
		_, _ = hash.Write([]byte{0})
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}

func runtimePath(req Request) (string, error) {
	digest, err := runtimeSHA256()
	if err != nil {
		return "", err
	}
	return filepath.Join(req.RuntimeDir, digest), nil
}

func stageRuntime(req Request) (string, string, error) {
	digest, err := runtimeSHA256()
	if err != nil {
		return "", "", err
	}
	destination := filepath.Join(req.RuntimeDir, digest)
	marker := filepath.Join(destination, runtimeMarkerName)
	if contents, readErr := os.ReadFile(marker); readErr == nil {
		if strings.TrimSpace(string(contents)) != digest {
			return "", "", fmt.Errorf("staged RMS test runtime marker does not match embedded runtime")
		}
		actual, hashErr := stagedRuntimeSHA256(destination)
		if hashErr != nil {
			return "", "", hashErr
		}
		if actual != digest {
			return "", "", fmt.Errorf("staged RMS test runtime contents do not match embedded runtime; remove %s and rebuild", destination)
		}
		return destination, digest, nil
	} else if !os.IsNotExist(readErr) {
		return "", "", fmt.Errorf("read staged RMS test runtime marker: %w", readErr)
	}

	if err := os.MkdirAll(req.RuntimeDir, 0o755); err != nil {
		return "", "", fmt.Errorf("create RMS test runtime directory: %w", err)
	}
	temporary, err := os.MkdirTemp(req.RuntimeDir, ".stage-")
	if err != nil {
		return "", "", fmt.Errorf("create temporary RMS test runtime: %w", err)
	}
	defer os.RemoveAll(temporary)

	if err := extractRuntime(temporary); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(temporary, runtimeMarkerName), []byte(digest+"\n"), 0o644); err != nil {
		return "", "", fmt.Errorf("write RMS test runtime marker: %w", err)
	}
	if err := os.Rename(temporary, destination); err != nil {
		if contents, readErr := os.ReadFile(marker); readErr == nil && strings.TrimSpace(string(contents)) == digest {
			actual, hashErr := stagedRuntimeSHA256(destination)
			if hashErr == nil && actual == digest {
				return destination, digest, nil
			}
		}
		return "", "", fmt.Errorf("activate staged RMS test runtime: %w", err)
	}
	return destination, digest, nil
}

func stagedRuntimeSHA256(root string) (string, error) {
	paths := []string{}
	generatedPaths := []string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if filepath.ToSlash(relative) == runtimeMarkerName {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("staged RMS test runtime contains symbolic link %s", path)
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("staged RMS test runtime contains non-regular file %s", path)
		}
		if isGeneratedRuntimePath("runtime/" + filepath.ToSlash(relative)) {
			generatedPaths = append(generatedPaths, relative)
		} else {
			paths = append(paths, relative)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("inspect staged RMS test runtime: %w", err)
	}
	sort.Strings(paths)
	sort.Strings(generatedPaths)
	hash := sha256.New()

	for _, relative := range append(paths, generatedPaths...) {
		contents, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			return "", fmt.Errorf("read staged RMS test runtime file %s: %w", relative, err)
		}
		_, _ = hash.Write([]byte("runtime/" + filepath.ToSlash(relative)))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write(contents)
		_, _ = hash.Write([]byte{0})
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}

func extractRuntime(destination string) error {
	if err := fs.WalkDir(embeddedRuntime, "runtime", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if isGeneratedRuntimePath(path) {
			return nil
		}
		relative, err := filepath.Rel("runtime", path)
		if err != nil {
			return fmt.Errorf("resolve embedded RMS test runtime path %s: %w", path, err)
		}
		if relative == "." {
			return nil
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		contents, err := embeddedRuntime.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read embedded RMS test runtime file %s: %w", path, err)
		}
		mode := fs.FileMode(0o644)
		if strings.HasPrefix(filepath.ToSlash(relative), "scripts/") {
			mode = 0o755
		}
		if err := os.WriteFile(target, contents, mode); err != nil {
			return fmt.Errorf("write staged RMS test runtime file %s: %w", target, err)
		}
		return nil
	}); err != nil {
		return err
	}
	generated, err := generatedRuntimeFiles()
	if err != nil {
		return err
	}

	for relative, contents := range generated {
		target := filepath.Join(destination, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create generated RMS test runtime directory: %w", err)
		}
		if err := os.WriteFile(target, contents, 0o644); err != nil {
			return fmt.Errorf("write generated RMS test runtime file %s: %w", target, err)
		}
	}

	return nil
}

func generatedRuntimeFiles() (map[string][]byte, error) {
	configuration, err := topology.GenerateVRNVL72(maximumRackIndex)
	if err != nil {
		return nil, fmt.Errorf("generate VR NVL72 test topology: %w", err)
	}
	var document any
	if err := yaml.Unmarshal(configuration, &document); err != nil {
		return nil, fmt.Errorf("decode generated VR NVL72 test topology: %w", err)
	}
	deploymentConfiguration, err := json.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("encode generated VR NVL72 deployment topology: %w", err)
	}
	return map[string][]byte{
		runtimeConfigPath:       configuration,
		runtimeDeployConfigPath: deploymentConfiguration,
	}, nil
}

func isGeneratedRuntimePath(path string) bool {
	cleaned := filepath.ToSlash(path)
	return cleaned == "runtime/"+runtimeConfigPath || cleaned == "runtime/"+runtimeDeployConfigPath
}
