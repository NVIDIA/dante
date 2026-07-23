// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_nvcf_api_key

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/clock"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/uuid"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/get_nvcf_api_key/types"
)

const (
	TaskName    = "get-nvcf-api-key"
	Description = "Generates NVCF API key from API Keys service"

	// Retry configuration for API operations
	maxRetries    = 5
	retryInterval = 5 * time.Second
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing get-nvcf-api-key")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.GetNvcfApiKey,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: GetNvcfAPIKey skipped")
		return r, nil
	}
	if t.conf.RegistryRepository == "" {
		return r, fmt.Errorf("registry_repository is required for utility images")
	}

	result := &types.Result{
		Mode: "direct",
	}

	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	log.Info("Generating admin JWT token from OpenBao...")
	adminToken, err := t.generateAdminToken(k)
	if err != nil {
		return r, fmt.Errorf("failed to generate admin token: %w", err)
	}
	result.AdminToken = adminToken
	log.Info("Admin token generated successfully")

	// If skip_generate_key is true, return the NGC API key from workflow config
	if t.conf.SkipGenerateKey != nil && *t.conf.SkipGenerateKey {
		log.Notice("Skipping API key generation - using NGC API key from workflow configuration")

		if t.workflowConf.NGC.APIKey == "" {
			return r, fmt.Errorf("skip_generate_key is true but NGC.APIKey is empty - provide an NGC API key in workflow config")
		}

		result.APIToken = t.workflowConf.NGC.APIKey
		log.Info("Using NGC API key from workflow configuration", "key_length", len(result.APIToken))

		r.GetNvcfApiKey = result
		return r, nil
	}

	// Clear existing API keys if requested
	if t.conf.ClearBeforeGenerate {
		log.Info("Clearing existing API keys before generating new one...")
		existingKeys, err := t.listAPIKeys(k)
		if err != nil {
			log.Warn("Failed to list existing API keys for deletion", "error", err)
		} else if len(existingKeys) > 0 {
			log.Info("Deleting existing API keys", "count", len(existingKeys))
			for _, key := range existingKeys {
				if key.ID != "" {
					if err := t.deleteAPIKey(k, key.ID); err != nil {
						log.Warn("Failed to delete API key", "key_id", key.ID, "error", err)
					} else {
						log.Info("Deleted API key", "key_id", key.ID)
					}
				}
			}
		} else {
			log.Info("No existing API keys to delete")
		}
	}

	log.Info("Generating API key from API Keys service...")
	apiToken, err := t.generateAPIKey(k)
	if err != nil {
		return r, fmt.Errorf("failed to generate API key: %w", err)
	}
	result.APIToken = apiToken
	log.Info("API key generated successfully")

	r.GetNvcfApiKey = result
	return r, nil
}

// generateAdminToken generates an admin JWT token from OpenBao
func (t Task) generateAdminToken(k kubectl.Client) (string, error) {
	namespace := t.conf.OpenbaoNamespace

	// Get the root token from the secret
	stdout, stderr, err := k.Exec("get", "secret", "openbao-server-root-token",
		"-n", namespace,
		"-o", "'jsonpath={.data.root_token}'")
	if err != nil {
		return "", fmt.Errorf("failed to get OpenBao root token: %w\nstderr: %s", err, stderr)
	}

	rootToken, err := base64.StdEncoding.DecodeString(string(stdout))
	if err != nil {
		return "", fmt.Errorf("failed to decode root token secret")
	}
	if len(rootToken) == 0 {
		return "", fmt.Errorf("OpenBao root token is empty")
	}

	// Execute command in OpenBao pod to generate admin token
	stdout, stderr, err = k.Exec("exec", "openbao-server-0",
		"-c", "openbao",
		"-n", namespace,
		"--",
		"env", fmt.Sprintf("BAO_TOKEN=%s", string(rootToken)),
		"bao", "write", "-f", "services/nvcf-api/jwt/sign/nvcf-api-admin")
	if err != nil {
		return "", fmt.Errorf("failed to generate admin JWT: %w\nstderr: %s", err, stderr)
	}

	// Parse the token from the output using regex (format: "token       <token_value>")
	tokenRegex := regexp.MustCompile(`(?m)^token\s+(\S+)`)
	matches := tokenRegex.FindStringSubmatch(string(stdout))
	if len(matches) < 2 {
		return "", fmt.Errorf("failed to parse admin token from OpenBao output: %s", string(stdout))
	}

	return matches[1], nil
}

// APIKey represents a single API key from the API Keys service
type APIKey struct {
	ID                 string   `json:"id"`
	Value              string   `json:"value"`
	Status             string   `json:"status"`
	OwnerType          string   `json:"owner_type"`
	OwnerID            string   `json:"owner_id"`
	IssuerServiceID    string   `json:"issuer_service_id"`
	AudienceServiceIDs []string `json:"audience_service_ids"`
	Description        string   `json:"description"`
	CreatedAt          string   `json:"created_at"`
	ExpiresAt          string   `json:"expires_at"`
}

// APIKeysListResponse represents the response from listing API keys
type APIKeysListResponse struct {
	Keys []APIKey `json:"keys"`
}

// listAPIKeys lists all existing API keys from the API Keys service
func (t Task) listAPIKeys(k kubectl.Client) ([]APIKey, error) {
	namespace := t.conf.APIKeysNamespace
	apiKeysServiceURL := fmt.Sprintf("http://api-keys.%s.svc.cluster.local:8080", namespace)

	// Execute curl command in a temporary pod
	utilityImage := fmt.Sprintf("%s/%s/alpine-k8s:1.30.12", t.conf.RegistryHost, t.conf.RegistryRepository)
	podName := fmt.Sprintf("list-api-keys-%s", uuid.NewStringForKey("get-nvcf-api-key:list"))

	// Create overrides JSON to specify imagePullSecrets
	overrides := fmt.Sprintf(`'{"spec":{"imagePullSecrets":[{"name":"%s"}]}}'`, t.conf.Secrets.Name)

	stdout, stderr, err := execWithRetry(k, "run",
		podName,
		"--image="+utilityImage,
		"--rm", "-i", "--restart=Never", "--quiet",
		"-n", namespace,
		"--overrides", overrides,
		"--",
		"curl", "-s", "-X", "GET",
		apiKeysServiceURL+"/v1/keys",
		"--header", "'Content-Type: application/json'",
		"--header", "'Key-Issuer-Service: nvcf-api'",
		"--header", "'Key-Issuer-Id: nvidia-cloud-functions-ncp-service-id-aketm'",
		"--header", "'Key-Owner-Id: svc@nvcf-api.local'")
	if err != nil {
		return nil, fmt.Errorf("failed to list API keys: %w\nstderr: %s", err, stderr)
	}

	// Parse the API keys list from JSON response
	var response APIKeysListResponse
	if err := json.Unmarshal(stdout, &response); err != nil {
		return nil, fmt.Errorf("failed to unmarshal API keys list response: %w\nresponse: %s", err, string(stdout))
	}

	log.Info("Parsed API keys", "count", len(response.Keys))
	return response.Keys, nil
}

// deleteAPIKey deletes an API key by its ID
func (t Task) deleteAPIKey(k kubectl.Client, keyID string) error {
	namespace := t.conf.APIKeysNamespace
	apiKeysServiceURL := fmt.Sprintf("http://api-keys.%s.svc.cluster.local:8080", namespace)

	// Execute curl command in a temporary pod
	utilityImage := fmt.Sprintf("%s/%s/alpine-k8s:1.30.12", t.conf.RegistryHost, t.conf.RegistryRepository)
	podName := fmt.Sprintf("delete-api-key-%s", uuid.NewStringForKey("get-nvcf-api-key:delete:"+keyID))

	// Create overrides JSON to specify imagePullSecrets
	overrides := fmt.Sprintf(`'{"spec":{"imagePullSecrets":[{"name":"%s"}]}}'`, t.conf.Secrets.Name)

	stdout, stderr, err := execWithRetry(k, "run",
		podName,
		"--image="+utilityImage,
		"--rm", "-i", "--restart=Never", "--quiet",
		"-n", namespace,
		"--overrides", overrides,
		"--",
		"curl", "-s", "-X", "DELETE",
		apiKeysServiceURL+"/v1/keys/"+keyID,
		"--header", "'Content-Type: application/json'",
		"--header", "'Key-Issuer-Service: nvcf-api'",
		"--header", "'Key-Issuer-Id: nvidia-cloud-functions-ncp-service-id-aketm'",
		"--header", "'Key-Owner-Id: svc@nvcf-api.local'")
	if err != nil {
		return fmt.Errorf("failed to delete API key %s: %w\nstderr: %s", keyID, err, stderr)
	}

	log.Debug("DeleteAPIKey response", "key_id", keyID, "response", string(stdout))
	return nil
}

// generateAPIKey generates an API key from the API Keys service
func (t Task) generateAPIKey(k kubectl.Client) (string, error) {
	namespace := t.conf.APIKeysNamespace

	// Create a temporary pod to make the API call
	apiKeysServiceURL := fmt.Sprintf("http://api-keys.%s.svc.cluster.local:8080", namespace)

	// Parse duration from config
	duration, err := parseDuration(t.conf.Duration)
	if err != nil {
		return "", fmt.Errorf("failed to parse duration '%s': %w", t.conf.Duration, err)
	}

	// Build the JSON payload for API key creation
	keyDataMap := map[string]any{
		"description": "Auto-generated key from get-nvcf-api-key",
		"expires_at":  clock.Now().Add(duration).Format(time.RFC3339),
		"authorizations": map[string]any{
			"policies": []map[string]any{
				{
					"aud":     "nvidia-cloud-functions-ncp-service-id-aketm",
					"auds":    []string{"nvidia-cloud-functions-ncp-service-id-aketm"},
					"product": "nv-cloud-functions",
					"resources": []map[string]string{
						{"id": "*", "type": "account-functions"},
						{"id": "*", "type": "authorized-functions"},
					},
					"scopes": t.conf.Scopes,
				},
			},
		},
		"audience_service_ids": []string{"nvidia-cloud-functions-ncp-service-id-aketm"},
	}

	keyDataJSON, err := json.Marshal(keyDataMap)
	if err != nil {
		return "", fmt.Errorf("failed to marshal API key request: %w", err)
	}

	// Execute curl command in a temporary pod
	utilityImage := fmt.Sprintf("%s/%s/alpine-k8s:1.30.12", t.conf.RegistryHost, t.conf.RegistryRepository)

	// Generate a unique pod name using UUID
	podName := fmt.Sprintf("generate-api-key-%s", uuid.NewStringForKey("get-nvcf-api-key:generate"))

	// Create overrides JSON to specify imagePullSecrets
	overrides := fmt.Sprintf(`'{"spec":{"imagePullSecrets":[{"name":"%s"}]}}'`, t.conf.Secrets.Name)

	stdout, stderr, err := execWithRetry(k, "run",
		podName,
		"--image="+utilityImage,
		"--rm", "-i", "--restart=Never", "--quiet",
		"-n", namespace,
		"--overrides", overrides,
		"--",
		"curl", "-s", "-X", "POST",
		apiKeysServiceURL+"/v1/keys",
		"--header", "'Content-Type: application/json'",
		"--header", "'Key-Issuer-Service: nvcf-api'",
		"--header", "'Key-Issuer-Id: nvidia-cloud-functions-ncp-service-id-aketm'",
		"--header", "'Key-Owner-Id: svc@nvcf-api.local'",
		"--data", fmt.Sprintf("'%s'", string(keyDataJSON)))
	if err != nil {
		return "", fmt.Errorf("failed to issue API key: %w\nstderr: %s", err, stderr)
	}

	// Parse the API key from JSON response using json.Unmarshal
	var response map[string]any
	if err := json.Unmarshal(stdout, &response); err != nil {
		return "", fmt.Errorf("failed to unmarshal API key response: %w\nresponse: %s", err, string(stdout))
	}

	// Extract the "value" field from the response
	value, ok := response["value"].(string)
	if !ok || value == "" {
		return "", fmt.Errorf("API key 'value' field missing or invalid in response: %s", string(stdout))
	}

	return value, nil
}

func parseDuration(s string) (time.Duration, error) {
	// Support "d" unit for days by converting to hours
	re := regexp.MustCompile(`(\d+)d`)
	s = re.ReplaceAllStringFunc(s, func(m string) string {
		days, _ := strconv.Atoi(m[:len(m)-1])
		return fmt.Sprintf("%dh", days*24)
	})
	return time.ParseDuration(s)
}

// execWithRetry executes a kubectl command with retries on failure or empty response
func execWithRetry(k kubectl.Client, args ...string) ([]byte, string, error) {
	var stdout, stderrBytes []byte
	var err error

	for attempt := 1; attempt <= maxRetries; attempt++ {
		stdout, stderrBytes, err = k.Exec(args...)
		if err == nil && len(stdout) > 0 {
			return stdout, string(stderrBytes), nil
		}

		if attempt < maxRetries {
			if err != nil {
				log.Warn("kubectl exec failed, retrying...", "attempt", attempt, "max_retries", maxRetries, "error", err)
			} else if len(stdout) == 0 {
				log.Warn("kubectl exec returned empty response, retrying...", "attempt", attempt, "max_retries", maxRetries)
			}
			time.Sleep(retryInterval)
		}
	}

	stderr := string(stderrBytes)
	if err != nil {
		return stdout, stderr, fmt.Errorf("failed after %d retries: %w", maxRetries, err)
	}
	if len(stdout) == 0 {
		return stdout, stderr, fmt.Errorf("empty response after %d retries", maxRetries)
	}
	return stdout, stderr, nil
}
