// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_nvcf_function

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nvcf"
	"github.com/nvidia/dante/src/dante/pkg/proxy"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/create_nvcf_function/types"
)

const (
	TaskName    = "create-nvcf-function"
	Description = "Creates NVCF streaming function"
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.CreateNvcfFunction,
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
	if t.clients.NGC.APIKey == "" {
		log.SuggestionWithLink("NGC API Key required to setup NVCF streaming function", &t.workflowConf, &t.workflowConf.NGC.APIKey, "nvapi-XXXXXXXX", "https://org.ngc.nvidia.com/setup")
	}
	if t.workflowConf.NGC.Org == "" {
		log.Suggestion("NGC Org required to setup NVCF streaming function", &t.workflowConf, &t.workflowConf.NGC.Org, "your-ngc-org")
	}
	if t.conf.StreamingFunctionName == "" {
		log.Suggestion("Function name is a required field", &t.workflowConf, &t.workflowConf.Tasks.CreateNvcfFunction.StreamingFunctionName, "dante-lls")
	}
	if t.conf.StreamingContainerImage == "" {
		log.Suggestion("Function image is a required field", &t.workflowConf, &t.workflowConf.Tasks.CreateNvcfFunction.StreamingContainerImage, "nvcr.io/kit-nvcf:latest")
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: CreateNvcfFunction skipped")
		return r, nil
	}

	log.Debug(fmt.Sprintf("Setting up NVCF streaming function: %s", t.conf.StreamingFunctionName))
	log.Debug(fmt.Sprintf("Streaming server port: %d", t.conf.StreamingServerPort))
	log.Debug(fmt.Sprintf("Control server port: %d", t.conf.ControlServerPort))
	log.Debug(fmt.Sprintf("Streaming container image: %s", t.conf.StreamingContainerImage))

	// Update results
	result := &types.Result{}
	// Create NVCF client
	if t.conf.FunctionID == "" {
		log.Notice("Initing NVCF client...")
		nvcfClient := nvcf.NewClient(t.workflowConf.NVCF, t.workflowConf.NGC, r)

		// Prepare container environment variables
		containerEnv := make([]nvcf.ContainerEnv, len(t.conf.ContainerEnvironment))
		for i, env := range t.conf.ContainerEnvironment {
			containerEnv[i] = nvcf.ContainerEnv{
				Key:   env.Key,
				Value: env.Value,
			}
		}
		containerSecret := make([]nvcf.ContainerSecret, len(t.conf.ContainerSecret))
		for i, secret := range t.conf.ContainerSecret {
			containerSecret[i] = nvcf.ContainerSecret{
				Name:  secret.Name,
				Value: secret.Value,
			}
		}

		// Create function
		createReq := nvcf.CreateFunctionRequest{
			Name:                  t.conf.StreamingFunctionName,
			InferenceURL:          "/sign_in",
			InferencePort:         t.conf.StreamingServerPort,
			ControlServerPort:     t.conf.ControlServerPort,
			ContainerImage:        t.conf.StreamingContainerImage,
			ContainerEnv:          containerEnv,
			ContainerSecret:       containerSecret,
			StreamingFunctionName: t.conf.StreamingFunctionName,
			LogsTelemetryID:       t.conf.LogsTelemetryID,
			MetricsTelemetryID:    t.conf.MetricsTelemetryID,
		}

		log.Notice("Creating function...")
		ctx := stats.StartTrace("nvcf_create_function",
			stats.WithTraceUnit("ms"),
		)
		createResp, err := nvcfClient.CreateFunction(createReq)
		stats.StopTrace(ctx)
		if err != nil {
			return r, fmt.Errorf("failed to create NVCF function: %w", err)
		}

		result.NVCFFunctionID = createResp.FunctionID
		result.NVCFVersionID = createResp.VersionID
	} else {
		log.Notice("Skipping NVCF Function creation - using pre-deployed function")
		result.NVCFFunctionID = t.conf.FunctionID
		result.NVCFVersionID = t.conf.VersionID
	}

	log.Notice(fmt.Sprintf("OK: NVCF streaming function created with ID: %s", result.NVCFFunctionID))
	log.Notice(fmt.Sprintf("OK: NVCF streaming function version ID: %s", result.NVCFVersionID))
	link := fmt.Sprintf("https://nvcf.ngc.nvidia.com/functions/%s/%s?filter=Overview", result.NVCFFunctionID, result.NVCFVersionID)
	log.Notice(fmt.Sprintf("Visit: %s", link))
	log.LogLink(log.Link{
		URL:         link,
		Name:        "Deployed Function",
		Description: "Use this to follow the function deployment in the NVCF UI",
	})

	if *t.workflowConf.Global.Proxy.Enabled {
		if activeProxy := r.TaskResultValue("start-dante-proxy", "Proxy"); activeProxy != nil {
			log.Notice("Proxy already started by start-dante-proxy task, skipping duplicate startup in create-nvcf-function")
			result.ProxyAddress = r.TaskResultString("start-dante-proxy", "ProxyAddress")
			result.ProxyPort, _ = r.TaskResultValue("start-dante-proxy", "ProxyPort").(int)
			result.Proxy = activeProxy
			r.CreateNvcfFunction = result
			return r, nil
		}

		proxyPort := t.workflowConf.Global.Proxy.Port
		log.Notice(fmt.Sprintf("Launching NVCF Proxy on port %d with %s/%s", proxyPort, result.NVCFFunctionID, result.NVCFVersionID))
		proxyServer, err := proxy.NewNVCFProxy(t.clients.NVCF, proxy.Config{
			Host:                  t.workflowConf.Global.Proxy.Host,
			Port:                  proxyPort,
			Mode:                  t.workflowConf.Global.Proxy.Mode,
			EnableSelfSignedCerts: *t.workflowConf.Global.Proxy.EnableSelfSignedCerts,
			ExposeTracyPorts:      t.workflowConf.Global.Proxy.ExposeTracyPorts,
			NVCF: proxy.NVCFConfig{
				FunctionID: result.NVCFFunctionID,
				VersionID:  result.NVCFVersionID,
				APIKey:     t.clients.NGC.APIKey,
			},
			Broker: proxy.BrokerConfig{
				CookieName:              t.workflowConf.Global.Proxy.Broker.CookieName,
				UserSignalingAddressMap: t.workflowConf.Global.Proxy.Broker.UserSignalingAddressMap,
			},
		}, r)
		if err != nil {
			return r, fmt.Errorf("failed to create proxy server: %w", err)
		}

		// Create error channel to communicate proxy server errors
		errChan := make(chan error, 1)

		// Start proxy in a goroutine
		go func() {
			if err := proxyServer.Start(); err != nil {
				log.Error(fmt.Sprintf("Proxy server error: %v", err))
				errChan <- fmt.Errorf("proxy server error: %w", err)
			}
			log.Notice("NVCF proxy server stopped")
		}()

		// Check for immediate errors
		select {
		case err := <-errChan:
			return r, fmt.Errorf("proxy server failed to start: %w", err)
		default:
			// No immediate error, continue
		}
		// Set proxy information in result
		result.ProxyAddress = t.workflowConf.Global.Proxy.Host
		if result.ProxyAddress == "" {
			result.ProxyAddress = "0.0.0.0"
		}
		result.ProxyPort = proxyPort
		result.Proxy = proxyServer

		log.Notice(fmt.Sprintf("OK: NVCF proxy server started on %s:%d", result.ProxyAddress, result.ProxyPort))
	}

	r.CreateNvcfFunction = result
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) GetAttributes(r tasks.WorkflowResults) map[string]string {
	attrs := make(map[string]string)

	if r.CreateNvcfFunction == nil {
		return attrs
	}

	attrs["nvcf.function_id"] = r.CreateNvcfFunction.NVCFFunctionID
	attrs["nvcf.version_id"] = r.CreateNvcfFunction.NVCFVersionID

	spec := t.workflowConf.Tasks.DeployNvcfFunction.DeploymentSpecification
	if spec.InstanceType != "" {
		attrs["nvcf.instance_type"] = spec.InstanceType
	}
	if spec.GPU != "" {
		attrs["nvcf.gpu"] = spec.GPU
	}
	if len(spec.Clusters) > 0 {
		attrs["nvcf.cluster"] = spec.Clusters[0]
	}

	return attrs
}
