// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nvcf provides a client for interacting with NVIDIA Cloud Functions (NVCF) API.
// It handles authentication, function management, and deployment operations.
package nvcf

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	ngc_types "github.com/nvidia/dante/src/dante/pkg/ngc/types"
	types "github.com/nvidia/dante/src/dante/pkg/nvcf/types"
	"github.com/nvidia/dante/src/dante/tasks"
)

type Client struct {
	APIKey string
	// AdminToken used by NGC to talk to NVCF
	// Useful for
	adminToken string

	UseNGC bool

	// If NcaId is present, then NVCF APIs directly
	NcaId string

	// If org and team are present, use NGC-style APIs
	Org  string
	Team string

	client dante_exec.HTTPClient

	baseURL string
	conf    types.Config
}

func NewClient(nvcf types.Config, ngc ngc_types.Config, results tasks.WorkflowResults) *Client {
	// Default values from config
	apiKey := ngc.APIKey
	adminToken := nvcf.AdminToken
	mode := nvcf.Mode
	useNGC := true

	// Use values from get-nvcf-api-key task if available
	if results.TaskResult("get-nvcf-api-key") != nil {
		if results.TaskResultString("get-nvcf-api-key", "Mode") != "" {
			mode = results.TaskResultString("get-nvcf-api-key", "Mode")
		}
		if results.TaskResultString("get-nvcf-api-key", "AdminToken") != "" {
			adminToken = results.TaskResultString("get-nvcf-api-key", "AdminToken")
		}
		if results.TaskResultString("get-nvcf-api-key", "APIToken") != "" {
			apiKey = results.TaskResultString("get-nvcf-api-key", "APIToken")
		}
	}

	// Determine useNGC based on mode
	switch mode {
	case "direct":
		useNGC = false
	case "ngc":
		useNGC = true
	}

	// Build base URL - use gateway address if available
	apiHost := nvcf.APIEndpoint.Host
	apiPort := nvcf.APIEndpoint.Port
	apiScheme := nvcf.APIEndpoint.Scheme
	if results.TaskResult("deploy-nvcf-gateway-routes") != nil && results.TaskResultString("deploy-nvcf-gateway-routes", "GatewayAddress") != "" {
		apiHost = results.TaskResultString("deploy-nvcf-gateway-routes", "GatewayAddress")
		log.Info("Using gateway address for NVCF API endpoint", "gateway", apiHost)
	}

	return &Client{
		APIKey: apiKey,

		UseNGC: useNGC,

		Org:        ngc.Org,
		Team:       ngc.Team,
		adminToken: adminToken,
		NcaId:      nvcf.NCAId,

		client: newNVCFHTTPClient(dante_exec.NewHTTPClient(&http.Client{})),

		baseURL: fmt.Sprintf("%s%s:%d", apiScheme, apiHost, apiPort),

		conf: nvcf,
	}

}

func (c *Client) doReq(method, path string, req interface{}, out interface{}) error {
	return c.doReqWithCookies(method, path, req, out, nil)
}

func (c *Client) sendReq(method, path, bearer string, req interface{}, cookies map[string][]string) (resp *http.Response, err error) {
	var body io.Reader
	if req != nil {
		jsonBody, err := json.Marshal(req)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal request body: %w", err)
		}
		body = bytes.NewBuffer(jsonBody)
	}
	if !strings.HasPrefix(path, c.conf.APIEndpoint.Scheme) {
		path = c.baseURL + path
	}

	httpReq, err := http.NewRequest(method, path, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	for cname, cvalues := range cookies {
		for _, cvalue := range cvalues {
			httpReq.AddCookie(&http.Cookie{
				Name:  cname,
				Value: cvalue,
			})
		}
	}

	httpReq.Header.Set("Authorization", "Bearer "+bearer)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("nv-ngc-org", c.Org)
	httpReq.Header.Set("nv-ngc-team", c.Team)

	resp, err = c.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// Common errors go here
var (
	ErrNotFound = errors.New("deployment not found with function/version ID")
)

func (c *Client) doReqWithCookies(method, path string, req interface{}, out interface{}, cookies map[string][]string) error {
	return c.doReqWithCookiesAndKey(method, path, c.APIKey, req, out, cookies)
}

func (c *Client) doReqWithKey(method, path, bearer string, req interface{}, out interface{}) error {
	return c.doReqWithCookiesAndKey(method, path, bearer, req, out, nil)
}

func (c *Client) doReqWithCookiesAndKey(method, path, bearer string, req interface{}, out interface{}, cookies map[string][]string) error {
	resp, err := c.sendReq(method, path, bearer, req, cookies)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if isUnhealthyStatus(resp.StatusCode) {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			log.Error("could read body during error handle: %s", err)
		}
		switch resp.StatusCode {
		case http.StatusNotFound:
			return fmt.Errorf("API request failed with status %d - %w: %s", resp.StatusCode, ErrNotFound, string(body))
		default:
			return fmt.Errorf("API request failed with status %d: %s", resp.StatusCode, string(body))
		}
	}
	o, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read body: %w", err)
	}

	if out != nil && len(o) != 0 {
		err = json.Unmarshal(o, out)
		if err != nil {
			return fmt.Errorf("failed to decode response: %w", err)
		}
	}

	return nil
}

func (c *Client) get(path string, out interface{}) error {
	return c.doReq(http.MethodGet, path, nil, out)
}

func (c *Client) post(path string, in interface{}, out interface{}) error {
	return c.doReq(http.MethodPost, path, in, out)
}

func isUnhealthyStatus(sc int) bool {
	return sc != http.StatusOK && sc != http.StatusCreated && sc != http.StatusNoContent
}

func (c *Client) getNGCPath(prefix, suffix string) string {
	path := prefix + "/orgs/" + c.Org
	// https://docs.nvidia.com/ngc/latest/ngc-deprecated-api.html#team-scoped-product-apis-deprecated-september-30-2026
	// Team-scoped product APIs are deprecated as of September 30, 2026.
	if c.Team != "" {
		log.Warn("Team-scoped product APIs are deprecated, assuming org-level path for NVCF call")
	}
	return path + suffix
}

func (c *Client) resolvePath(route string) (url, token string) {
	if !strings.HasPrefix(route, "/") {
		route = "/" + route
	}
	if c.UseNGC {
		url = c.getNGCPath("/v2", fmt.Sprintf("/nvcf%s", route))
		token = c.APIKey
	} else {
		url = fmt.Sprintf("/v2/nvcf/accounts/%s%s", c.NcaId, route)
		token = c.adminToken
	}
	return url, token
}
