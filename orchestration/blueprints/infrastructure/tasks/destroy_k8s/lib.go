// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_k8s

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/errors"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_k8s/types"
)

const (
	TaskName    = "destroy-k8s"
	Description = "Destroys Kubernetes cluster infrastructure"
)

var (
	ErrInvalidConfig = errors.ErrInvalidConfig
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (state tasks.Task, err error) {
	t := Task{
		conf:         conf.Tasks.DestroyK8s,
		clients:      conf.Clients(),
		workflowConf: conf,
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentMicrok8s:
	default:
		t.conf.Skip = true
		log.Notice(fmt.Sprintf("DeployK8s not implemented for environment %s", conf.Global.Environment))
		return t, nil
	}
	validateOptions(conf)
	return t, nil
}

func validateOptions(conf tasks.WorkflowConfig) {
	c := &conf.Tasks.DestroyK8s
	if conf.Global.Environment == tasks.EnvironmentEKS {
		effectiveStack := c.EKS.OmniverseStack
		if effectiveStack == "" {
			effectiveStack = conf.Tasks.DeployK8s.EKS.OmniverseStack
		}
		if !*conf.AWS.AllowEnvCredentials {
			if conf.AWS.Region == "" {
				log.Suggestion("A region is required when destroying EKS", &conf, &conf.AWS.Region, "<us-west-2, us-east-1>")
			}
			if conf.AWS.AccessKeyID == "" {
				log.Suggestion("AWS Access Key ID required when destroying EKS", &conf, &conf.AWS.AccessKeyID, "<access-key-id>")
			}
			if conf.AWS.SecretAccessKey == "" {
				log.Suggestion("AWS Secret Access Key required when destroying EKS", &conf, &conf.AWS.SecretAccessKey, "<secret-access-key>")
			}
		}
		if c.ClusterName == "" {
			log.Suggestion("ClusterName required when destroying EKS cluster", &conf, &c.ClusterName, "<cluster-name>")
		}
		// Validate omniverse_stack - required to determine correct Terraform module path.
		if effectiveStack == "" {
			log.Suggestion("eks.omniverse_stack required when destroying EKS cluster (or set deploy-k8s.eks.omniverse_stack)", &conf, &c.EKS.OmniverseStack, "<ovonsm>")
		} else if effectiveStack != "ovonsm" {
			log.Warn("eks.omniverse_stack should be 'ovonsm' unless you are using a custom module path", "value", effectiveStack)
		}
	} else if conf.Global.Environment == tasks.EnvironmentAKS {
		if conf.AKS.ResourceGroup == "" {
			log.Suggestion("Resource group name is required when destroying AKS", &conf, &conf.AKS.ResourceGroup, "<resource-group-name>")
		}
		if conf.AKS.Location == "" {
			log.Suggestion("Location is required when destroying AKS", &conf, &conf.AKS.Location, "<azure-region>")
		}
		if conf.Tasks.DeployK8s.ClusterName == "" {
			log.Suggestion("ClusterName required when destroying AKS cluster", &conf, &conf.Tasks.DeployK8s.ClusterName, "<cluster-name>")
		}
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DestroyK8s skipped")
		return r, nil
	}

	var err error
	switch t.workflowConf.Global.Environment {
	case tasks.EnvironmentNoop, "":
		return r, nil
	case tasks.EnvironmentNVCF:
		return r, nil
	case tasks.EnvironmentAKS:
		r, err = t.destroyAKS(r)
		if err != nil {
			return r, err
		}
	case tasks.EnvironmentMicrok8s:
		r, err = t.destroyMicrok8s(r)
		if err != nil {
			return r, err
		}
	case tasks.EnvironmentNVCFBYOC:
		r, err = t.destroyNVCFBYOC(r)
		if err != nil {
			return r, err
		}
	case tasks.EnvironmentEKS:
		r, err = t.destroyEKS(r)
		if err != nil {
			return r, err
		}
	default:
		panic("Dev error - don't allow the state to be created with invalid environment")
	}

	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}

// nukeKubernetesResources removes all kubernetes resources from terraform state
// This is an escape hatch for when kubernetes resources are blocking destroy
func (t Task) nukeKubernetesResources(tc tofu.Client, module string) error {
	if !*t.conf.EscapeHatchClearKubeFromState {
		log.Debug("EscapeHatchClearKubeFromState is disabled - letting terraform remove kube resources")
		return nil
	}

	log.Warn("EscapeHatchClearKubeFromState is enabled - removing all kubernetes resources from terraform state")

	// List all resources in state
	resources, err := tc.StateList(tofu.StateListRequest{
		Module: module,
	})
	if err != nil {
		return fmt.Errorf("failed to list terraform state: %w", err)
	}

	// Filter resources containing '.kubernetes'
	var kubeResources []string
	for _, resource := range resources {
		if strings.Contains(resource, ".kubernetes") {
			kubeResources = append(kubeResources, resource)
		}
	}

	if len(kubeResources) == 0 {
		log.Info("No kubernetes resources found in terraform state")
		return nil
	}

	log.Warn("Found kubernetes resources in terraform state", "count", len(kubeResources))
	for _, resource := range kubeResources {
		log.Debug("Will remove from state", "resource", resource)
	}

	// Remove the kubernetes resources from state
	err = tc.StateRm(tofu.StateRmRequest{
		Module:    module,
		Resources: kubeResources,
	})
	if err != nil {
		return fmt.Errorf("failed to remove kubernetes resources from state: %w", err)
	}

	return nil
}
