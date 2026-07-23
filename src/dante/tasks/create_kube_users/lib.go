// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_kube_users

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/creasty/defaults"
	"gopkg.in/yaml.v3"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/create_kube_users/types"
)

const (
	TaskName               = "create-kube-users"
	Description            = "Creates Kubernetes RBAC ServiceAccount users and exports per-user kubeconfigs with embedded tokens"
	legacyTokenWaitTimeout = 30 * time.Second
)

var k8sNameSanitizer = regexp.MustCompile(`[^a-z0-9-]+`)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.CreateKubeUsers,
	}
	if err := defaults.Set(&t.conf); err != nil {
		return nil, fmt.Errorf("could not set defaults for create-kube-users: %w", err)
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: create-kube-users skipped")
		r.CreateKubeUsers = &types.Result{}
		return r, nil
	}
	if len(t.conf.Users) == 0 {
		return r, fmt.Errorf("create-kube-users requires at least one user entry")
	}

	baseKubeconfigPath := t.workflowConf.GetKubeConfig(r)
	k, err := kubectl.NewClient(kubectl.WithConfigPath(baseKubeconfigPath))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}

	baseKubeconfig, err := loadKubeconfig(baseKubeconfigPath)
	if err != nil {
		return r, fmt.Errorf("failed to load base kubeconfig %s: %w", baseKubeconfigPath, err)
	}

	outputDir := t.conf.Workspace
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return r, fmt.Errorf("failed to create kubeconfig output directory: %w", err)
	}

	resp := types.Result{
		KubeconfigOutputDir: outputDir,
		Users:               make([]types.UserResult, 0, len(t.conf.Users)),
	}
	for _, user := range t.conf.Users {
		userResult, err := t.applyUser(k, baseKubeconfig, baseKubeconfigPath, outputDir, user)
		if err != nil {
			return r, err
		}
		resp.Users = append(resp.Users, userResult)
	}

	r.CreateKubeUsers = &resp
	return r, nil
}

func (t Task) applyUser(k kubectl.Client, baseKubeconfig kubeconfigFile, baseKubeconfigPath, outputDir string, user types.UserConfig) (types.UserResult, error) {
	validated, err := t.validateUser(user)
	if err != nil {
		return types.UserResult{}, err
	}

	userID := sanitizeK8sName(validated.Name)
	saName := userID
	saNamespace := validated.ServiceAccountNamespace

	saManifest, err := buildServiceAccountManifest(saName, saNamespace)
	if err != nil {
		return types.UserResult{}, err
	}
	if _, se, err := k.ExecWithStdin(strings.NewReader(saManifest), "apply", "-f", "-"); err != nil {
		return types.UserResult{}, fmt.Errorf("failed applying ServiceAccount for %s: %w\nstderr: %s", validated.Name, err, se)
	}

	rbacManifest, bindingNames, err := buildRBACManifest(validated, saName, saNamespace)
	if err != nil {
		return types.UserResult{}, err
	}
	if _, se, err := k.ExecWithStdin(strings.NewReader(rbacManifest), "apply", "-f", "-"); err != nil {
		return types.UserResult{}, fmt.Errorf("failed applying RBAC manifests for %s: %w\nstderr: %s", validated.Name, err, se)
	}

	out := types.UserResult{
		Name:                    validated.Name,
		Access:                  string(validated.Access),
		Scope:                   string(validated.Scope),
		Namespaces:              validated.Namespaces,
		ServiceAccountName:      saName,
		ServiceAccountNamespace: saNamespace,
		BindingNames:            bindingNames,
	}

	if !*t.conf.ExportKubeconfigs {
		return out, nil
	}

	var token string
	var errForExpiry error
	if *t.conf.UseLegacyToken {
		token, err = createLegacyServiceAccountToken(k, saName, saNamespace)
		if err != nil {
			return out, err
		}
		log.Notice("Created legacy ServiceAccount token", "user", validated.Name, "service_account", fmt.Sprintf("%s/%s", saNamespace, saName), "token_duration", "legacy")
	} else {
		tokenOutput, se, err := k.Exec("create", "token", saName, "-n", saNamespace, "--duration", t.conf.TokenDuration.String())
		if err != nil {
			return out, fmt.Errorf("failed creating token for ServiceAccount %s/%s: %w\nstderr: %s", saNamespace, saName, err, se)
		}
		token = strings.TrimSpace(string(tokenOutput))
		if token == "" {
			return out, fmt.Errorf("empty token returned for ServiceAccount %s/%s", saNamespace, saName)
		}
		if exp, err := parseTokenExpiry(token); err != nil {
			errForExpiry = err
			log.Notice("Created ServiceAccount token", "user", validated.Name, "service_account", fmt.Sprintf("%s/%s", saNamespace, saName), "requested_token_duration", t.conf.TokenDuration.String(), "token_expiration_parse_error", err.Error())
		} else {
			actualDuration := time.Until(exp).Round(time.Second)
			if actualDuration < 0 {
				actualDuration = 0
			}
			log.Notice("Created ServiceAccount token", "user", validated.Name, "service_account", fmt.Sprintf("%s/%s", saNamespace, saName), "token_duration", actualDuration.String(), "requested_token_duration", t.conf.TokenDuration.String(), "token_duration_capped", t.conf.TokenDuration > 0 && actualDuration < t.conf.TokenDuration, "token_expires_at", exp.UTC().Format(time.RFC3339))
		}
	}
	if strings.TrimSpace(token) == "" {
		if errForExpiry != nil {
			return out, fmt.Errorf("empty token generated and expiry parse failed: %w", errForExpiry)
		}
		return out, fmt.Errorf("empty token generated for ServiceAccount %s/%s", saNamespace, saName)
	}

	userKubeconfig, err := buildUserKubeconfig(baseKubeconfig, validated.Name, token, t.conf.DefaultNamespace)
	if err != nil {
		return out, fmt.Errorf("failed building user kubeconfig for %s: %w", validated.Name, err)
	}
	userKubeconfigBytes, err := yaml.Marshal(userKubeconfig)
	if err != nil {
		return out, fmt.Errorf("failed marshalling user kubeconfig for %s: %w", validated.Name, err)
	}

	userKubeconfigPath := filepath.Join(outputDir, userID+"_kubeconfig.yaml")
	if err := os.WriteFile(userKubeconfigPath, userKubeconfigBytes, 0600); err != nil {
		return out, fmt.Errorf("failed writing kubeconfig %s: %w", userKubeconfigPath, err)
	}
	out.KubeconfigPath = userKubeconfigPath
	return out, nil
}

func (t Task) validateUser(user types.UserConfig) (types.UserConfig, error) {
	if err := defaults.Set(&user); err != nil {
		return user, fmt.Errorf("failed setting defaults for user entry: %w", err)
	}

	if strings.TrimSpace(user.Name) == "" {
		return user, fmt.Errorf("user entry missing required name")
	}
	if user.ServiceAccountNamespace == "" {
		user.ServiceAccountNamespace = t.conf.ServiceAccountNamespace
	}
	if strings.TrimSpace(user.ServiceAccountNamespace) == "" {
		return user, fmt.Errorf("service account namespace cannot be empty for %s", user.Name)
	}
	switch user.Access {
	case types.UserAccessAdmin, types.UserAccessReadOnly, types.UserAccessEdit:
	default:
		return user, fmt.Errorf("unsupported access %q for %s", user.Access, user.Name)
	}
	switch user.Scope {
	case types.UserScopeCluster:
	case types.UserScopeNamespace:
		if len(user.Namespaces) == 0 {
			if t.conf.DefaultNamespace == "" {
				return user, fmt.Errorf("namespace scope requires namespaces or default_namespace for %s", user.Name)
			}
			user.Namespaces = []string{t.conf.DefaultNamespace}
		}
	default:
		return user, fmt.Errorf("unsupported scope %q for %s", user.Scope, user.Name)
	}
	return user, nil
}

func roleForAccess(a types.UserAccess) string {
	switch a {
	case types.UserAccessAdmin:
		return "cluster-admin"
	case types.UserAccessEdit:
		return "edit"
	default:
		return "view"
	}
}

func buildServiceAccountManifest(saName, namespace string) (string, error) {
	resource := map[string]any{
		"apiVersion": "v1",
		"kind":       "ServiceAccount",
		"metadata": map[string]any{
			"name":      saName,
			"namespace": namespace,
		},
	}
	b, err := yaml.Marshal(resource)
	if err != nil {
		return "", fmt.Errorf("failed to marshal ServiceAccount resource: %w", err)
	}
	return string(b), nil
}

func buildLegacyTokenSecretManifest(secretName, saName, namespace string) (string, error) {
	resource := map[string]any{
		"apiVersion": "v1",
		"kind":       "Secret",
		"metadata": map[string]any{
			"name":      secretName,
			"namespace": namespace,
			"annotations": map[string]any{
				"kubernetes.io/service-account.name": saName,
			},
		},
		"type": "kubernetes.io/service-account-token",
	}
	b, err := yaml.Marshal(resource)
	if err != nil {
		return "", fmt.Errorf("failed to marshal legacy token Secret resource: %w", err)
	}
	return string(b), nil
}

func createLegacyServiceAccountToken(k kubectl.Client, saName, namespace string) (string, error) {
	secretName := fmt.Sprintf("%s-token", saName)
	manifest, err := buildLegacyTokenSecretManifest(secretName, saName, namespace)
	if err != nil {
		return "", err
	}
	if _, se, err := k.ExecWithStdin(strings.NewReader(manifest), "apply", "-f", "-"); err != nil {
		return "", fmt.Errorf("failed applying legacy token Secret for ServiceAccount %s/%s: %w\nstderr: %s", namespace, saName, err, se)
	}

	deadline := time.Now().Add(legacyTokenWaitTimeout)
	for time.Now().Before(deadline) {
		so, se, err := k.Exec("get", "secret", secretName, "-n", namespace, "-o", "jsonpath={.data.token}")
		if err != nil {
			return "", fmt.Errorf("failed reading token from Secret %s/%s: %w\nstderr: %s", namespace, secretName, err, se)
		}
		tokenB64 := strings.TrimSpace(string(so))
		if tokenB64 != "" {
			tokenBytes, err := base64.StdEncoding.DecodeString(tokenB64)
			if err != nil {
				return "", fmt.Errorf("failed decoding token data from Secret %s/%s: %w", namespace, secretName, err)
			}
			token := strings.TrimSpace(string(tokenBytes))
			if token != "" {
				return token, nil
			}
		}
		time.Sleep(1 * time.Second)
	}
	return "", fmt.Errorf("timed out waiting for legacy token in Secret %s/%s", namespace, secretName)
}

func buildRBACManifest(user types.UserConfig, saName, saNamespace string) (string, []string, error) {
	subject := map[string]any{
		"kind":      "ServiceAccount",
		"name":      saName,
		"namespace": saNamespace,
	}
	roleName := roleForAccess(user.Access)
	baseName := fmt.Sprintf("dante-%s-%s-%s", sanitizeK8sName(user.Name), sanitizeK8sName(string(user.Access)), sanitizeK8sName(string(user.Scope)))

	resources := make([]map[string]any, 0)
	bindingNames := make([]string, 0)

	if user.Scope == types.UserScopeCluster {
		bindingNames = append(bindingNames, baseName)
		resources = append(resources, map[string]any{
			"apiVersion": "rbac.authorization.k8s.io/v1",
			"kind":       "ClusterRoleBinding",
			"metadata": map[string]any{
				"name": baseName,
			},
			"subjects": []any{subject},
			"roleRef": map[string]any{
				"apiGroup": "rbac.authorization.k8s.io",
				"kind":     "ClusterRole",
				"name":     roleName,
			},
		})
	} else {
		for _, ns := range user.Namespaces {
			if ns == "" {
				return "", nil, fmt.Errorf("namespace scope cannot include empty namespace for %s", user.Name)
			}
			bindingName := fmt.Sprintf("%s-%s", baseName, sanitizeK8sName(ns))
			bindingNames = append(bindingNames, bindingName)
			resources = append(resources, map[string]any{
				"apiVersion": "rbac.authorization.k8s.io/v1",
				"kind":       "RoleBinding",
				"metadata": map[string]any{
					"name":      bindingName,
					"namespace": ns,
				},
				"subjects": []any{subject},
				"roleRef": map[string]any{
					"apiGroup": "rbac.authorization.k8s.io",
					"kind":     "ClusterRole",
					"name":     roleName,
				},
			})
		}
	}

	parts := make([]string, 0, len(resources))
	for _, resource := range resources {
		b, err := yaml.Marshal(resource)
		if err != nil {
			return "", nil, fmt.Errorf("failed to marshal RBAC resource: %w", err)
		}
		parts = append(parts, string(b))
	}
	return strings.Join(parts, "---\n"), bindingNames, nil
}

func sanitizeK8sName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, ".", "-")
	s = strings.ReplaceAll(s, ":", "-")
	s = k8sNameSanitizer.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "unknown"
	}
	if len(s) > 63 {
		return strings.Trim(s[:63], "-")
	}
	return s
}

type kubeconfigFile struct {
	APIVersion     string `yaml:"apiVersion"`
	Kind           string `yaml:"kind"`
	CurrentContext string `yaml:"current-context"`
	Clusters       []struct {
		Name    string `yaml:"name"`
		Cluster struct {
			Server                   string `yaml:"server"`
			CertificateAuthorityData string `yaml:"certificate-authority-data,omitempty"`
		} `yaml:"cluster"`
	} `yaml:"clusters"`
	Contexts []struct {
		Name    string `yaml:"name"`
		Context struct {
			Cluster   string `yaml:"cluster"`
			User      string `yaml:"user"`
			Namespace string `yaml:"namespace,omitempty"`
		} `yaml:"context"`
	} `yaml:"contexts"`
}

func loadKubeconfig(path string) (kubeconfigFile, error) {
	out := kubeconfigFile{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	if err := yaml.Unmarshal(b, &out); err != nil {
		return out, err
	}
	return out, nil
}

func buildUserKubeconfig(base kubeconfigFile, username, token, namespace string) (map[string]any, error) {
	if len(base.Contexts) == 0 || len(base.Clusters) == 0 {
		return nil, fmt.Errorf("base kubeconfig missing cluster/context data")
	}
	currentContextName := base.CurrentContext
	if currentContextName == "" {
		currentContextName = base.Contexts[0].Name
	}

	clusterName := base.Contexts[0].Context.Cluster
	for _, ctx := range base.Contexts {
		if ctx.Name == currentContextName {
			clusterName = ctx.Context.Cluster
			break
		}
	}
	clusterServer := ""
	clusterCAData := ""
	for _, c := range base.Clusters {
		if c.Name == clusterName {
			clusterServer = c.Cluster.Server
			clusterCAData = c.Cluster.CertificateAuthorityData
			break
		}
	}
	if clusterServer == "" {
		return nil, fmt.Errorf("failed to resolve cluster server from base kubeconfig")
	}

	contextName := fmt.Sprintf("%s@%s", username, clusterName)
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "Config",
		"clusters": []map[string]any{
			{
				"name": clusterName,
				"cluster": map[string]any{
					"server":                     clusterServer,
					"certificate-authority-data": clusterCAData,
				},
			},
		},
		"users": []map[string]any{
			{
				"name": username,
				"user": map[string]any{
					"token": token,
				},
			},
		},
		"contexts": []map[string]any{
			{
				"name": contextName,
				"context": map[string]any{
					"cluster":   clusterName,
					"user":      username,
					"namespace": namespace,
				},
			},
		},
		"current-context": contextName,
	}, nil
}

func parseTokenExpiry(token string) (time.Time, error) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return time.Time{}, fmt.Errorf("token is not JWT-formatted")
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to decode JWT payload: %w", err)
	}

	claims := map[string]any{}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return time.Time{}, fmt.Errorf("failed to parse JWT payload: %w", err)
	}

	expRaw, ok := claims["exp"]
	if !ok {
		return time.Time{}, fmt.Errorf("JWT exp claim missing")
	}

	switch v := expRaw.(type) {
	case float64:
		return time.Unix(int64(v), 0), nil
	case int64:
		return time.Unix(v, 0), nil
	default:
		return time.Time{}, fmt.Errorf("JWT exp claim has unsupported type %T", expRaw)
	}
}
