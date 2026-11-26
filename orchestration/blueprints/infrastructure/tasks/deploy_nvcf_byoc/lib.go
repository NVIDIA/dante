// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_byoc

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"

	helm "github.com/nvidia/dante/src/dante/pkg/helm"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_gpu_operator "github.com/nvidia/dante/src/dante/tasks/deploy_gpu_operator"
	deploy_nvca_operator "github.com/nvidia/dante/src/dante/tasks/deploy_nvca_operator"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nvcf_byoc/types"
)

const (
	TaskName    = "deploy-nvcf-byoc"
	Description = "Deploys NVCF BYOC infrastructure"
)

//go:embed nvcf-byoc.yaml
var nvcfByocHelmfile []byte

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DeployNvcfByoc,
		clients:      conf.Clients(),
		workflowConf: conf,
	}

	if t.conf.Skip {
		return t, nil
	}

	t.validateOptions()
	return t, nil
}

func (t *Task) validateOptions() {
	if t.conf.ClusterServiceKey == "" {
		log.SuggestionWithLink("Cluster service key is a required field", &t.workflowConf, &t.conf.ClusterServiceKey, "nvapi-0000000000000000000000000000000000000000000000000000000000000000", "https://nvcf.ngc.nvidia.com/settings/register")
	}
	if t.conf.ClusterID == "" {
		log.Suggestion("Cluster ID is a required field", &t.workflowConf, &t.conf.ClusterID, "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE")
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DeployNVCFBYOC skipped")
		return r, nil
	}

	var err error
	helmfileSpec, err := helm.LoadHelmfile(nvcfByocHelmfile)
	if err != nil {
		return r, err
	}

	helmclient := helm.NewClient(helm.WithConfigPath(t.workflowConf.GetKubeConfig(r)))

	// NVCF repository secrets
	for i := range helmfileSpec.Repositories {
		if helmfileSpec.Repositories[i].Name == "nvcf" {
			helmfileSpec.Repositories[i].Username = "$oauthtoken"
			helmfileSpec.Repositories[i].Password = t.clients.NGC.APIKey
			break
		}
	}

	// Ensure GPU Operator is installed as part of BYOC deployment
	{
		// Copy config values from deploy_nvcf_byoc to deploy_gpu_operator
		mappedConfig := t.workflowConf
		// GPU Operator config is already in workflowConf, no specific field copying needed
		// The deploy-gpu-operator task will use its own configuration from the workflow

		task, err := deploy_gpu_operator.InitTask(mappedConfig)
		if err != nil {
			return r, fmt.Errorf("failed to init deploy-gpu-operator task: %w", err)
		}
		if r, err = task.Run(r); err != nil {
			return r, fmt.Errorf("failed to run deploy-gpu-operator task: %w", err)
		}
	}

	// Ensure NVCA operator is installed as part of BYOC deployment for convenience
	{
		// Copy config values from deploy_nvcf_byoc to deploy_nvca_operator
		// Only copy if not already set to respect user's explicit configuration
		mappedConfig := t.workflowConf
		if mappedConfig.Tasks.DeployNvcaOperator.ClusterID == "" {
			mappedConfig.Tasks.DeployNvcaOperator.ClusterID = t.conf.ClusterID
			log.Debug("Copying ClusterID from deploy-nvcf-byoc to deploy-nvca-operator", "value", t.conf.ClusterID)
		} else {
			log.Debug("Preserving user's explicit ClusterID in deploy-nvca-operator", "value", mappedConfig.Tasks.DeployNvcaOperator.ClusterID)
		}
		if mappedConfig.Tasks.DeployNvcaOperator.ClusterServiceKey == "" {
			mappedConfig.Tasks.DeployNvcaOperator.ClusterServiceKey = t.conf.ClusterServiceKey
			log.Debug("Copying ClusterServiceKey from deploy-nvcf-byoc to deploy-nvca-operator")
		} else {
			log.Debug("Preserving user's explicit ClusterServiceKey in deploy-nvca-operator")
		}

		task, err := deploy_nvca_operator.InitTask(mappedConfig)
		if err != nil {
			return r, fmt.Errorf("failed to init deploy-nvca-operator task: %w", err)
		}
		if r, err = task.Run(r); err != nil {
			return r, fmt.Errorf("failed to run deploy-nvca-operator task: %w", err)
		}
	}

	err = helmclient.HelmfileApply(helm.HelmfileApplyRequest{
		HelmfileSpecification: helmfileSpec,
	})
	if err != nil {
		return r, err
	}

	// PATCH FIX: Get helm-controller node and patch source-controller deployment
	k, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	// 1. Get helm-controller pod's node name
	pods, err := k.ListPodsByLabel("flux-system", "app=helm-controller")
	if err != nil {
		return r, fmt.Errorf("failed to get helm-controller pods: %w", err)
	}
	if len(pods) == 0 {
		return r, fmt.Errorf("no helm-controller pods found in flux-system namespace")
	}

	// Extract node name from the first pod
	stdout, stderr, err := k.Exec("get", "pod", pods[0].Metadata.Name, "-n", "flux-system", "-o", "jsonpath={.spec.nodeName}")
	if err != nil {
		return r, fmt.Errorf("failed to get helm-controller node name: %w\nstderr: %s", err, stderr)
	}
	hcNode := strings.TrimSpace(string(stdout))
	log.Debug("hcNode", "hcNode", hcNode)

	// 2. Get target availability zone for the node
	nodes, err := k.GetNodes()
	if err != nil {
		return r, fmt.Errorf("failed to get cluster nodes: %w", err)
	}

	var targetAZ string
	for _, node := range nodes.Items {
		if node.Metadata.Name == hcNode {
			if zone, ok := node.Metadata.Labels["topology.kubernetes.io/zone"]; ok {
				targetAZ = zone
				break
			}
		}
	}
	if targetAZ == "" {
		return r, fmt.Errorf("could not find availability zone for node %s", hcNode)
	}
	log.Debug("targetAZ", "targetAZ", targetAZ)

	// 3. Patch the source-controller deployment with node affinity
	patchJSON := fmt.Sprintf(`'{
		"spec": {
			"template": {
				"spec": {
					"affinity": {
						"nodeAffinity": {
							"preferredDuringSchedulingIgnoredDuringExecution": [{
								"weight": 100,
								"preference": {
									"matchExpressions": [{
										"key": "topology.kubernetes.io/zone",
										"operator": "In",
										"values": [%s]
									}]
								}
							}]
						}
					}
				}
			}
		}
	}'`, strconv.Quote(targetAZ))

	_, stderr, err = k.Exec("patch", "deployment", "source-controller", "-n", "flux-system", "--type=strategic", "--patch", patchJSON)
	if err != nil {
		return r, fmt.Errorf("failed to patch source-controller deployment: %w\nstderr: %s", err, stderr)
	}

	log.Notice("OK: NVCF BYOC infrastructure deployed successfully")

	r.DeployNvcfByoc = &types.Result{}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
