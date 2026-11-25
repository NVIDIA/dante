// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_k8s

import (
	"fmt"
	"os"

	"github.com/nvidia/dante/src/dante/pkg/errors"
	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_k8s/types"
	get_kube_config "github.com/nvidia/dante/src/dante/tasks/get_kube_config"
)

const (
	TaskName    = "deploy-k8s"
	Description = "Deploys Kubernetes cluster and configures TLS"
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		conf:         conf.Tasks.DeployK8s,
		clients:      conf.Clients(),
		workflowConf: conf,
	}
	if t.conf.Skip {
		log.Notice("OK: DeployK8s skipped")
		return t, nil
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentMicrok8s:
	case tasks.EnvironmentEKS:
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentGenericK8s:
	case tasks.EnvironmentNVCFBYOC:
	default:
		t.conf.Skip = true
		log.Notice(fmt.Sprintf("DeployK8s not implemented for environment %s", conf.Global.Environment))
		return t, nil
	}
	t.validateOptions(conf)
	return t, nil
}

func (t Task) validateOptions(conf tasks.WorkflowConfig) {
	switch conf.Global.Environment {
	case tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
		t.validateEKSOptions(conf)
	case tasks.EnvironmentMicrok8s:
		t.validateMicrok8sOptions(conf)
	case tasks.EnvironmentAKS:
		t.validateAKSOptions(conf)
	}
	if conf.Tasks.DeployK8s.TLS.Enabled {
		t.validateTLSOptions(conf)
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	// The plugin deploys the kube cluster based on the environment
	// Once the cluster is ready,
	// We can start to add extra resources that are related to infra/cloud environment
	// Once we have that kube cluster.
	// For example - if we configured TLS in a specific way,
	// That might involve adding secrets to the cluster to be used downstream
	if t.conf.Skip {
		log.Notice("OK: DeployK8s skipped")
		return r, nil
	}
	var err error
	switch t.workflowConf.Global.Environment {
	case tasks.EnvironmentNoop, "", tasks.EnvironmentNVCF:
		// For noop/nvcf environments, just initialize the result
		r.DeployK8s = &types.Result{}
	case tasks.EnvironmentAKS:
		r, err = t.deployAKS(r)
		if err != nil {
			return r, err
		}
	case tasks.EnvironmentMicrok8s:
		r, err = t.deployMicroK8s(r)
		if err != nil {
			return r, err
		}
	case tasks.EnvironmentNVCFBYOC, tasks.EnvironmentEKS:
		r, err = t.deployEKS(r)
		if err != nil {
			return r, err
		}
	default:
		panic("Dev error - don't allow the state to be created with invalid environment")
	}

	// Call get-kube-config to get the kubeconfig and verify cluster existence
	getKubeConfigTask, err := get_kube_config.InitTask(t.workflowConf)
	if err != nil {
		return r, fmt.Errorf("failed to init get-kube-config task: %w", err)
	}
	r, err = getKubeConfigTask.Run(r)
	if err != nil {
		return r, fmt.Errorf("failed to get kube config: %w", err)
	}

	// Install AWS Load Balancer Controller (EKS and BYOC, always enabled)
	if t.workflowConf.Global.Environment == tasks.EnvironmentEKS || t.workflowConf.Global.Environment == tasks.EnvironmentNVCFBYOC {
		if r.DeployK8s != nil && r.DeployK8s.EKS.LoadBalancerControllerRoleARN != "" {
			log.Info("Installing AWS Load Balancer Controller", "role_arn", r.DeployK8s.EKS.LoadBalancerControllerRoleARN)
			r, err = t.installAWSLoadBalancerController(r)
			if err != nil {
				return r, fmt.Errorf("failed to install AWS Load Balancer Controller: %w", err)
			}
		} else {
			log.Debug("AWS Load Balancer Controller installation skipped: role ARN not available")
		}
	}

	if t.conf.TLS.Enabled {
		if r.GetKubeConfig == nil || !r.GetKubeConfig.ClusterExists {
			log.Notice("Cluster does not exist, skipping TLS setup")
			return r, nil
		}
		k, err := kubectl.NewClient(kubectl.WithConfigPath(r.GetKubeConfig.KubeConfig))
		if err != nil {
			return r, fmt.Errorf("failed to create kubectl client: %w", err)
		}
		switch t.conf.TLS.Type {
		case types.TLSTypeSelfSigned:
			chainPath, keyPath, caPath, err := generateTLSCertFiles(t.conf.TLS.DNSNames)
			if err != nil {
				log.Notice("Failed: Set TLS self-signed")
				return r, fmt.Errorf("failed to generate self-signed TLS info: %w", err)
			}
			err = os.Rename(caPath, t.conf.TLS.CADstPath)
			if err != nil {
				log.Notice("Failed: Set TLS self-signed")
				return r, fmt.Errorf("failed to set CADstPath: %w", err)
			}
			log.Info(fmt.Sprintf("Setting server TLS paths to: %s and %s", chainPath, keyPath))
			t.conf.TLS.ChainPath = chainPath
			t.conf.TLS.KeyPath = keyPath
			fallthrough
		case types.TLSTypeLiteral:
			if t.conf.TLS.ChainPath == "" || t.conf.TLS.KeyPath == "" {
				return r, errors.New("ChainPath and KeyPath required to set TLS")
			}
			sc := generateTLSSecretCommand(t.conf)
			err = k.CreateSecret(sc)
			if err != nil {
				log.Notice("Failed: Set TLS Literal")
				return r, fmt.Errorf("failed to create TLS secret: %w", err)
			}
			r.DeployK8s.TLS.SecretName = sc.Name
			r.DeployK8s.TLS.KeyFilename = TLSKeyFile
			r.DeployK8s.TLS.CertFilename = TLSCertFile
			log.Notice("OK: Set TLS")
		default:
			return r, fmt.Errorf("TLS Type not understood: %s", t.conf.TLS.Type)
		}
	}

	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
