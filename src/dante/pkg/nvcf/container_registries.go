// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ContainerRegistryInfo represents a container registry configured in NVCF
type ContainerRegistryInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Registry string `json:"registry,omitempty"`
}

// ListContainerRegistriesResponse contains the list of container registries
type ListContainerRegistriesResponse struct {
	Registries []ContainerRegistryInfo `json:"registries"`
}

// AddContainerRegistryRequest contains the fields needed to add a container registry
type AddContainerRegistryRequest struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type registryCredentialDetailsDTO struct {
	RegistryCredentialID   string `json:"registryCredentialId"`
	RegistryCredentialName string `json:"registryCredentialName"`
	RegistryName           string `json:"registryName"`
	RegistryHostname       string `json:"registryHostname"`
}

type listRegistryCredentialsResponse struct {
	RegistryCredentials []registryCredentialDetailsDTO `json:"registryCredentials"`
}

func (c *Client) registryCredentialsPathAndToken() (string, string) {
	if c.UseNGC {
		return "/v2/nvcf/registry-credentials", c.APIKey
	}
	return c.resolvePath("/registry-credentials")
}

func normalizeRegistryHostname(raw string) (string, error) {
	registryHostname := strings.TrimSpace(raw)
	if strings.Contains(registryHostname, "://") {
		parsed, err := url.Parse(registryHostname)
		if err != nil {
			return "", fmt.Errorf("invalid registry URL %q: %w", raw, err)
		}
		registryHostname = parsed.Host
	}
	registryHostname = strings.TrimSuffix(registryHostname, "/")
	if strings.Contains(registryHostname, "/") {
		registryHostname = strings.SplitN(registryHostname, "/", 2)[0]
	}
	return registryHostname, nil
}

// FindContainerRegistryRequest specifies the name and URL to match when searching for a registry credential.
type FindContainerRegistryRequest struct {
	Name string
	URL  string
}

// FindContainerRegistry finds a registry credential by both name and URL/hostname from an existing list.
func FindContainerRegistry(registries []ContainerRegistryInfo, req FindContainerRegistryRequest) (*ContainerRegistryInfo, error) {
	target, err := normalizeRegistryHostname(req.URL)
	if err != nil {
		return nil, err
	}

	for i := range registries {
		existing, err := normalizeRegistryHostname(registries[i].URL)
		if err != nil {
			continue
		}
		if existing == target && registries[i].Name == req.Name {
			return &registries[i], nil
		}
	}
	return nil, nil
}

// ListContainerRegistries lists all registry credentials configured for the account.
func (c *Client) ListContainerRegistries() (*ListContainerRegistriesResponse, error) {
	path, token := c.registryCredentialsPathAndToken()

	var response listRegistryCredentialsResponse
	err := c.doReqWithKey(http.MethodGet, path, token, nil, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to list container registries: %w", err)
	}

	out := &ListContainerRegistriesResponse{
		Registries: make([]ContainerRegistryInfo, 0, len(response.RegistryCredentials)),
	}
	for _, reg := range response.RegistryCredentials {
		out.Registries = append(out.Registries, ContainerRegistryInfo{
			ID:       reg.RegistryCredentialID,
			Name:     reg.RegistryCredentialName,
			URL:      reg.RegistryHostname,
			Registry: reg.RegistryName,
		})
	}
	return out, nil
}

// AddContainerRegistry adds a new container registry to the NVCF account.
func (c *Client) AddContainerRegistry(req AddContainerRegistryRequest) error {
	path, token := c.registryCredentialsPathAndToken()
	registryHostname, err := normalizeRegistryHostname(req.URL)
	if err != nil {
		return err
	}

	// NVCF expects secret.value to be base64("username:password")
	secret := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%s", req.Username, req.Password)))
	payload := map[string]interface{}{
		"registryHostname": registryHostname,
		"artifactTypes":    []string{"CONTAINER"},
		"secret": map[string]interface{}{
			"name":  req.Name,
			"value": secret,
		},
	}

	err = c.doReqWithKey(http.MethodPost, path, token, payload, nil)
	if err != nil {
		return fmt.Errorf("failed to add container registry: %w", err)
	}
	return nil
}

// DeleteContainerRegistry removes a container registry credential by ID.
func (c *Client) DeleteContainerRegistry(registryCredentialID string) error {
	if strings.TrimSpace(registryCredentialID) == "" {
		return fmt.Errorf("registry credential ID cannot be empty")
	}
	path, token := c.registryCredentialsPathAndToken()
	path = fmt.Sprintf("%s/%s", path, url.PathEscape(registryCredentialID))
	err := c.doReqWithKey(http.MethodDelete, path, token, nil, nil)
	if err != nil {
		return fmt.Errorf("failed to delete container registry %q: %w", registryCredentialID, err)
	}
	return nil
}
