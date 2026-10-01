// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcatalog

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	"gopkg.in/yaml.v3"
)

const maximumArchiveBytes = 512 << 20

type chartMetadata struct {
	Name         string `yaml:"name"`
	Version      string `yaml:"version"`
	Dependencies []struct {
		Name  string `yaml:"name"`
		Alias string `yaml:"alias"`
	} `yaml:"dependencies"`
}

func archiveFiles(payload []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	files := map[string][]byte{}
	var total int64
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		// Git's global PAX commit comment has no file payload.
		if header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := strings.TrimPrefix(header.Name, "./")
		if header.Typeflag == tar.TypeDir {
			if !fs.ValidPath(strings.TrimSuffix(name, "/")) {
				return nil, fmt.Errorf("invalid chart directory %q", name)
			}
			continue
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return nil, fmt.Errorf("unsupported chart archive entry %q", name)
		}
		if !fs.ValidPath(name) || strings.Contains(name, "\\") {
			return nil, fmt.Errorf("invalid chart archive path %q", name)
		}
		if header.Size < 0 || header.Size > maximumArchiveBytes || total+header.Size > maximumArchiveBytes {
			return nil, fmt.Errorf("chart archive exceeds size limit")
		}
		content, err := io.ReadAll(io.LimitReader(reader, header.Size+1))
		if err != nil {
			return nil, err
		}
		if int64(len(content)) != header.Size {
			return nil, fmt.Errorf("truncated chart archive entry %q", name)
		}
		total += header.Size
		if previous, exists := files[name]; exists && !bytes.Equal(previous, content) {
			return nil, fmt.Errorf("conflicting duplicate chart archive path %q", name)
		}
		files[name] = content
	}
	return files, nil
}

func extractArchive(payload []byte, destination string) error {
	files, err := archiveFiles(payload)
	if err != nil {
		return err
	}
	return writeFiles(destination, files)
}

func packFiles(files map[string][]byte, filename string) error {
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return err
	}
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	keys := make([]string, 0, len(files))
	for key := range files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, name := range keys {
		content := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0644, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := tw.Write(content); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return os.WriteFile(filename, buffer.Bytes(), 0600)
}

func archiveDigest(filename string) ([32]byte, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return [32]byte{}, err
	}
	return payloadDigest(data, 0)
}

func payloadDigest(data []byte, depth int) ([32]byte, error) {
	if depth > 32 {
		return [32]byte{}, fmt.Errorf("chart dependency nesting exceeds limit")
	}
	files, err := archiveFiles(data)
	if err != nil {
		return [32]byte{}, err
	}
	keys := make([]string, 0, len(files))
	for key := range files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	hash := sha256.New()
	for _, name := range keys {
		content := files[name]
		if strings.Contains(name, "/charts/") && strings.HasSuffix(name, ".tgz") {
			nested, err := payloadDigest(content, depth+1)
			if err != nil {
				return [32]byte{}, err
			}
			content = nested[:]
		}
		// Tar timestamps, uid/gid and gzip headers are not chart payload.
		fmt.Fprintf(hash, "%d:%s:%d:", len(name), name, len(content))
		_, _ = hash.Write(content)
	}
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	return digest, nil
}

func sameArchive(first, second string) (bool, error) {
	left, err := archiveDigest(first)
	if err != nil {
		return false, err
	}
	right, err := archiveDigest(second)
	return left == right, err
}

// visitPackagedCharts preserves the parent archive and packages each bundled
// child with its own original metadata. It covers both unpacked dependency
// directories and nested .tgz packages, including disabled optional children.
func visitPackagedCharts(ctx context.Context, archive, destination string, metadata func(context.Context, string) (chartcache.Chart, error), visit func(string, chartcache.Chart, bool) error) error {
	return visitPackage(ctx, archive, destination, metadata, visit, 0, false)
}

func visitPackage(ctx context.Context, archive, destination string, metadata func(context.Context, string) (chartcache.Chart, error), visit func(string, chartcache.Chart, bool) error, depth int, directoryChild bool) error {
	if depth > 32 {
		return fmt.Errorf("chart dependency nesting exceeds limit")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	payload, err := os.ReadFile(archive)
	if err != nil {
		return err
	}
	files, err := archiveFiles(payload)
	if err != nil {
		return err
	}
	var root string
	for name := range files {
		if path.Base(name) == "Chart.yaml" && strings.Count(name, "/") == 1 {
			if root != "" {
				return fmt.Errorf("chart archive has multiple roots")
			}
			root = path.Dir(name)
		}
	}
	if root == "" {
		return fmt.Errorf("chart archive has no root Chart.yaml")
	}
	var header chartMetadata
	if err := yaml.Unmarshal(files[root+"/Chart.yaml"], &header); err != nil {
		return err
	}
	if header.Name == "" || header.Version == "" {
		return fmt.Errorf("packaged chart requires name and version")
	}
	meta, err := metadata(ctx, archive)
	if err != nil {
		return err
	}
	children := map[string]map[string][]byte{}
	nested := map[string][]byte{}
	prefix := root + "/charts/"
	for filename, content := range files {
		if !strings.HasPrefix(filename, prefix) {
			continue
		}
		relative := strings.TrimPrefix(filename, prefix)
		first, rest, subdir := strings.Cut(relative, "/")
		if !subdir {
			if strings.HasSuffix(first, ".tgz") {
				nested[first] = content
			}
			continue
		}
		if children[first] == nil {
			children[first] = map[string][]byte{}
		}
		children[first][first+"/"+rest] = content
	}
	present := map[string]bool{}
	for key, content := range children {
		var child chartMetadata
		if err := yaml.Unmarshal(content[key+"/Chart.yaml"], &child); err != nil {
			return err
		}
		if child.Name == "" {
			continue
		} // Non-chart files below charts/ are not dependencies.
		present[key] = true
		present[child.Name] = true
		// The folder may be an alias. OCI package roots use the genuine name.
		renamed := map[string][]byte{}
		for name, data := range content {
			renamed[child.Name+"/"+strings.TrimPrefix(name, key+"/")] = data
		}
		childPath := filepath.Join(destination, safeName(key), safeName(child.Name+"-"+child.Version)+".tgz")
		if err := packFiles(renamed, childPath); err != nil {
			return err
		}
		if err := visitPackage(ctx, childPath, filepath.Join(destination, safeName(key)), metadata, visit, depth+1, true); err != nil {
			return err
		}
	}
	for filename, payload := range nested {
		childPath := filepath.Join(destination, filename)
		if err := os.MkdirAll(destination, 0700); err != nil {
			return err
		}
		if err := os.WriteFile(childPath, payload, 0600); err != nil {
			return err
		}
		child, err := metadata(ctx, childPath)
		if err != nil {
			return err
		}
		present[child.Name] = true
		if err := visitPackage(ctx, childPath, filepath.Join(destination, safeName(child.Name)), metadata, visit, depth+1, false); err != nil {
			return err
		}
	}
	for _, dep := range header.Dependencies {
		name := dep.Name
		if dep.Alias != "" {
			name = dep.Alias
		}
		if !present[name] && !present[dep.Name] {
			return fmt.Errorf("chart %s:%s does not bundle required dependency %s", header.Name, header.Version, name)
		}
	}
	return visit(archive, meta, directoryChild)
}
