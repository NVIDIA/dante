// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package image

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/nvidia/dante/src/vm/internal/buildinput"
)

const maxRemoteCacheInputBytes = 1 << 20

// Remote inputs are small, public checksum manifests, never disk images. Fetch
// before local/registry cache lookup so a moving upstream release changes the key.
func (s ImageService) remoteCacheInputs(ctx context.Context, directory string, inputs []string, arguments map[string]string, sources *[]buildinput.Source) error {
	for index, input := range inputs {
		key := fmt.Sprintf("vm_cache_remote_input_%d", index)
		if validFixedChecksum(input) {
			arguments[key] = input
			continue
		}
		location := strings.TrimPrefix(input, "file:")
		if strings.HasPrefix(location, "https://") {
			body, err := s.fetchRemoteCacheInput(ctx, location)
			if err != nil {
				return fmt.Errorf("resolve remote cache input %d: %w", index, err)
			}
			digest := sha256.Sum256(body)
			arguments[key] = location + "\nsha256:" + hex.EncodeToString(digest[:])
			continue
		}
		if !strings.HasPrefix(input, "file:") || location == "" || strings.Contains(location, "://") {
			return fmt.Errorf("remote cache input %d must be a public HTTPS checksum URL, file: path, or fixed algorithm:hex checksum", index)
		}
		path := location
		if !filepath.IsAbs(path) {
			path = filepath.Join(directory, path)
		}
		source, err := cacheFileSource(key, path)
		if err != nil {
			return fmt.Errorf("resolve local checksum input %d: %w", index, err)
		}
		*sources = append(*sources, source)
		arguments[key] = "content:" + key
	}
	return nil
}

func validFixedChecksum(value string) bool {
	algorithm, digest, ok := strings.Cut(value, ":")
	length := map[string]int{"md5": 32, "sha1": 40, "sha256": 64, "sha512": 128}[algorithm]
	if !ok || length == 0 || len(digest) != length {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func publicChecksumURL(value *url.URL) bool {
	return value.Scheme == "https" && value.Host != "" && value.User == nil && value.RawQuery == "" && value.Fragment == ""
}

func (s ImageService) fetchRemoteCacheInput(ctx context.Context, location string) ([]byte, error) {
	parsed, err := url.Parse(location)
	if err != nil || !publicChecksumURL(parsed) {
		return nil, fmt.Errorf("checksum URL must use HTTPS without credentials, query parameters, or a fragment")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create checksum manifest request")
	}
	client := http.Client{}
	if s.cacheHTTPClient != nil {
		client = *s.cacheHTTPClient
	}
	client.CheckRedirect = func(next *http.Request, previous []*http.Request) error {
		if !publicChecksumURL(next.URL) || len(previous) >= 10 {
			return fmt.Errorf("checksum manifest redirect is invalid")
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("fetch checksum manifest")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("checksum manifest returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxRemoteCacheInputBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read checksum manifest")
	}
	if len(body) == 0 || len(body) > maxRemoteCacheInputBytes {
		return nil, fmt.Errorf("checksum manifest must contain 1 to %d bytes", maxRemoteCacheInputBytes)
	}
	return body, nil
}
