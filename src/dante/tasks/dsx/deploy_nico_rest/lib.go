// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_rest

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_rest/types"
)

const (
	TaskName    = "deploy-nico-rest"
	Description = "Installs or upgrades the NICo REST control-plane Helm release"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoRest, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-rest skipped")
		return r, nil
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if r.ConfigureNico != nil {
		if source == "" {
			source = r.ConfigureNico.SourcePath
		}
		if values == "" {
			values = r.ConfigureNico.REST
		}
	}
	conf := t.conf
	conf.Config.ValuesPath = values
	imageDefaults := map[string]any{}
	if r.BuildNicoImages != nil {
		imageDefaults = shared.BuildImageDefaults(r.BuildNicoImages.Registry, r.BuildNicoImages.Tag)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	keepSSH := false
	defer func() {
		if !keepSSH {
			closeSSH()
		}
	}()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	manage := conf.Manage == nil || *conf.Manage
	nicoUI := report_visualizer.NormalizeNICoUIConfig(t.workflowConf.Global.Visualizer.NICoUI)
	developmentAuth := nicoUI.DevelopmentAuth.Enabled != nil && *nicoUI.DevelopmentAuth.Enabled
	keycloakEnabled := t.conf.KeycloakEnabled == nil || *t.conf.KeycloakEnabled
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	if developmentAuth && !keycloakEnabled {
		return r, fmt.Errorf("NICo UI development auth requires deploy-nico-rest keycloak_enabled: true")
	}
	if developmentAuth && !manage {
		return r, fmt.Errorf("NICo UI development auth requires deploy-nico-rest manage: true")
	}
	if manage && (t.conf.BootstrapDependencies == nil || *t.conf.BootstrapDependencies) {
		if _, err := client.BootstrapREST(nico.RESTBootstrapRequest{SourcePath: source, KeycloakEnabled: keycloakEnabled}); err != nil {
			return r, err
		}
	}
	if developmentAuth {
		if err := client.ConfigureDevelopmentAuth(nico.DevelopmentAuthRequest{
			Organization: nicoUI.Organization, ClientID: nicoUI.DevelopmentAuth.ClientID,
			AdminUser: nicoUI.DevelopmentAuth.AdminUser, AdminPassword: nicoUI.DevelopmentAuth.AdminPassword,
		}); err != nil {
			return r, err
		}
		if conf.Config.Values == nil {
			conf.Config.Values = map[string]any{}
		}
		conf.Config.Values["nico-rest-api.config.keycloak.externalBaseURL"] = fmt.Sprintf(
			"http://%s:%d", keycloakProxy.LocalHost, keycloakProxy.LocalPort,
		)
	}
	result, err := shared.DeployWith(client, conf.Config, source, values, shared.Defaults{
		Phase: TaskName, RelativeChart: "helm/rest/nico-rest",
		RelativeValues: "helm-prereqs/values/nico-rest.yaml",
		Release:        "nico-rest", Namespace: "nico-rest",
		Values: imageDefaults,
	}, func(request nico.ChartRequest) (nico.PhaseResult, error) {
		return client.DeployREST(nico.RESTRequest{ChartRequest: request})
	})
	if err != nil {
		return r, err
	}
	if developmentAuth {
		if err := client.RestartRESTAPI(); err != nil {
			return r, err
		}
	}

	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	temporalProxy := report_visualizer.NormalizeTemporalProxyConfig(t.workflowConf.Global.Visualizer.TemporalProxy)
	kubernetesProxy := report_visualizer.NormalizeNICoKubernetesProxyConfig(t.workflowConf.Global.Visualizer.NICoK8sProxy)
	kubernetesProxyRequest := nico.KubernetesStatusProxyRequest{Port: kubernetesProxy.LocalPort}
	kubernetesStatusProxy := client.KubernetesStatusProxy(kubernetesProxyRequest)
	kubernetesStatusEnabled := nicoUI.Enabled != nil && *nicoUI.Enabled && nicoUI.KubernetesStatus != nil && *nicoUI.KubernetesStatus
	if kubernetesStatusEnabled && !proxyEnabled(kubernetesProxy) {
		return r, fmt.Errorf("embedded NICo UI Kubernetes status requires global.visualizer.nico_kubernetes_proxy.enabled: true")
	}
	if !proxyEnabled(restProxy) && !proxyEnabled(temporalProxy) && (!keycloakEnabled || !proxyEnabled(keycloakProxy)) && !kubernetesStatusEnabled {
		r.DeployNicoRest = &types.Result{Result: result}
		return r, nil
	}
	if err := client.StartRESTEndpointForwards(nico.RESTEndpointForwardRequest{
		RESTPort: restProxy.LocalPort, RESTNamespace: t.conf.RESTServiceNamespace,
		RESTService: t.conf.RESTServiceName, RESTServicePort: t.conf.RESTServicePort,
		TemporalPort: temporalProxy.LocalPort, TemporalNamespace: t.conf.TemporalServiceNamespace,
		TemporalService: t.conf.TemporalServiceName, TemporalServicePort: t.conf.TemporalServicePort,
		KeycloakPort: keycloakProxy.LocalPort, KeycloakNamespace: t.conf.KeycloakServiceNamespace,
		KeycloakService: t.conf.KeycloakServiceName, KeycloakServicePort: t.conf.KeycloakServicePort,
		KeycloakEnabled: keycloakEnabled,
	}); err != nil {
		return r, err
	}
	if kubernetesStatusEnabled {
		if err := kubernetesStatusProxy.StartProxy(); err != nil {
			_ = client.StopRESTEndpointForwards()
			return r, err
		}
	}

	forwards := make([]*dante_ssh.LocalForward, 0, 4)
	clientFactory := func() (dante_ssh.Client, error) {
		reconnected, _, reconnectErr := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName+"-forward-reconnect")
		return reconnected, reconnectErr
	}
	startForward := func(name string, conf tasks.VisualizerHTTPProxyConfig) error {
		if !proxyEnabled(conf) {
			return nil
		}
		forward, err := dante_ssh.StartLocalForward(sshClient, nicoLocalForwardRequest(conf, clientFactory))
		if err != nil {
			return fmt.Errorf("start %s SSH forward: %w", name, err)
		}
		forwards = append(forwards, forward)
		return nil
	}
	cleanupForwards := func() {
		for _, forward := range forwards {
			_ = forward.Close()
		}
		_ = client.StopRESTEndpointForwards()
		_ = kubernetesStatusProxy.StopProxy()
	}
	if err := startForward("NICo REST", restProxy); err != nil {
		cleanupForwards()
		return r, err
	}
	if err := startForward("NICo Temporal", temporalProxy); err != nil {
		cleanupForwards()
		return r, err
	}
	if keycloakEnabled {
		if err := startForward("NICo Keycloak", keycloakProxy); err != nil {
			cleanupForwards()
			return r, err
		}
	}
	if kubernetesStatusEnabled {
		if err := startForward("NICo Kubernetes status", kubernetesProxy); err != nil {
			cleanupForwards()
			return r, err
		}
	}

	// These forwards intentionally keep the shared SSH client alive until the
	// DANTE process exits. The destroy task removes their remote counterparts.
	deployedResult := &types.Result{Result: result}
	if proxyEnabled(restProxy) {
		deployedResult.RESTURL = report_visualizer.NICoRESTMetadataURL(t.workflowConf)
		log.LogLink(log.Link{Name: "NICo REST API", URL: deployedResult.RESTURL, Description: "NICo northbound REST API"})
	}
	if proxyEnabled(temporalProxy) {
		deployedResult.TemporalURL = report_visualizer.TemporalProxyURL(t.workflowConf)
		log.LogLink(log.Link{Name: "NICo Temporal UI", URL: deployedResult.TemporalURL, Description: "Temporal workflow console for NICo"})
	}
	if keycloakEnabled && proxyEnabled(keycloakProxy) {
		deployedResult.KeycloakURL = report_visualizer.KeycloakProxyURL(t.workflowConf)
		log.LogLink(log.Link{Name: "NICo Keycloak", URL: deployedResult.KeycloakURL, Description: "NICo development identity provider"})
	}
	keepSSH = true
	r.DeployNicoRest = deployedResult
	return r, nil
}

func proxyEnabled(conf tasks.VisualizerHTTPProxyConfig) bool {
	return conf.Enabled != nil && *conf.Enabled
}

func nicoLocalForwardRequest(conf tasks.VisualizerHTTPProxyConfig, clientFactory func() (dante_ssh.Client, error)) dante_ssh.LocalForwardRequest {
	return dante_ssh.LocalForwardRequest{
		LocalHost: conf.LocalHost, LocalPort: conf.LocalPort,
		RemoteHost: "127.0.0.1", RemotePort: conf.LocalPort,
		ClientFactory: clientFactory,
	}
}
