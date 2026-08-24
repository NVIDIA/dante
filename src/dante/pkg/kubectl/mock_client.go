// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func (c mockClient) PortForward(_ context.Context, req PortForwardRequest) error {
	if req.Resource == "" {
		return fmt.Errorf("resource name is required for port forward")
	}
	_ = dante_exec.RecordActionEvent("kubectl PortForward", req)
	return nil
}

func (c mockClient) Exec(flags ...string) (stdout, stderr []byte, err error) {
	_ = dante_exec.RecordActionEvent("kubectl Exec", normalizeFlagsForRecord(flags))
	return dryRunKubectlExec(flags...), nil, nil
}

func (c mockClient) ExecWithStdin(_ io.Reader, flags ...string) (stdOut, stdErr []byte, err error) {
	_ = dante_exec.RecordActionEvent("kubectl ExecWithStdin", normalizeFlagsForRecord(flags))
	return dryRunKubectlExec(flags...), nil, nil
}

func (c mockClient) ListPods(namespace string) ([]Pod, error) {
	_ = dante_exec.RecordActionEvent("kubectl ListPods", map[string]string{
		"namespace": namespace,
	})
	return mockPods(namespace), nil
}

func (c mockClient) ListPodsByLabel(namespace, labelSelector string) ([]Pod, error) {
	_ = dante_exec.RecordActionEvent("kubectl ListPodsByLabel", map[string]string{
		"namespace":      namespace,
		"label_selector": labelSelector,
	})
	return mockPods(namespace), nil
}

func (c mockClient) ListPodsByPattern(namespace, pattern string) ([]Pod, error) {
	_ = dante_exec.RecordActionEvent("kubectl ListPodsByPattern", map[string]string{
		"namespace": namespace,
		"pattern":   pattern,
	})
	pods := mockPods(namespace)

	matched := make([]Pod, 0, len(pods))
	for _, pod := range pods {
		ok, err := filepath.Match(pattern, pod.Metadata.Name)
		if err != nil {
			return nil, fmt.Errorf("invalid pod name pattern: %w", err)
		}
		if ok {
			matched = append(matched, pod)
		}
	}
	return matched, nil
}

func mockPods(namespace string) []Pod {
	ns := namespace
	if ns == "" {
		ns = "default"
	}
	return []Pod{
		{
			Metadata: PodMetadata{
				Name:      "dry-run-pod",
				Namespace: ns,
			},
			Spec: PodSpec{
				Containers: []Container{
					{Name: "main"},
				},
			},
		},
	}
}

func (c mockClient) GetPodContainers(namespace, podName string) ([]Container, error) {
	_ = dante_exec.RecordActionEvent("kubectl GetPodContainers", map[string]string{
		"namespace": namespace,
		"pod_name":  podName,
	})
	return []Container{
		{Name: "main"},
	}, nil
}

func (c mockClient) GetNamespaceEvents(namespace string) ([]byte, error) {
	_ = dante_exec.RecordActionEvent("kubectl GetNamespaceEvents", map[string]string{
		"namespace": namespace,
	})
	return []byte("apiVersion: v1\nkind: EventList\nitems:\n  - type: Normal\n    reason: DryRun\n    message: Mock event generated for dry-run\n"), nil
}

func (c mockClient) GetPodSpec(namespace, podName string) ([]byte, error) {
	_ = dante_exec.RecordActionEvent("kubectl GetPodSpec", map[string]string{
		"namespace": namespace,
		"pod_name":  podName,
	})
	return []byte(fmt.Sprintf("apiVersion: v1\nkind: Pod\nmetadata:\n  name: %s\n  namespace: %s\nspec:\n  containers:\n    - name: main\n", podName, namespace)), nil
}

func (c mockClient) GetPodStatus(namespace, podName string) (string, error) {
	_ = dante_exec.RecordActionEvent("kubectl GetPodStatus", map[string]string{
		"namespace": namespace,
		"pod_name":  podName,
	})
	return "Running", nil
}

func (c mockClient) GetNodes() (GetNodesResponse, error) {
	_ = dante_exec.RecordActionEvent("kubectl GetNodes", nil)
	return GetNodesResponse{
		Items: mockNodes(),
	}, nil
}

func (c mockClient) GetNodesWithLabels(req GetNodesWithLabelsRequest) (GetNodesResponse, error) {
	_ = dante_exec.RecordActionEvent("kubectl GetNodesWithLabels", req)
	filtered := make([]Node, 0, len(mockNodes()))
	for _, node := range mockNodes() {
		if labelsMatchSelector(node.Metadata.Labels, req.LabelSelector) {
			filtered = append(filtered, node)
		}
	}
	return GetNodesResponse{
		Items: filtered,
	}, nil
}

func labelsMatchSelector(labels map[string]string, selector string) bool {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return true
	}

	terms := strings.Split(selector, ",")
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		parts := strings.SplitN(term, "=", 2)
		if len(parts) != 2 {
			return false
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		if labels[key] != value {
			return false
		}
	}
	return true
}

func mockNodes() []Node {
	return []Node{
		{
			Metadata: Metadata{
				Name: "dry-run-gpu-node",
				Labels: map[string]string{
					"node-type":                           "gpu",
					"node.kubernetes.io/instance-type":    "g5.2xlarge",
					"beta.kubernetes.io/instance-type":    "g5.2xlarge",
					"nvidia.com/cuda.driver-version.full": "535.183.06",
					"NodeGroup":                           "gpu",
					"workload-type":                       "mig",
					"node-group":                          "dry-run-mig",
					"nvidia.com/mig.config":               "all-1g.24gb-gfx",
					"nvidia.com/mig.strategy":             "mixed",
				},
			},
			Status: Status{
				Capacity: Capacity{
					CPU:    "8",
					Memory: "32Gi",
				},
				Allocatable: map[string]string{
					"nvidia.com/mig-1g.24gb": "2",
				},
			},
		},
	}
}

func dryRunKubectlExec(flags ...string) []byte {
	if len(flags) == 0 {
		return nil
	}

	joined := strings.Join(flags, " ")

	switch {
	// get-nvcf-api-key: read OpenBao root token secret (base64 decoded by task)
	case openBaoRootTokenSecretPattern.MatchString(joined):
		return []byte("ZHJ5LXJ1bi1vcGVuYmFvLXJvb3QtdG9rZW4=")
	// get-nvcf-api-key: generate OpenBao admin token
	case openBaoAdminTokenExecPattern.MatchString(joined):
		return []byte("token       dry-run-admin-token\n")
	// get-nvcf-api-key: list/create/delete API keys via temporary kubectl run pod.
	case runCommandPattern.MatchString(joined) && apiKeysEndpointPattern.MatchString(joined):
		method := curlMethodPattern.FindStringSubmatch(joined)
		if len(method) < 2 {
			// Default to POST-style response for API key generation when method parsing is ambiguous.
			return []byte(`{"id":"dry-run-api-key-id","value":"dry-run-api-key-value"}`)
		}
		switch method[1] {
		case "GET":
			return []byte(`{"keys":[]}`)
		case "DELETE":
			return []byte(`{}`)
		case "POST":
			return []byte(`{"id":"dry-run-api-key-id","value":"dry-run-api-key-value"}`)
		}
	// deploy-nvcf-gateway-routes and deploy-lls: return hostname-style address fields.
	case hostnameLookupPattern.MatchString(joined):
		return []byte("localhost")
	// deploy-lls: optional IP-based LB lookup path.
	case loadBalancerIPLookupPattern.MatchString(joined):
		return []byte("127.0.0.1")
	// deploy-nvca-operator: namespace and service existence checks.
	case namespaceExistenceLookupPattern.MatchString(joined):
		return []byte("namespace-found")
	case serviceExistenceLookupPattern.MatchString(joined):
		return []byte("service-found")
	// deploy-nvca-operator: service endpoint readiness check.
	case serviceEndpointsLookupPattern.MatchString(joined):
		return []byte("127.0.0.1")
	// Default to non-empty JSON when callers request JSON output.
	case jsonOutputPattern.MatchString(joined):
		return []byte(`{}`)
	}

	return nil
}

func normalizeFlagsForRecord(flags []string) []string {
	out := append([]string(nil), flags...)
	if len(out) < 4 {
		return out
	}

	// Canonicalize kubectl create secret docker-registry option order for stable dry-run snapshots.
	if !(out[0] == "create" && out[1] == "secret" && out[2] == "docker-registry") {
		return out
	}

	dockerArgs := make([]string, 0, 3)
	otherArgs := make([]string, 0, len(out))
	for _, arg := range out {
		if strings.HasPrefix(arg, "--docker-") {
			dockerArgs = append(dockerArgs, arg)
			continue
		}
		otherArgs = append(otherArgs, arg)
	}
	sort.Strings(dockerArgs)

	// Insert sorted --docker-* args before namespace flags (if present), else append.
	insertAt := len(otherArgs)
	for i, arg := range otherArgs {
		if arg == "-n" || strings.HasPrefix(arg, "--namespace=") {
			insertAt = i
			break
		}
	}

	normalized := make([]string, 0, len(out))
	normalized = append(normalized, otherArgs[:insertAt]...)
	normalized = append(normalized, dockerArgs...)
	normalized = append(normalized, otherArgs[insertAt:]...)
	return normalized
}

var (
	openBaoRootTokenSecretPattern   = regexp.MustCompile(`\bget\s+secret\s+openbao-server-root-token\b`)
	openBaoAdminTokenExecPattern    = regexp.MustCompile(`\bexec\s+openbao-server-0\b`)
	runCommandPattern               = regexp.MustCompile(`(?:^|\s)run\s+\S+`)
	apiKeysEndpointPattern          = regexp.MustCompile(`/v1/keys(?:\b|/[^ ]*)`)
	curlMethodPattern               = regexp.MustCompile(`\b-X\s+['"]?(GET|POST|DELETE)['"]?\b`)
	hostnameLookupPattern           = regexp.MustCompile(`\bget\s+(?:gateway|svc)\s+\S+.*jsonpath=\{\.status\.(?:addresses\[0\]\.value|loadBalancer\.ingress\[0\]\.hostname)\}`)
	loadBalancerIPLookupPattern     = regexp.MustCompile(`\bget\s+svc\s+\S+.*jsonpath=\{\.status\.loadBalancer\.ingress\[0\]\.ip\}`)
	namespaceExistenceLookupPattern = regexp.MustCompile(`\bget\s+namespace\s+\S+`)
	serviceExistenceLookupPattern   = regexp.MustCompile(`\bget\s+service\s+\S+`)
	serviceEndpointsLookupPattern   = regexp.MustCompile(`\bget\s+endpoints\s+\S+.*jsonpath=\{\.subsets\[\*\]\.addresses\[\*\]\.ip\}`)
	jsonOutputPattern               = regexp.MustCompile(`(?:^|\s)-o\s+json(?:\s|$)`)
)
