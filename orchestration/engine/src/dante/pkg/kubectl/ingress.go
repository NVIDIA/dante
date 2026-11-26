// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"encoding/json"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

// IngressEntry provides a simplified view of a Kubernetes Ingress resource
type IngressEntry struct {
	Name      string
	Namespace string
	Class     string
	Hosts     string
	Address   string
	Ports     string
}

// k8sIngress represents the Kubernetes Ingress API structure
type k8sIngress struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Spec struct {
		IngressClassName string `json:"ingressClassName"`
		Rules            []struct {
			Host string `json:"host"`
		} `json:"rules"`
		TLS []struct{} `json:"tls"`
	} `json:"spec"`
	Status struct {
		LoadBalancer struct {
			Ingress []struct {
				IP       string `json:"ip"`
				Hostname string `json:"hostname"`
			} `json:"ingress"`
		} `json:"loadBalancer"`
	} `json:"status"`
}

// k8sIngressList represents a list of Kubernetes Ingress resources
type k8sIngressList struct {
	Items []k8sIngress `json:"items"`
}

// GetIngress retrieves a specific ingress by name in the given namespace
func (c client) GetIngress(name, namespace string) (IngressEntry, error) {
	if namespace == "" {
		return IngressEntry{}, fmt.Errorf("namespace is required for GetIngress")
	}

	stdout, stderr, err := c.Exec("get", "ingress", name, "-n", namespace, "-o", "json")
	if err != nil {
		log.Warn("Failed to get ingress", "name", name, "namespace", namespace, "stderr", string(stderr))
		return IngressEntry{}, fmt.Errorf("failed to get ingress %s in namespace %s: %w", name, namespace, err)
	}

	var ingress k8sIngress
	if err := json.Unmarshal(stdout, &ingress); err != nil {
		return IngressEntry{}, fmt.Errorf("failed to parse ingress data: %w", err)
	}

	return convertToIngressEntry(ingress), nil
}

// GetIngressAll retrieves all ingresses, optionally filtered by namespace
func (c client) GetIngressAll(namespace string) ([]IngressEntry, error) {
	args := []string{"get", "ingress", "-o", "json"}

	if namespace == "" {
		args = append(args, "--all-namespaces")
	} else {
		args = append(args, "-n", namespace)
	}

	stdout, stderr, err := c.Exec(args...)
	if err != nil {
		logContext := "all namespaces"
		if namespace != "" {
			logContext = fmt.Sprintf("namespace %s", namespace)
		}
		log.Warn("Failed to get ingresses", "context", logContext, "stderr", string(stderr))
		return nil, fmt.Errorf("failed to get ingresses in %s: %w", logContext, err)
	}

	var ingressList k8sIngressList
	if err := json.Unmarshal(stdout, &ingressList); err != nil {
		return nil, fmt.Errorf("failed to parse ingress list data: %w", err)
	}

	return convertToIngressEntries(ingressList.Items), nil
}

// convertToIngressEntries converts a slice of k8sIngress to IngressEntry
func convertToIngressEntries(ingresses []k8sIngress) []IngressEntry {
	result := make([]IngressEntry, len(ingresses))

	for i, ingress := range ingresses {
		result[i] = convertToIngressEntry(ingress)
	}

	return result
}

// convertToIngressEntry converts a k8sIngress to IngressEntry
func convertToIngressEntry(ingress k8sIngress) IngressEntry {
	entry := IngressEntry{
		Name:      ingress.Metadata.Name,
		Namespace: ingress.Metadata.Namespace,
		Class:     ingress.Spec.IngressClassName,
		Hosts:     "*",  // Default to wildcard
		Ports:     "80", // Default port
	}

	// Get the host if available
	if len(ingress.Spec.Rules) > 0 && ingress.Spec.Rules[0].Host != "" {
		entry.Hosts = ingress.Spec.Rules[0].Host
	}

	// Get the address if available
	if len(ingress.Status.LoadBalancer.Ingress) > 0 {
		lb := ingress.Status.LoadBalancer.Ingress[0]
		if lb.IP != "" {
			entry.Address = lb.IP
		} else if lb.Hostname != "" {
			entry.Address = lb.Hostname
		}
	}

	// Set ports based on TLS
	if len(ingress.Spec.TLS) > 0 {
		entry.Ports = "80, 443"
	}

	return entry
}
