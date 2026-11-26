// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_artifact_repos

import (
	"fmt"
	"strings"
	"sync"

	cr "github.com/nvidia/dante/src/dante/pkg/container_registry"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/validate_artifact_repos/types"
)

const (
	TaskName    = "validate-artifact-repos"
	Description = "Validate artifact repository access"
)

type Task struct {
	conf    types.Config
	clients tasks.ClientConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {

	t := Task{
		conf:    conf.Tasks.ValidateArtifactRepos,
		clients: conf.Clients(),
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentEKS:
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentMicrok8s:
	case tasks.EnvironmentGenericK8s:
	default:
		t.conf.Skip = true
		log.Notice("ValidateArtifactRepos not implemented for environment", "env", conf.Global.Environment)
		return t, nil
	}
	t.validateOptions(conf)
	return t, nil
}

func (t Task) validateOptions(conf tasks.WorkflowConfig) {
	if conf.NGC.APIKey == "" {
		log.Suggestion("NGC API Key required to validate NGC Access", &conf, &conf.NGC.APIKey, "nvapi-XXXXXXXX")
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: ValidateArtifactRepos skipped")
		return r, nil
	}
	r.ValidateArtifactRepos = &types.Result{}

	// TODO: Move these lists to the config file
	registries := []string{
		"https://ngc.nvidia.com/",
		"https://www.docker.io/",
		"https://www.github.com/",
		"https://www.github.io/",
		"https://raw.githubusercontent.com/",
		"https://www.terraform.io/",
		"https://public.ecr.aws/",
		// "https://www.nvcr.io/",       // Unreachable via HTTP GET
		// "https://repo.broadcom.com/", // Unreachable via HTTP GET
	}
	registries = append(registries, t.conf.AdditionalRegistries...)

	images := []types.DockerImage{
		{Registry: types.NVCR, Image: "nvidia/omniverse/kit-appstreaming-aws-nlb", Tag: "1.9.0"},
		{Registry: types.NVCR, Image: "nvidia/omniverse/kit-appstreaming-applications", Tag: "1.9.0"},
		{Registry: types.NVCR, Image: "nvidia/omniverse/kit-appstreaming-manager", Tag: "1.9.0"},
		{Registry: types.NVCR, Image: "nvidia/omniverse/kit-appstreaming-rmcp", Tag: "1.9.0"},
		{Registry: types.GHCR, Image: "fluxcd/flux-cli", Tag: "v2.5.0"},
		{Registry: types.DockerHub, Image: "bitnami/memcached", Tag: "1.6.37", Service: "registry.docker.io"},
	}
	images = append(images, t.conf.AdditionalImages...)

	helmCharts := []string{
		"https://helm.ngc.nvidia.com/nvidia/omniverse/charts/kit-appstreaming-rmcp-1.9.0.tgz",
		"https://helm.ngc.nvidia.com/nvidia/omniverse/charts/kit-appstreaming-manager-1.9.0.tgz",
		"https://helm.ngc.nvidia.com/nvidia/omniverse/charts/kit-appstreaming-aws-nlb-1.9.0.tgz",
		"https://helm.ngc.nvidia.com/nvidia/omniverse/charts/kit-appstreaming-applications-1.9.0.tgz",
		"https://helm.ngc.nvidia.com/nvidia/omniverse/charts/kit-appstreaming-session-1.9.0.tgz",
	}
	helmCharts = append(helmCharts, t.conf.AdditionalHelmCharts...)

	success := true
	registryCheckResults, passed := checkRegistryReachability(registries)
	r.ValidateArtifactRepos.RegistryCheckResults = registryCheckResults
	if !passed {
		success = false
	}

	hasNGCArtifacts := false
	for _, image := range images {
		if image.Registry == types.NVCR {
			hasNGCArtifacts = true
		}
	}
	for _, helmChart := range helmCharts {
		if strings.HasPrefix(helmChart, "https://helm.ngc.nvidia.com/") {
			hasNGCArtifacts = true
		}
	}
	ngcAPIKey := t.clients.NGC.APIKey
	if hasNGCArtifacts && ngcAPIKey == "" {
		return r, fmt.Errorf("NGC API key is not set")
	}

	imageCheckResults, passed := checkImageAccess(images, ngcAPIKey)
	r.ValidateArtifactRepos.ImageCheckResults = imageCheckResults
	if !passed {
		success = false
	}

	helmCheckResults, passed := checkHelmAccess(helmCharts, ngcAPIKey)
	r.ValidateArtifactRepos.HelmCheckResults = helmCheckResults
	if !passed {
		success = false
	}

	if success {
		return r, nil
	} else {
		return r, fmt.Errorf("some artifact checks failed - check log for details")
	}
}

// Returns:
// 1. Map from resource URL to error, where error == nil indicates that the resource passed the check.
// 2. Whether all resources passed the check.
func checkRegistryReachability(registries []string) (map[string]error, bool) {
	var wg sync.WaitGroup
	results := make(chan cr.URLCheckResult, len(registries))

	for _, registryURL := range registries {
		wg.Add(1)
		go cr.CheckURLReachability(registryURL, &wg, results)
	}

	wg.Wait()
	close(results)

	output := make(map[string]error)
	allGood := true
	for result := range results {
		output[result.URL] = result.Err
		if result.Err != nil {
			log.Notice("Failed: Registry Access", "url", result.URL)
			log.Error(fmt.Sprintf("Registry %s %s", result.URL, result.Err))
			// Add specific guidance for Terraform Registry (terraform.io) rate limiting
			if strings.Contains(result.URL, "terraform.io") && strings.Contains(strings.ToLower(result.Err.Error()), "status 429") {
				log.Suggestion(
					"Terraform Registry responded with HTTP 429 (rate limited). If you're on a shared VPN, many users may be hitting terraform.io simultaneously. You can skip this task if appropriate, or try again later.",
					nil,
					nil,
					nil,
				)
				log.Notice("Hint: To skip, set tasks.validate-artifact-repos.skip: true in your dante.yaml")
			}
			allGood = false
		} else {
			log.Notice("OK: Registry Access", "url", result.URL)
		}
	}
	if allGood {
		log.Notice("OK: All Registries are reachable")
	} else {
		log.Notice("Failed: Some Registries were unreachable")
	}

	return output, allGood
}

// Returns:
// 1. Map from resource URL to error, where error == nil indicates that the resource passed the check.
// 2. Whether all resources passed the check.
func checkImageAccess(images []types.DockerImage, ngcAPIKey string) (map[string]error, bool) {
	var wg sync.WaitGroup
	results := make(chan cr.ImageCheckResult, len(images))

	for _, image := range images {
		wg.Add(1)
		go cr.CheckImageAccess(image, &wg, ngcAPIKey, results)
	}

	wg.Wait()
	close(results)

	output := make(map[string]error)
	allGood := true
	for result := range results {
		imageURLTag := fmt.Sprintf("%s/%s:%s",
			cr.RegistryURLMap[result.Image.Registry], result.Image.Image, result.Image.Tag,
		)
		output[imageURLTag] = result.Err
		if result.Err != nil {
			log.Notice("Failed: Image Access", "url", imageURLTag)
			log.Error(fmt.Sprintf("Image %s %s", imageURLTag, result.Err))
			allGood = false
		} else {
			log.Notice("OK: Image Access", "url", imageURLTag)
		}
	}
	if allGood {
		log.Notice("OK: All Images are accessible")
	} else {
		log.Notice("Failed: Some Images were inaccessible")
	}

	return output, allGood
}

// Returns:
// 1. Map from resource URL to error, where error == nil indicates that the resource passed the check.
// 2. Whether all resources passed the check.
func checkHelmAccess(helmCharts []string, ngcAPIKey string) (map[string]error, bool) {
	var wg sync.WaitGroup
	results := make(chan cr.HelmCheckResult, len(helmCharts))

	for _, helmURL := range helmCharts {
		wg.Add(1)
		go cr.NGCCheckHelmAccess(helmURL, &wg, ngcAPIKey, results)
	}

	wg.Wait()
	close(results)

	output := make(map[string]error)
	allGood := true
	for result := range results {
		output[result.URL] = result.Err
		if result.Err != nil {
			log.Notice("Failed: Helm Chart Access", "url", result.URL)
			log.Error(fmt.Sprintf("Helm %s %s", result.URL, result.Err))
			allGood = false
		} else {
			log.Notice("OK: Helm Chart Access", "url", result.URL)
		}
	}
	if allGood {
		log.Notice("OK: All Helm Charts are accessible")
	} else {
		log.Notice("Failed: Some Helm Charts were inaccessible")
	}

	return output, allGood
}

func (t Task) GetName() string {
	return TaskName
}
