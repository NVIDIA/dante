// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_nvcf_api_key

// SecretsConfig contains configuration for creating image pull secrets
type SecretsConfig struct {
	Create   bool   `yaml:"create" default:"true" helptext:"Whether to create the image pull secret"`
	Name     string `yaml:"name" default:"ngc-registry" helptext:"Name of the image pull secret"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Registry username"`
	Password string `yaml:"password" helptext:"Registry password/token"`
}

// Config contains configuration for getting NVCF API keys and tokens
type Config struct {
	Skip bool `yaml:"skip" default:"false" helptext:"Skip this task entirely"`

	// Registry configuration for pulling utility images
	RegistryHost       string        `yaml:"registry_host" default:"nvcr.io" helptext:"Container registry hostname"`
	RegistryRepository string        `yaml:"registry_repository" default:"" helptext:"Base repository path"`
	Secrets            SecretsConfig `yaml:"secrets" helptext:"Configuration for image pull secrets"`

	// Namespace overrides (use defaults if not specified)
	OpenbaoNamespace string `yaml:"openbao_namespace" default:"vault-system" helptext:"Override OpenBao namespace"`
	APIKeysNamespace string `yaml:"apikeys_namespace" default:"api-keys" helptext:"Override API Keys service namespace"`

	// API Key scopes
	Scopes []string `yaml:"scopes" default:"invoke_function,list_functions,queue_details,list_functions_details" helptext:"List of scopes to include in the generated API key"`

	// Key management
	ClearBeforeGenerate bool   `yaml:"clear_before_generate" default:"false" helptext:"If true, delete all existing API keys before generating a new one"`
	Duration            string `yaml:"duration" default:"168h" helptext:"Duration for which the API key will be valid (e.g., 24h, 168h, 720h)"`
	SkipGenerateKey     *bool  `yaml:"skip_generate_key" default:"false" helptext:"If true, return the NGC API key from workflow NGC.APIKey config instead of generating a new one from the API Keys service"`
}

// Result contains the generated tokens
type Result struct {
	Mode       string `yaml:"mode" helptext:"NVCF mode (always 'direct' for self-hosted control plane)"`
	AdminToken string `yaml:"admin_token" helptext:"Generated admin JWT token for administrative operations"`
	APIToken   string `yaml:"api_token" helptext:"Generated API key for making NVCF API calls"`
}
