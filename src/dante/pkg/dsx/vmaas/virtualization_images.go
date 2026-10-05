// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"gopkg.in/yaml.v3"
)

const kubevirtImageVersion = "1-7-3-dsx-kubevirt-aie-8f18b96b"
const cdiImageVersion = "v1.63.0"

func (req TenantVirtualizationRequest) cdiPullSecretName() string {
	if req.CDIPullSecretName != "" {
		return req.CDIPullSecretName
	}
	return req.PullSecretName
}

// virtualizationManifests redirects only the pinned images embedded in these
// operators. Empty selections preserve upstream references byte for byte.
func virtualizationManifests(req TenantVirtualizationRequest) (string, string, string, error) {
	kubevirt := strings.ReplaceAll(kubevirtOperatorManifest, "DANTE_PULL_SECRET_NAME", req.PullSecretName)
	kubevirt, err := mirrorOperatorImages(kubevirt, VMaaSImageRepositoryPrefix, req.KubeVirtImageRepositoryPrefix, kubevirtImageVersion,
		[]string{"virt-operator", "virt-api", "virt-controller", "virt-handler", "virt-launcher"})
	if err != nil {
		return "", "", "", fmt.Errorf("KubeVirt images: %w", err)
	}
	cdi, err := mirrorOperatorImages(cdiOperatorManifest, "quay.io/kubevirt", req.CDIImageRepositoryPrefix, cdiImageVersion,
		[]string{"cdi-operator", "cdi-controller", "cdi-importer", "cdi-cloner", "cdi-apiserver", "cdi-uploadserver", "cdi-uploadproxy"})
	if err != nil {
		return "", "", "", fmt.Errorf("CDI images: %w", err)
	}
	cr := cdiCRManifest
	if req.CDIImageRepositoryPrefix != "" || req.CDIPullSecretName != "" {
		cdi, err = transformManifest(cdi, func(doc *yaml.Node) error {
			if nodeValue(doc, "kind") == "Deployment" && nodeValue(doc, "metadata", "name") == "cdi-operator" {
				setPullSecret(mappingPath(doc, "spec", "template", "spec"), req.cdiPullSecretName())
			}
			return nil
		})
		if err != nil {
			return "", "", "", err
		}
		cr, err = transformManifest(cr, func(doc *yaml.Node) error {
			setPullSecret(mappingPath(doc, "spec", "config"), req.cdiPullSecretName())
			return nil
		})
		if err != nil {
			return "", "", "", err
		}
	}
	return kubevirt, cdi, cr, nil
}

func mirrorOperatorImages(manifest, source, destination, version string, names []string) (string, error) {
	if destination == "" {
		return manifest, nil
	}
	replacements := make(map[string]string, len(names))
	for _, name := range names {
		ref, err := (cachetypes.Config{Repository: destination}).Resolve(name, name, version)
		if err != nil {
			return "", err
		}
		replacements[source+"/"+name+":"+version] = ref
	}
	seen := make(map[string]bool, len(replacements))
	rendered, err := transformManifest(manifest, func(doc *yaml.Node) error {
		var visit func(*yaml.Node)
		visit = func(n *yaml.Node) {
			if n.Kind == yaml.ScalarNode && n.Tag == "!!str" {
				if replacement, ok := replacements[n.Value]; ok {
					seen[n.Value] = true
					n.Value = replacement
				}
			}
			for _, child := range n.Content {
				visit(child)
			}
		}
		visit(doc)
		return nil
	})
	if err != nil {
		return "", err
	}
	for original := range replacements {
		if !seen[original] {
			return "", fmt.Errorf("pinned image %q is absent from the operator manifest", original)
		}
	}
	return rendered, nil
}

func transformManifest(manifest string, transform func(*yaml.Node) error) (string, error) {
	decoder := yaml.NewDecoder(strings.NewReader(manifest))
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	for {
		var doc yaml.Node
		if err := decoder.Decode(&doc); err != nil {
			if err == io.EOF {
				break
			}
			return "", fmt.Errorf("decode operator manifest: %w", err)
		}
		if len(doc.Content) == 0 {
			continue
		}
		if err := transform(doc.Content[0]); err != nil {
			return "", err
		}
		if err := encoder.Encode(&doc); err != nil {
			return "", fmt.Errorf("encode operator manifest: %w", err)
		}
	}
	if err := encoder.Close(); err != nil {
		return "", err
	}
	return output.String(), nil
}

func nodeValue(node *yaml.Node, keys ...string) string {
	for _, key := range keys {
		var found *yaml.Node
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				found = node.Content[i+1]
				break
			}
		}
		if found == nil {
			return ""
		}
		node = found
	}
	return node.Value
}

func mappingPath(node *yaml.Node, keys ...string) *yaml.Node {
	for _, key := range keys {
		var found *yaml.Node
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				found = node.Content[i+1]
				break
			}
		}
		if found == nil {
			found = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, found)
		}
		node = found
	}
	return node
}

func setPullSecret(node *yaml.Node, name string) {
	sequence := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"}, {Kind: yaml.ScalarNode, Tag: "!!str", Value: name},
		}},
	}}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == "imagePullSecrets" {
			node.Content[i+1] = sequence
			return
		}
	}
	node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "imagePullSecrets"}, sequence)
}
