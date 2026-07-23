// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package container_registry provides utilities for checking access to container registries.
// It supports Docker registries (NVCR, GHCR, DockerHub) and validates image accessibility.
package container_registry

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	at "github.com/nvidia/dante/src/dante/tasks/validate_artifact_repos/types"
)

/*******************************************************************
*
* public
*
********************************************************************/

var RegistryURLMap = map[at.Registry]string{
	at.NVCR:      "https://nvcr.io",
	at.GHCR:      "https://ghcr.io",
	at.DockerHub: "https://registry.hub.docker.com",
}

var RegistryAuthURLMap = map[at.Registry]string{
	at.NVCR:      "https://authn.nvidia.com",
	at.GHCR:      "https://ghcr.io",
	at.DockerHub: "https://auth.docker.io",
}

type ImageCheckResult struct {
	Image at.DockerImage
	Err   error
}

type HelmCheckResult struct {
	URL string
	Err error
}

type URLCheckResult struct {
	URL string
	Err error
}

var QueryTimeout int = 10    // Timeout (seconds) for HTTP queries
var NumRetries int = 5       // Number of retries for HTTP queries
var RetryBackoffTime int = 5 // Number of seconds to wait before trying again

// CloneRequest creates a deep copy of the original request.
func CloneRequest(req *http.Request) (*http.Request, error) {
	var bodyCopy io.ReadCloser
	if req.Body != nil {
		// Read the original body into a buffer.
		bodyBytes, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		// Restore the original body so it can be used again.
		req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		// Create a new ReadCloser for the cloned request.
		bodyCopy = io.NopCloser(bytes.NewReader(bodyBytes))
	}

	// Clone the request.
	clonedReq := req.Clone(req.Context())
	clonedReq.Body = bodyCopy

	return clonedReq, nil
}

func ExecuteHTTPRequestWithRetry(req *http.Request) (*http.Response, error) {
	client := &http.Client{
		Timeout: time.Duration(QueryTimeout) * time.Second,
	}

	var lastStatusCode int
	var lastDoError error
	for i := 1; i <= NumRetries; i++ {
		reqCopy, err := CloneRequest(req) // Create a deep copy of the request because it cannot be reused.
		if err != nil {
			return nil, fmt.Errorf("unable to create a copy of the request: %v", err)
		}
		resp, err := client.Do(reqCopy)

		if err != nil {
			log.Warn(fmt.Sprintf("Attempt %v to query %v failed: %v", i, req.URL, err))
			lastDoError = err
		} else {
			if resp.StatusCode != http.StatusOK {
				log.Warn(fmt.Sprintf("Attempt %v to query %v returned with status code %v", i, req.URL, resp.StatusCode))
				lastStatusCode = resp.StatusCode
				resp.Body.Close()
			} else {
				return resp, nil
			}
		}

		if i < NumRetries {
			// Wait some time before trying again.
			time.Sleep(time.Duration(RetryBackoffTime) * time.Second)
		}
	}

	if lastStatusCode != 0 {
		return nil, fmt.Errorf("failed to query %v - reached maximum number of attempts (last status %v)", req.URL, lastStatusCode)
	}
	if lastDoError != nil {
		return nil, fmt.Errorf("failed to query %v - reached maximum number of attempts (last error: %v)", req.URL, lastDoError)
	}
	return nil, fmt.Errorf("failed to query %v - reached maximum number of attempts", req.URL)
}

// FetchImagePullAccessToken requests an access token from registry that can be used to pull the target image.
func FetchImagePullAccessToken(image at.DockerImage, ngcAPIKey string) (string, error) {
	// Unless specified otherwise, the service parameter should be `registry`
	if image.Service == "" {
		image.Service = "registry"
	}

	authEndpoint := fmt.Sprintf(
		"%s/token?service=%s&scope=repository:%s:pull",
		RegistryAuthURLMap[image.Registry], image.Service, image.Image,
	)

	req, err := http.NewRequest(http.MethodGet, authEndpoint, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %v", err)
	}

	// NVCR requires authentication, while other registries don't.
	if image.Registry == at.NVCR {
		apiKeyEncoded := base64.StdEncoding.EncodeToString([]byte("$oauthtoken:" + ngcAPIKey))
		req.Header.Set("Authorization", "Basic "+apiKeyEncoded)
	}

	authResp, err := ExecuteHTTPRequestWithRetry(req)
	if err != nil {
		return "", fmt.Errorf("error from execution of HTTP request: %v", err)
	}
	defer authResp.Body.Close()

	var authData map[string]interface{}
	body, err := io.ReadAll(authResp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body: %v", err)
	}
	err = json.Unmarshal(body, &authData)
	if err != nil {
		return "", fmt.Errorf("JSON parsing failed: %v", err)
	}
	accessToken, ok := authData["token"].(string)
	if !ok {
		return "", fmt.Errorf("failed to get access token in response")
	}

	return accessToken, nil
}

// DockerCheckAccessToImageManifest returns nil if the token does have access to the manifest file associated with the image.
func DockerCheckAccessToImageManifest(image at.DockerImage, accessToken string) error {
	manifestURL := fmt.Sprintf(
		"%s/v2/%s/manifests/%s",
		RegistryURLMap[image.Registry], image.Image, image.Tag,
	)
	req, err := http.NewRequest(http.MethodGet, manifestURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	manifestResp, err := ExecuteHTTPRequestWithRetry(req)
	if err != nil {
		return fmt.Errorf("error from execution of HTTP request: %v", err)
	}
	defer manifestResp.Body.Close()
	// We only need to know whether the query suceeded, regardless of
	// the content of the response.
	return nil
}

// NGCCheckAccessToImageManifest returns nil if the token does have access to the manifest file associated with the image.
func NGCCheckAccessToImageManifest(image at.DockerImage, ngcAPIKey string) error {
	components := strings.Split(image.Image, "/")
	if len(components) != 3 {
		return fmt.Errorf("invalid NGC image format. Expected format: org/team/repo")
	}

	org, team, repo := components[0], components[1], components[2]
	url := fmt.Sprintf("https://api.ngc.nvidia.com/v2/org/%s/team/%s/repos/%s/images/%s", org, team, repo, image.Tag)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %v", err)
	}

	req.Header.Set("Authorization", "Bearer "+ngcAPIKey)

	resp, err := ExecuteHTTPRequestWithRetry(req)
	if err != nil {
		return fmt.Errorf("error from execution of HTTP request: %v", err)
	}
	defer resp.Body.Close()
	// We only need to know whether the query suceeded, regardless of
	// the content of the response.
	return nil
}

func CheckImageAccess(image at.DockerImage, wg *sync.WaitGroup, ngcAPIKey string, result chan<- ImageCheckResult) {
	defer wg.Done()

	// If the image is from the public NGC Catalog (denoted by the "nvidia/" prefix), then we use
	// the NGC API endpoints. Otherwise, we use the standard Docker endpoints.
	if image.Registry == at.NVCR && strings.HasPrefix(image.Image, "nvidia/") {
		// We check whether one has access to an image by checking whether
		// one has access to the `manifest.json` file associated with the image.
		err := NGCCheckAccessToImageManifest(image, ngcAPIKey)
		result <- ImageCheckResult{Image: image, Err: err}
		return
	} else {
		// Get access token from the respective container registry.
		accessToken, err := FetchImagePullAccessToken(image, ngcAPIKey)
		if err != nil {
			result <- ImageCheckResult{Image: image, Err: err}
			return
		}
		err = DockerCheckAccessToImageManifest(image, accessToken)
		result <- ImageCheckResult{Image: image, Err: err}
		return
	}
}

func NGCCheckHelmAccess(url string, wg *sync.WaitGroup, ngcAPIKey string, result chan<- HelmCheckResult) {
	defer wg.Done()

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		result <- HelmCheckResult{URL: url, Err: fmt.Errorf("failed to create request: %v", err)}
		return
	}

	req.SetBasicAuth("$oauthtoken", ngcAPIKey)

	resp, err := ExecuteHTTPRequestWithRetry(req)
	if err != nil {
		result <- HelmCheckResult{URL: url, Err: fmt.Errorf("error from execution of HTTP request: %v", err)}
		return
	}
	defer resp.Body.Close()
	result <- HelmCheckResult{URL: url, Err: nil}
}

func CheckURLReachability(url string, wg *sync.WaitGroup, result chan<- URLCheckResult) {
	defer wg.Done()

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		result <- URLCheckResult{URL: url, Err: fmt.Errorf("bad request: %v", err)}
		return
	}
	resp, err := ExecuteHTTPRequestWithRetry(req)
	if err != nil {
		result <- URLCheckResult{URL: url, Err: fmt.Errorf("error from execution of HTTP request: %v", err)}
		return
	}
	defer resp.Body.Close()
	result <- URLCheckResult{URL: url, Err: nil}
}
