// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package topology generates the deterministic VR NVL72 device-environment configuration.
package topology

import (
	"fmt"
	"net/netip"

	"gopkg.in/yaml.v3"
)

const (
	computeCount    = 18
	switchCount     = 9
	powerShelfCount = 4
)

type document struct {
	Name               string              `yaml:"name"`
	Description        string              `yaml:"description"`
	Version            string              `yaml:"version"`
	Metadata           documentMetadata    `yaml:"metadata"`
	Defaults           defaults            `yaml:"defaults"`
	Equipment          []equipment         `yaml:"equipment"`
	ManagementNetworks []managementNetwork `yaml:"management_networks"`
}

type documentMetadata struct {
	DatacenterID   string `yaml:"datacenter_id"`
	DatacenterName string `yaml:"datacenter_name"`
	Location       string `yaml:"location"`
	Version        string `yaml:"version"`
	LastUpdated    string `yaml:"last_updated"`
	Description    string `yaml:"description"`
}

type defaults struct {
	CapacityThresholds capacityThresholds `yaml:"capacity_thresholds"`
	Monitoring         monitoring         `yaml:"monitoring"`
}

type capacityThresholds struct {
	WarningPercent       int `yaml:"warning_percent"`
	CriticalPercent      int `yaml:"critical_percent"`
	OverloadPercent      int `yaml:"overload_percent"`
	UnderUtilizedPercent int `yaml:"under_utilized_percent"`
}

type monitoring struct {
	PollIntervalSeconds int `yaml:"poll_interval_seconds"`
	TimeoutSeconds      int `yaml:"timeout_seconds"`
	RetryCount          int `yaml:"retry_count"`
}

type equipment struct {
	Label                string                `yaml:"label"`
	Name                 string                `yaml:"name"`
	Type                 string                `yaml:"type"`
	Category             string                `yaml:"category"`
	Protocols            []protocol            `yaml:"protocols,omitempty"`
	Level                int                   `yaml:"level"`
	Location             string                `yaml:"location"`
	Power                power                 `yaml:"power"`
	Parent               *string               `yaml:"parent,omitempty"`
	Container            string                `yaml:"container,omitempty"`
	Feeds                []feed                `yaml:"feeds,omitempty"`
	Children             []string              `yaml:"children"`
	Metadata             map[string]string     `yaml:"metadata,omitempty"`
	ManagementInterfaces []managementInterface `yaml:"management_interfaces,omitempty"`
}

type protocol struct {
	Type                string            `yaml:"type"`
	Address             string            `yaml:"address"`
	Port                int               `yaml:"port,omitempty"`
	UnitID              int               `yaml:"unit_id,omitempty"`
	Community           string            `yaml:"community,omitempty"`
	Version             string            `yaml:"version,omitempty"`
	Scheme              string            `yaml:"scheme,omitempty"`
	ManagementInterface string            `yaml:"management_interface,omitempty"`
	EndpointMode        string            `yaml:"endpoint_mode,omitempty"`
	NVUEPort            int               `yaml:"nvue_port,omitempty"`
	SSHPort             int               `yaml:"ssh_port,omitempty"`
	NMXCPort            int               `yaml:"nmxc_port,omitempty"`
	Hostname            string            `yaml:"hostname,omitempty"`
	SerialNumber        string            `yaml:"serial_number,omitempty"`
	ManagementMAC       string            `yaml:"management_mac,omitempty"`
	ProfileSelection    *profileSelection `yaml:"profile_selection,omitempty"`
	ChassisLocation     *chassisLocation  `yaml:"chassis_location,omitempty"`
	TLS                 *generatedTLS     `yaml:"tls,omitempty"`
	NMXC                *nmxc             `yaml:"nmxc,omitempty"`
	GNMI                *gnmi             `yaml:"gnmi,omitempty"`
	RemoteTransfer      *remoteTransfer   `yaml:"remote_transfer,omitempty"`
}

type profileSelection struct {
	NVOSVersion      string `yaml:"nvos_version"`
	HardwarePlatform string `yaml:"hardware_platform"`
}

type chassisLocation struct {
	TrayIndex  string `yaml:"tray_index"`
	SlotNumber string `yaml:"slot_number"`
	ChassisSN  string `yaml:"chassis_sn"`
	TopologyID string `yaml:"topology_id"`
}

type generatedTLS struct {
	GeneratedSelfSigned bool `yaml:"generated_self_signed"`
}

type nmxc struct {
	Enabled               bool  `yaml:"enabled"`
	AcceptedMinorVersions []int `yaml:"accepted_minor_versions"`
}

type gnmi struct {
	Enabled bool `yaml:"enabled"`
	Port    int  `yaml:"port"`
}

type remoteTransfer struct {
	Enabled        bool     `yaml:"enabled"`
	AllowedSchemes []string `yaml:"allowed_schemes"`
}

type power struct {
	NominalCapacityKW float64 `yaml:"nominal_capacity_kw"`
	MinLoadKW         float64 `yaml:"min_load_kw,omitempty"`
	VoltageKV         float64 `yaml:"voltage_kv,omitempty"`
}

type feed struct {
	Parent   string  `yaml:"parent"`
	Role     string  `yaml:"role"`
	Fraction float64 `yaml:"fraction"`
	Label    string  `yaml:"label"`
}

type managementInterface struct {
	ID         string     `yaml:"id"`
	Kind       string     `yaml:"kind"`
	Network    string     `yaml:"network"`
	MAC        string     `yaml:"mac"`
	Assignment assignment `yaml:"assignment"`
}

type assignment struct {
	Type    string `yaml:"type"`
	Address string `yaml:"address"`
	Prefix  int    `yaml:"prefix"`
	Gateway string `yaml:"gateway"`
}

type managementNetwork struct {
	Label         string        `yaml:"label"`
	Family        string        `yaml:"family"`
	CIDR          string        `yaml:"cidr"`
	MTU           int           `yaml:"mtu"`
	Gateway       string        `yaml:"gateway"`
	HostNetwork   hostNetwork   `yaml:"host_network"`
	DirectConnect directConnect `yaml:"direct_connect"`
}

type hostNetwork struct {
	Mode  string           `yaml:"mode"`
	Linux hostNetworkLinux `yaml:"linux"`
}

type hostNetworkLinux struct {
	Backend           string `yaml:"backend"`
	RouteDevice       string `yaml:"route_device"`
	ApplyOnStartup    bool   `yaml:"apply_on_startup"`
	CleanupOnShutdown bool   `yaml:"cleanup_on_shutdown"`
}

type directConnect struct {
	Mode                    string             `yaml:"mode"`
	Advertise               string             `yaml:"advertise"`
	BindAddress             string             `yaml:"bind_address"`
	RequireDefaultHTTPSPort bool               `yaml:"require_default_https_port"`
	TLS                     directConnectTLS   `yaml:"tls"`
	Ports                   directConnectPorts `yaml:"ports"`
}

type directConnectTLS struct {
	CA      string `yaml:"ca"`
	LeafSAN string `yaml:"leaf_san"`
}

type directConnectPorts struct {
	RedfishHTTPS int `yaml:"redfish_https"`
	NVUEHTTPS    int `yaml:"nvue_https"`
}

// GenerateVRNVL72 returns a complete deterministic VR NVL72 configuration.
func GenerateVRNVL72(rackCount int) ([]byte, error) {
	if rackCount < 1 || rackCount > 42 {
		return nil, fmt.Errorf("VR NVL72 rack count must be between 1 and 42")
	}

	name := fmt.Sprintf("%d VR NVL72 racks", rackCount)
	configuration := document{
		Name:        name,
		Description: fmt.Sprintf("%d VR NVL72 racks with management direct-connect endpoints.", rackCount),
		Version:     "1.0.0",
		Metadata: documentMetadata{
			DatacenterID:   fmt.Sprintf("vr-nvl72-%d-racks", rackCount),
			DatacenterName: name,
			Location:       "Test Facility",
			Version:        "1.0",
			LastUpdated:    "2026-05-21T00:00:00Z",
			Description:    "NVL72 lab for RMS northbound integration tests with Vera Rubin systems.",
		},
		Defaults: defaults{
			CapacityThresholds: capacityThresholds{80, 95, 100, 20},
			Monitoring:         monitoring{10, 5, 3},
		},
		Equipment:          commonEquipment(rackCount),
		ManagementNetworks: make([]managementNetwork, 0, rackCount),
	}

	for rack := 1; rack <= rackCount; rack++ {
		configuration.Equipment = append(configuration.Equipment, rackEquipment(rack)...)
		configuration.ManagementNetworks = append(configuration.ManagementNetworks, rackNetwork(rack))
	}

	return yaml.Marshal(configuration)
}

func commonEquipment(rackCount int) []equipment {
	utility := equipment{
		Label: "lab-utility-a", Name: "Lab Utility A", Type: "utility-substation", Category: "Power",
		Protocols: []protocol{{Type: "ModbusTCP", Address: "127.0.0.1", Port: 12000, UnitID: 1}},
		Level:     0, Location: "Utility Yard", Power: power{NominalCapacityKW: 6000, VoltageKV: 34.5},
		Children: []string{"lab-transformer-a"},
	}
	transformer := powerEquipment("lab-transformer-a", "Lab Transformer A", "transformer", 1, "Electrical Yard", "lab-utility-a", "lab-lvsb-a", 12001)
	switchboard := powerEquipment("lab-lvsb-a", "Lab Low Voltage Switchboard A", "low-voltage-switchboard", 2, "Electrical Room A", "lab-transformer-a", "lab-pdu-a", 12002)
	pdu := powerEquipment("lab-pdu-a", "Lab Floor PDU A", "power-distribution-unit", 3, "Electrical Room A", "lab-lvsb-a", "lab-row-01-rpp", 12003)
	rppParent := "lab-pdu-a"

	rpp := equipment{
		Label: "lab-row-01-rpp", Name: "Lab Row 01 Rack Power Panel", Type: "rack-power-distribution-unit", Category: "Power",
		Protocols: []protocol{{Type: "SNMP", Address: "127.0.0.1", Port: 12100, Community: "public", Version: "2c"}},
		Level:     4, Location: "Row 01", Power: power{NominalCapacityKW: 1500}, Parent: &rppParent,
		Children: make([]string, 0, rackCount*(powerShelfCount+1)),
	}

	for rack := 1; rack <= rackCount; rack++ {
		prefix := rackPrefix(rack)

		rpp.Children = append(rpp.Children, prefix)
		for shelf := 1; shelf <= powerShelfCount; shelf++ {
			rpp.Children = append(rpp.Children, fmt.Sprintf("%s-ps-%d", prefix, shelf))
		}
	}

	return []equipment{utility, transformer, switchboard, pdu, rpp}
}

func powerEquipment(label, name, kind string, level int, location, parent, child string, port int) equipment {
	return equipment{
		Label: label, Name: name, Type: kind, Category: "Power",
		Protocols: []protocol{{Type: "ModbusTCP", Address: "127.0.0.1", Port: port, UnitID: 1}},
		Level:     level, Location: location, Power: power{NominalCapacityKW: 6000}, Parent: &parent,
		Children: []string{child},
	}
}

func rackEquipment(rack int) []equipment {
	prefix := rackPrefix(rack)
	rackText := fmt.Sprintf("%02d", rack)
	result := make([]equipment, 0, 1+powerShelfCount+1+computeCount+switchCount)
	rpp := "lab-row-01-rpp"
	result = append(result, equipment{
		Label: prefix, Name: fmt.Sprintf("Lab Vera Rubin NVL72 Rack %s", rackText),
		Type: "vera-rubin-nvl72-rack", Category: "Nvidia", Level: 5,
		Location: fmt.Sprintf("Row 01 Rack %s", rackText), Power: power{NominalCapacityKW: 227},
		Parent: &rpp, Children: []string{}, Metadata: map[string]string{"platform": "VeraRubin"},
	})

	busbar := prefix + "-busbar"
	for shelf := 1; shelf <= powerShelfCount; shelf++ {
		address := rackAddress(rack, 9+shelf)
		result = append(result, equipment{
			Label: fmt.Sprintf("%s-ps-%d", prefix, shelf),
			Name:  fmt.Sprintf("Lab Vera Rubin Rack %s 110 kW PowerShelf %d", rackText, shelf),
			Type:  "vera-rubin-power-shelf-110kw", Category: "Nvidia",
			Protocols: []protocol{redfishProtocol(address)}, Level: 6,
			Location: fmt.Sprintf("Row 01 Rack %s PowerShelf %d", rackText, shelf),
			Power:    power{NominalCapacityKW: 110}, Parent: &rpp, Container: prefix,
			Children: []string{busbar}, Metadata: map[string]string{"shelf_index": fmt.Sprint(shelf)},
			ManagementInterfaces: []managementInterface{rackInterface(rack, "bmc", "bmc", shelf, address)},
		})
	}

	children := make([]string, 0, computeCount+switchCount)
	feeds := make([]feed, 0, powerShelfCount)
	for shelf := 1; shelf <= powerShelfCount; shelf++ {
		feeds = append(feeds, feed{fmt.Sprintf("%s-ps-%d", prefix, shelf), "Primary", 0.25, "DC"})
	}

	for tray := 1; tray <= computeCount; tray++ {
		children = append(children, fmt.Sprintf("%s-ct-%02d", prefix, tray))
	}
	for tray := 1; tray <= switchCount; tray++ {
		children = append(children, fmt.Sprintf("%s-nvst-%d", prefix, tray))
	}

	result = append(result, equipment{
		Label: busbar, Name: fmt.Sprintf("Lab Vera Rubin Rack %s 5000 A Busbar", rackText),
		Type: "vera-rubin-rack-busbar-5000a", Category: "Nvidia", Level: 7,
		Location: fmt.Sprintf("Row 01 Rack %s", rackText), Power: power{NominalCapacityKW: 227},
		Container: prefix, Feeds: feeds, Children: children,
	})

	for tray := 1; tray <= computeCount; tray++ {
		address := rackAddress(rack, 13+tray)
		label := fmt.Sprintf("%s-ct-%02d", prefix, tray)
		result = append(result, equipment{
			Label: label, Name: fmt.Sprintf("Lab Vera Rubin Rack %s Compute Tray %02d", rackText, tray),
			Type: "vera-rubin-compute-tray", Category: "Nvidia",
			Protocols: []protocol{redfishProtocol(address)}, Level: 8,
			Location: fmt.Sprintf("Row 01 Rack %s Compute Tray %02d", rackText, tray),
			Power:    power{NominalCapacityKW: 11, MinLoadKW: 1.2}, Parent: &busbar, Container: prefix,
			Children: []string{}, Metadata: map[string]string{"tray_index": fmt.Sprintf("%02d", tray)},
			ManagementInterfaces: []managementInterface{rackInterface(rack, "bmc", "bmc", powerShelfCount+tray, address)},
		})
	}

	for tray := 1; tray <= switchCount; tray++ {
		bmcAddress := rackAddress(rack, 30+2*tray)
		nvosAddress := rackAddress(rack, 31+2*tray)
		label := fmt.Sprintf("%s-nvst-%d", prefix, tray)
		bmcOrdinal := powerShelfCount + computeCount + 2*tray - 1
		nvosOrdinal := bmcOrdinal + 1
		result = append(result, equipment{
			Label: label, Name: fmt.Sprintf("Lab Vera Rubin Rack %s NVLink Switch Tray %d", rackText, tray),
			Type: "vera-rubin-nvl-switch-tray", Category: "Nvidia",
			Protocols: []protocol{redfishProtocol(bmcAddress), nvosProtocol(rack, tray, label, nvosAddress, nvosOrdinal)},
			Level:     8, Location: fmt.Sprintf("Row 01 Rack %s NVLink Switch Tray %d", rackText, tray),
			Power: power{NominalCapacityKW: 2.2, MinLoadKW: 0.4}, Parent: &busbar, Container: prefix,
			Children: []string{}, Metadata: map[string]string{"switch_index": fmt.Sprint(tray)},
			ManagementInterfaces: []managementInterface{
				rackInterface(rack, "bmc", "bmc", bmcOrdinal, bmcAddress),
				rackInterface(rack, "nvos", "nvos", nvosOrdinal, nvosAddress),
			},
		})
	}
	return result
}

func redfishProtocol(address string) protocol {
	return protocol{Type: "Redfish", Address: address, Port: 443, Scheme: "https", ManagementInterface: "bmc", EndpointMode: "direct_connect"}
}

func nvosProtocol(rack, tray int, hostname, address string, macOrdinal int) protocol {
	return protocol{
		Type: "NVOS", Address: address, NVUEPort: 443, SSHPort: 22, NMXCPort: 9370,
		Hostname: hostname, SerialNumber: fmt.Sprintf("RMS-TEST-VR42-%02d-%d", rack, tray),
		ManagementMAC:       rackMAC(rack, macOrdinal),
		ProfileSelection:    &profileSelection{NVOSVersion: "25.03.0762", HardwarePlatform: "vera-rubin-nvl-switch-tray"},
		ManagementInterface: "nvos", EndpointMode: "direct_connect",
		ChassisLocation: &chassisLocation{
			TrayIndex: fmt.Sprint(tray - 1), SlotNumber: fmt.Sprint(tray),
			ChassisSN: fmt.Sprintf("RMS-TEST-CHASSIS-VR42-%02d", rack), TopologyID: "VR NVL72",
		},
		TLS:            &generatedTLS{GeneratedSelfSigned: true},
		NMXC:           &nmxc{Enabled: true, AcceptedMinorVersions: []int{20, 5}},
		GNMI:           &gnmi{Enabled: true, Port: 9339},
		RemoteTransfer: &remoteTransfer{Enabled: true, AllowedSchemes: []string{"ftp", "http", "https", "scp", "sftp"}},
	}
}

func rackInterface(rack int, id, kind string, ordinal int, address string) managementInterface {
	return managementInterface{
		ID: id, Kind: kind, Network: fmt.Sprintf("oob-%02d", rack), MAC: rackMAC(rack, ordinal),
		Assignment: assignment{Type: "static", Address: address, Prefix: 26, Gateway: rackAddress(rack, 1)},
	}
}

func rackNetwork(rack int) managementNetwork {
	return managementNetwork{
		Label: fmt.Sprintf("oob-%02d", rack), Family: "ipv4", CIDR: rackAddress(rack, 0) + "/26",
		MTU: 1500, Gateway: rackAddress(rack, 1),
		HostNetwork: hostNetwork{Mode: "managed", Linux: hostNetworkLinux{
			Backend: "rtnetlink_local_route", RouteDevice: "lo", ApplyOnStartup: true, CleanupOnShutdown: true,
		}},
		DirectConnect: directConnect{
			Mode: "routed_prefix", Advertise: "assigned_ip", BindAddress: "0.0.0.0", RequireDefaultHTTPSPort: true,
			TLS:   directConnectTLS{CA: "device-environment-ca", LeafSAN: "ip"},
			Ports: directConnectPorts{RedfishHTTPS: 443, NVUEHTTPS: 443},
		},
	}
}

func rackPrefix(rack int) string {
	return fmt.Sprintf("lab-vera-rubin-rack-%02d", rack)
}

func rackAddress(rack, offset int) string {
	base := (rack - 1) * 64
	return netip.AddrFrom4([4]byte{198, 19, byte(base / 256), byte(base%256 + offset)}).String()
}

func rackMAC(rack, ordinal int) string {
	return fmt.Sprintf("02:56:52:%02x:00:%02x", rack, ordinal)
}
