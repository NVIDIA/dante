// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	pb "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpb"
)

type topology struct {
	Equipment []equipment `yaml:"equipment"`
}

type equipment struct {
	Label                string                `yaml:"label"`
	Type                 string                `yaml:"type"`
	Container            string                `yaml:"container"`
	Protocols            []protocol            `yaml:"protocols"`
	ManagementInterfaces []managementInterface `yaml:"management_interfaces"`
}

type protocol struct {
	Type     string `yaml:"type"`
	Address  string `yaml:"address"`
	Port     uint32 `yaml:"port"`
	NVUEPort uint32 `yaml:"nvue_port"`
	Hostname string `yaml:"hostname"`
}

type managementInterface struct {
	ID         string     `yaml:"id"`
	Assignment assignment `yaml:"assignment"`
	MAC        string     `yaml:"mac"`
}

type assignment struct {
	Address string `yaml:"address"`
}

type rackNodes struct {
	all      []*pb.NodeInfo
	computes []*pb.NodeInfo
	switches []*pb.NodeInfo
}

func loadRackNodes(path, rackLabel, rackID string) (rackNodes, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return rackNodes{}, fmt.Errorf("read VR NVL72 topology: %w", err)
	}
	document := topology{}
	if err := yaml.Unmarshal(contents, &document); err != nil {
		return rackNodes{}, fmt.Errorf("parse VR NVL72 topology: %w", err)
	}

	computes := []equipment{}
	switches := []equipment{}
	for _, item := range document.Equipment {
		if item.Container != rackLabel {
			continue
		}

		switch item.Type {
		case "vera-rubin-compute-tray":
			computes = append(computes, item)
		case "vera-rubin-nvl-switch-tray":
			switches = append(switches, item)
		}
	}
	sort.Slice(computes, func(i, j int) bool { return computes[i].Label < computes[j].Label })
	sort.Slice(switches, func(i, j int) bool { return switches[i].Label < switches[j].Label })

	result := rackNodes{}
	for index, item := range computes {
		node, err := nodeInfo(item, fmt.Sprintf("compute-%02d", index+1), rackID, pb.NodeType_COMPUTE_VRNVL72_NVIDIA)
		if err != nil {
			return rackNodes{}, err
		}
		result.computes = append(result.computes, node)
	}
	for index, item := range switches {
		nodeID := fmt.Sprintf("switch-%02d", index+1)
		node, err := nodeInfo(item, nodeID, rackID, pb.NodeType_SWITCH_VRNVL72_NVIDIA)
		if err != nil {
			return rackNodes{}, err
		}
		result.switches = append(result.switches, node)
	}
	result.all = append(append([]*pb.NodeInfo{}, result.computes...), result.switches...)
	if len(result.computes) != 18 || len(result.switches) != 9 {
		return rackNodes{}, fmt.Errorf("VR NVL72 rack %q resolved %d compute and %d switch nodes, expected 18 and 9", rackLabel, len(result.computes), len(result.switches))
	}
	return result, nil
}

func nodeInfo(item equipment, nodeID, rackID string, nodeType pb.NodeType) (*pb.NodeInfo, error) {
	bmc, ok := findProtocol(item.Protocols, "Redfish")
	if !ok {
		return nil, fmt.Errorf("topology node %q has no Redfish endpoint", item.Label)
	}
	node := &pb.NodeInfo{
		NodeId:      nodeID,
		RackId:      rackID,
		Type:        &nodeType,
		BmcEndpoint: endpoint(bmc.Address, bmc.Port, interfaceMAC(item.ManagementInterfaces, "bmc"), "root", "0penBmc", ""),
	}
	if nodeType == pb.NodeType_SWITCH_VRNVL72_NVIDIA {
		host, found := findProtocol(item.Protocols, "NVOS")
		if !found {
			return nil, fmt.Errorf("topology switch %q has no host endpoint", item.Label)
		}
		node.HostEndpoint = endpoint(host.Address, host.NVUEPort, interfaceMAC(item.ManagementInterfaces, "nvos"), "nvosadmin", "nvos-password", host.Hostname)
	}
	return node, nil
}

func endpoint(address string, port uint32, mac, username, password, hostname string) *pb.Endpoint {
	return &pb.Endpoint{
		Interface: &pb.NetworkInterface{IpAddress: address, MacAddress: mac, HostName: optionalString(hostname)},
		Port:      port,
		Credentials: &pb.Credentials{Auth: &pb.Credentials_UserPass{UserPass: &pb.UsernamePassword{
			Username: username,
			Password: password,
		}}},
	}
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func findProtocol(protocols []protocol, kind string) (protocol, bool) {
	for _, candidate := range protocols {
		if candidate.Type == kind {
			return candidate, true
		}
	}
	return protocol{}, false
}

func interfaceMAC(interfaces []managementInterface, id string) string {
	for _, candidate := range interfaces {
		if candidate.ID == id {
			return candidate.MAC
		}
	}
	return ""
}

func (nodes rackNodes) selectNodes(selector string) ([]*pb.NodeInfo, error) {
	byID := make(map[string]*pb.NodeInfo, len(nodes.all))
	for _, node := range nodes.all {
		byID[node.NodeId] = node
	}

	selected := []*pb.NodeInfo{}
	seen := make(map[string]bool, len(nodes.all))

	for _, token := range strings.Split(selector, ",") {
		name := strings.TrimSpace(token)

		var matches []*pb.NodeInfo

		switch name {
		case "computes":
			matches = nodes.computes
		case "switches":
			matches = nodes.switches
		case "primary_switch":
			if len(nodes.switches) == 0 {
				return nil, fmt.Errorf("VR NVL72 topology contains no switches")
			}

			matches = nodes.switches[:1]
		case "rms_all":
			matches = nodes.all
		default:
			node, ok := byID[name]
			if !ok {
				return nil, fmt.Errorf("unknown RMS test node selector %q", token)
			}

			matches = []*pb.NodeInfo{node}
		}

		for _, node := range matches {
			if seen[node.NodeId] {
				continue
			}

			seen[node.NodeId] = true
			selected = append(selected, node)
		}
	}

	return cloneNodes(selected), nil
}

func cloneNodes(nodes []*pb.NodeInfo) []*pb.NodeInfo {
	result := make([]*pb.NodeInfo, len(nodes))
	copy(result, nodes)
	return result
}
