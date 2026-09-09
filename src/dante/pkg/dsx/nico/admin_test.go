// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"gotest.tools/v3/assert"
)

func TestClientCertificateAndForgeDryRunDoNotRecordSecrets(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	previousRecordFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecordFile
	})

	client := NewRemoteClient(nil, "/remote/kubeconfig")
	assert.NilError(t, client.ReconcileSiteExplorerCredentials(SiteExplorerCredentialsRequest{
		SiteRootUsername: "root", SiteRootPassword: "site-root-do-not-record",
		UEFIUsername: "admin", DPUUEFIPassword: "dpu-uefi-do-not-record",
		HostUEFIPassword: "host-uefi-do-not-record",
	}))
	certificate, err := client.CreateClientCertificate(ClientCertificateRequest{})
	assert.NilError(t, err)
	err = client.ReconcileBMCRootCredentials(context.Background(), certificate, ForgeAdminRequest{
		Credentials: []BMCRootCredential{{
			MACAddress: "02:00:00:01:00:01",
			Username:   "root",
			Password:   "do-not-record-this",
		}},
	})
	assert.NilError(t, err)
	assert.NilError(t, client.SetSiteExplorerMachineCreation(context.Background(), certificate, true))
	links, err := client.GetExpectedMachineLinks(context.Background(), certificate, ExpectedMachineLinksRequest{
		ExpectedMachines: []ExpectedMachineLinkIdentity{{
			ExpectedMachineID: "dry-run-expected-1", BMCMACAddress: "02:00:00:01:01:01", ChassisSerialNumber: "chassis-1",
		}},
	})
	assert.NilError(t, err)
	assert.Equal(t, len(links), 1)
	assert.Equal(t, links[0].MachineID, "dry-run-core-machine-1")
	assert.NilError(t, client.SetMachineBootOverrides(context.Background(), certificate, MachineBootOverrideRequest{
		MACAddresses: []string{"02:00:00:01:00:03"},
		CustomPXE:    "chain ${base-url}/internal/aarch64/qcow-imager.efi",
	}))
	assert.NilError(t, client.RevokeClientCertificate(certificate))

	record, err := os.ReadFile(dante_exec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(record), "nico create client certificate"))
	assert.Assert(t, strings.Contains(string(record), "nico reconcile Site Explorer credentials"))
	assert.Assert(t, strings.Contains(string(record), "nico forge create BMC credential"))
	assert.Assert(t, strings.Contains(string(record), "nico set Site Explorer machine creation"))
	assert.Assert(t, strings.Contains(string(record), "nico forge observe Expected Machine link"))
	assert.Assert(t, strings.Contains(string(record), "nico set Machine boot override"))
	assert.Assert(t, strings.Contains(string(record), "nico revoke client certificate"))
	assert.Assert(t, !strings.Contains(string(record), "do-not-record-this"))
	for _, secret := range []string{"site-root-do-not-record", "dpu-uefi-do-not-record", "host-uefi-do-not-record"} {
		assert.Assert(t, !strings.Contains(string(record), secret))
	}
}

func TestNormalizeSiteExplorerCredentialsRequiresCompleteValues(t *testing.T) {
	_, err := normalizeSiteExplorerCredentialsRequest(SiteExplorerCredentialsRequest{
		SiteRootUsername: "root", SiteRootPassword: "site-root",
		UEFIUsername: "admin", DPUUEFIPassword: "bluefield",
	})
	assert.ErrorContains(t, err, "non-empty usernames and passwords")
}

func TestNormalizeMachineBootOverrideRequestRejectsInvalidOrDuplicateMACs(t *testing.T) {
	_, _, err := normalizeMachineBootOverrideRequest(MachineBootOverrideRequest{
		MACAddresses: []string{"not-a-mac"}, CustomPXE: "chain image.efi",
	})
	assert.ErrorContains(t, err, "invalid NICo boot override MAC address")

	_, _, err = normalizeMachineBootOverrideRequest(MachineBootOverrideRequest{
		MACAddresses: []string{"02:00:00:01:00:03", " 02:00:00:01:00:03 "}, CustomPXE: "chain image.efi",
	})
	assert.ErrorContains(t, err, "duplicate NICo boot override MAC address")
}

func TestNormalizeForgeAdminRequestRejectsInvalidOrDuplicateCredentials(t *testing.T) {
	_, err := normalizeForgeAdminRequest(ForgeAdminRequest{Credentials: []BMCRootCredential{{
		MACAddress: "not-a-mac", Username: "root", Password: "secret",
	}}})
	assert.ErrorContains(t, err, "invalid NICo BMC credential MAC address")

	_, err = normalizeForgeAdminRequest(ForgeAdminRequest{Credentials: []BMCRootCredential{
		{MACAddress: "02:00:00:01:00:01", Username: "root", Password: "secret"},
		{MACAddress: "02:00:00:01:00:01", Username: "root", Password: "secret"},
	}})
	assert.ErrorContains(t, err, "duplicate NICo BMC credential")
}

func TestInvokeDynamicUnaryBuildsForgeCredentialRequest(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	connection := &captureGRPCConnection{}
	err := invokeDynamicUnary(context.Background(), connection, service, forgeCreateCredentialMethod, map[protoreflect.Name]any{
		"credential_type": rootBMCByMACCredentialType,
		"username":        "root",
		"password":        "factory-password",
		"mac_address":     "02:00:00:01:00:01",
	})
	assert.NilError(t, err)
	assert.Equal(t, connection.method, "/forge.Forge/CreateCredential")

	message, ok := connection.request.(*dynamicpb.Message)
	assert.Assert(t, ok)
	fields := message.Descriptor().Fields()
	assert.Equal(t, message.Get(fields.ByName("credential_type")).Enum(), protoreflect.EnumNumber(8))
	assert.Equal(t, message.Get(fields.ByName("username")).String(), "root")
	assert.Equal(t, message.Get(fields.ByName("password")).String(), "factory-password")
	assert.Equal(t, message.Get(fields.ByName("mac_address")).String(), "02:00:00:01:00:01")
}

func TestInvokeDynamicUnaryBuildsDynamicConfigRequest(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	connection := &captureGRPCConnection{}
	err := invokeDynamicUnary(context.Background(), connection, service, forgeSetDynamicConfigMethod, map[protoreflect.Name]any{
		"setting": createMachinesConfigSetting,
		"value":   "true",
		"expiry":  "60h",
	})
	assert.NilError(t, err)
	assert.Equal(t, connection.method, "/forge.Forge/SetDynamicConfig")

	message, ok := connection.request.(*dynamicpb.Message)
	assert.Assert(t, ok)
	fields := message.Descriptor().Fields()
	assert.Equal(t, message.Get(fields.ByName("setting")).Enum(), protoreflect.EnumNumber(1))
	assert.Equal(t, message.Get(fields.ByName("value")).String(), "true")
	assert.Equal(t, message.Get(fields.ByName("expiry")).String(), "60h")
}

func TestInvokeDynamicUnaryBuildsLockdownRequest(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	connection := &captureGRPCConnection{}
	err := invokeDynamicUnary(context.Background(), connection, service, forgeLockdownMethod, map[protoreflect.Name]any{
		"bmc_endpoint_request": map[protoreflect.Name]any{"ip_address": "192.168.50.250"},
		"action":               forgeEnableLockdownAction,
	})
	assert.NilError(t, err)
	assert.Equal(t, connection.method, "/forge.Forge/Lockdown")

	message, ok := connection.request.(*dynamicpb.Message)
	assert.Assert(t, ok)
	fields := message.Descriptor().Fields()
	endpoint := message.Get(fields.ByName("bmc_endpoint_request")).Message()
	assert.Equal(t, endpoint.Get(endpoint.Descriptor().Fields().ByName("ip_address")).String(), "192.168.50.250")
	assert.Equal(t, message.Get(fields.ByName("action")).Enum(), protoreflect.EnumNumber(0))
}

func TestInvokeDynamicUnaryBuildsNestedDPUMachineDiscovery(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	connection := &captureGRPCConnection{}
	machine := DPUMachineDiscovery{
		MachineInterfaceID: "d0f13e06-3640-4dfe-b0ba-34f0b86ed31f",
		ProductSerial:      "MT020000010003",
		BoardSerial:        "Unspecified Base Board Serial Number",
		ChassisSerial:      "Unspecified Chassis Board Serial Number",
		FactoryMACAddress:  "02:00:00:01:00:02",
	}
	_, err := invokeDynamicUnaryResponse(context.Background(), connection, service, forgeDiscoverMachineMethod, dpuMachineDiscoveryValues(machine))
	assert.NilError(t, err)
	assert.Equal(t, connection.method, "/forge.Forge/DiscoverMachine")

	message, ok := connection.request.(*dynamicpb.Message)
	assert.Assert(t, ok)
	fields := message.Descriptor().Fields()
	assert.Equal(t, message.Get(fields.ByName("create_machine")).Bool(), true)
	assert.Equal(t, message.Get(fields.ByName("discovery_reporter")).Enum(), protoreflect.EnumNumber(2))
	interfaceMessage := message.Get(fields.ByName("machine_interface_id")).Message()
	assert.Equal(t, interfaceMessage.Get(interfaceMessage.Descriptor().Fields().ByName("value")).String(), machine.MachineInterfaceID)
	info := message.Get(fields.ByName("info")).Message()
	dmi := info.Get(info.Descriptor().Fields().ByName("dmi_data")).Message()
	assert.Equal(t, dmi.Get(dmi.Descriptor().Fields().ByName("product_serial")).String(), machine.ProductSerial)
	dpu := info.Get(info.Descriptor().Fields().ByName("dpu_info")).Message()
	assert.Equal(t, dpu.Get(dpu.Descriptor().Fields().ByName("factory_mac_address")).String(), machine.FactoryMACAddress)
	assert.Equal(t, info.Get(info.Descriptor().Fields().ByName("cpu_info")).List().Len(), 1)
	assert.Equal(t, info.Get(info.Descriptor().Fields().ByName("memory_device_groups")).List().Len(), 1)
}

func TestLinkedExpectedMachinesFromDynamicResponse(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	method := service.Methods().ByName(forgeGetExpectedMachineLinksMethod)
	response := dynamicpb.NewMessage(method.Output())
	err := setDynamicMessageFields(response, map[protoreflect.Name]any{
		"expected_machines": []map[protoreflect.Name]any{{
			"chassis_serial_number":     "chassis-2",
			"bmc_mac_address":           "02:00:00:02:01:01",
			"interface_id":              "interface-2",
			"explored_endpoint_address": "192.168.32.12",
			"machine_id":                map[protoreflect.Name]any{"id": "predicted-host-2"},
			"expected_machine_id":       map[protoreflect.Name]any{"value": "expected-2"},
		}, {
			"chassis_serial_number": "chassis-3",
			"bmc_mac_address":       "02:00:00:03:01:01",
			"expected_machine_id":   map[protoreflect.Name]any{"value": "expected-3"},
		}},
	})
	assert.NilError(t, err)
	links, err := linkedExpectedMachinesFromDynamic(response)
	assert.NilError(t, err)
	assert.Equal(t, len(links), 2)
	assert.Equal(t, links[0].ExpectedMachineID, "expected-2")
	assert.Equal(t, links[0].MachineID, "predicted-host-2")
	assert.Equal(t, links[0].MachineInterfaceID, "interface-2")
	assert.Equal(t, links[0].ExploredEndpointAddress, "192.168.32.12")
	assert.Equal(t, links[1].ExpectedMachineID, "expected-3")
	assert.Equal(t, links[1].MachineID, "")
}

func TestInvokeDynamicUnaryUsesExpectedMachineLinkMethod(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	connection := &captureGRPCConnection{}
	response, err := invokeDynamicUnaryResponse(context.Background(), connection, service, forgeGetExpectedMachineLinksMethod, nil)
	assert.NilError(t, err)
	assert.Equal(t, connection.method, "/forge.Forge/GetAllExpectedMachinesLinked")
	links, err := linkedExpectedMachinesFromDynamic(response)
	assert.NilError(t, err)
	assert.Equal(t, len(links), 0)
}

func TestCoreMachineStatesDistinguishesCandidateFromActualMachine(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	connection := &captureGRPCConnection{}
	response, err := invokeDynamicUnaryResponse(context.Background(), connection, service, "FindMachinesByIds", map[protoreflect.Name]any{
		"machine_ids": []map[protoreflect.Name]any{{"id": "host-1"}, {"id": "candidate-2"}},
	})
	assert.NilError(t, err)
	assert.Equal(t, connection.method, "/forge.Forge/FindMachinesByIds")
	request := connection.request.(*dynamicpb.Message)
	assert.Equal(t, request.Get(request.Descriptor().Fields().ByName("machine_ids")).List().Len(), 2)
	requested := map[string]struct{}{"host-1": {}, "candidate-2": {}}
	states, err := coreMachineStatesFromDynamic(response, requested)
	assert.NilError(t, err)
	assert.Equal(t, len(states), 0)
	assert.NilError(t, setDynamicMessageFields(response, map[protoreflect.Name]any{
		"machines": []map[protoreflect.Name]any{{"id": map[protoreflect.Name]any{"id": "host-1"}, "state": "DPUInitializing/WaitingForPlatformPowerOff"}},
	}))
	states, err = coreMachineStatesFromDynamic(response, requested)
	assert.NilError(t, err)
	assert.Equal(t, len(states), 1)
	assert.Equal(t, states["host-1"], "DPUInitializing/WaitingForPlatformPowerOff")
	_, err = coreMachineStatesFromDynamic(response, map[string]struct{}{"candidate-2": {}})
	assert.ErrorContains(t, err, "unrequested Machine")
}

func TestForgeMachineStateFromDynamicResponse(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	method := service.Methods().ByName(forgeFindMachinesByIDsMethod)
	response := dynamicpb.NewMessage(method.Output())
	err := setDynamicMessageFields(response, map[protoreflect.Name]any{
		"machines": []map[protoreflect.Name]any{{
			"id": map[protoreflect.Name]any{"id": "fm100predicted"}, "state": "ConfigureAstra/EnableNics",
		}},
	})
	assert.NilError(t, err)
	state, found, err := forgeMachineStateFromDynamic(response, "fm100predicted")
	assert.NilError(t, err)
	assert.Assert(t, found)
	assert.Equal(t, state, "ConfigureAstra/EnableNics")
}

func TestInvokeDynamicUnaryBuildsDeleteExpectedMachineRequest(t *testing.T) {
	service := testForgeServiceDescriptor(t)
	connection := &captureGRPCConnection{}
	expectedMachineID := "307285a9-5c1c-4330-94c8-e5d8a3fd9b57"
	err := invokeDynamicUnary(context.Background(), connection, service, forgeDeleteExpectedMachineMethod, map[protoreflect.Name]any{
		"id": map[protoreflect.Name]any{"value": expectedMachineID},
	})
	assert.NilError(t, err)
	assert.Equal(t, connection.method, "/forge.Forge/DeleteExpectedMachine")

	message, ok := connection.request.(*dynamicpb.Message)
	assert.Assert(t, ok)
	id := message.Get(message.Descriptor().Fields().ByName("id")).Message()
	assert.Equal(t, id.Get(id.Descriptor().Fields().ByName("value")).String(), expectedMachineID)
}

func TestDeleteForgeExpectedMachineValidatesIDInDryRun(t *testing.T) {
	client := NewClient("")
	certificate := &ClientCertificate{dryRun: true}
	assert.ErrorContains(t, client.DeleteForgeExpectedMachine(context.Background(), certificate, "not-a-uuid"), "must be a UUID")
	assert.NilError(t, client.DeleteForgeExpectedMachine(context.Background(), certificate, "307285a9-5c1c-4330-94c8-e5d8a3fd9b57"))
}

func TestNormalizeExpectedMachineLinksRequestRejectsInvalidIdentity(t *testing.T) {
	_, _, err := normalizeExpectedMachineLinksRequest(ExpectedMachineLinksRequest{ExpectedMachines: []ExpectedMachineLinkIdentity{{
		ExpectedMachineID: "expected-1", BMCMACAddress: "not-a-mac",
	}}})
	assert.ErrorContains(t, err, "invalid NICo Expected Machine BMC MAC address")

	_, _, err = normalizeExpectedMachineLinksRequest(ExpectedMachineLinksRequest{ExpectedMachines: []ExpectedMachineLinkIdentity{
		{ExpectedMachineID: "expected-1"}, {ExpectedMachineID: " expected-1 "},
	}})
	assert.ErrorContains(t, err, "duplicate NICo Expected Machine id")
}

func TestStratumSIMForgeOperationsSupportDryRun(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	client := NewRemoteClient(nil, "/tmp/kubeconfig")
	certificate, err := client.CreateClientCertificate(ClientCertificateRequest{})
	assert.NilError(t, err)
	assert.NilError(t, client.SetSiteExplorerBMCProxy(context.Background(), certificate, "stratumsim.stratumsim.svc.cluster.local:10000"))
	assert.NilError(t, client.ClearSiteExplorerError(context.Background(), certificate, "192.168.50.250"))
	assert.NilError(t, client.EnableSiteExplorerEndpointLockdown(context.Background(), certificate, "192.168.50.250"))
	expected, created, err := client.EnsureForgeExpectedMachine(context.Background(), certificate, ForgeExpectedMachineRequest{
		BMCMACAddress: "AA:BB:CC:DD:EE:01", BMCIPAddress: "192.168.50.250",
		BMCUsername: "root", BMCPassword: "0penBmc", ChassisSerialNumber: "STRATUMSIM-DGX-1",
	})
	assert.NilError(t, err)
	assert.Assert(t, created)
	assert.Equal(t, expected.ExpectedMachineID, "dry-run-stratumsim-expected")
	assert.NilError(t, client.ForceDeleteForgeMachine(context.Background(), certificate, "fm100stale"))
	state, found, err := client.GetForgeMachineState(context.Background(), certificate, "fm100active")
	assert.NilError(t, err)
	assert.Assert(t, found)
	assert.Equal(t, state, "Ready")
}

func TestForgeExpectedMachineValuesUseHostPoliciesForStratumSIM(t *testing.T) {
	values := forgeExpectedMachineValues(ForgeExpectedMachineRequest{
		BMCMACAddress: "aa:bb:cc:dd:ee:01", BMCIPAddress: "192.168.50.250",
		BMCUsername: "root", BMCPassword: "0penBmc", ChassisSerialNumber: "STRATUMSIM-DGX-1",
	})
	assert.Equal(t, values["dpu_mode"], noDPUMode)
	hostNICs := values["host_nics"].([]map[protoreflect.Name]any)
	assert.Equal(t, len(hostNICs), 1)
	assert.Equal(t, hostNICs[0]["mac_address"], StratumSIMHostMACAddress)
	assert.Equal(t, hostNICs[0]["primary"], true)
	assert.Equal(t, values["replace_host_nics"], true)
	assert.Equal(t, values["bmc_ip_allocation"], fixedBMCIPAllocation)
	assert.Equal(t, values["bmc_retain_credentials"], true)
	profile, ok := values["host_lifecycle_profile"].(map[protoreflect.Name]any)
	assert.Assert(t, ok)
	assert.Equal(t, profile["disable_lockdown"], false)
}

func TestClearSiteExplorerErrorRejectsInvalidIP(t *testing.T) {
	assert.ErrorContains(t, NewClient("").ClearSiteExplorerError(context.Background(), &ClientCertificate{dryRun: true}, "not-an-ip"), "valid BMC IP address")
}

func TestDiscoverDPUMachinesDryRunValidatesAndRecordsDirectCreation(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	previousRecordFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecordFile
	})
	client := NewRemoteClient(nil, "/remote/kubeconfig")
	certificate, err := client.CreateClientCertificate(ClientCertificateRequest{})
	assert.NilError(t, err)
	results, err := client.DiscoverDPUMachines(context.Background(), certificate, DPUMachineDiscoveryRequest{Machines: []DPUMachineDiscovery{{
		MachineInterfaceID: "D0F13E06-3640-4DFE-B0BA-34F0B86ED31F",
		ProductSerial:      "MT020000010003",
		BoardSerial:        "Unspecified Base Board Serial Number",
		ChassisSerial:      "Unspecified Chassis Board Serial Number",
		FactoryMACAddress:  "02:00:00:01:00:02",
	}}})
	assert.NilError(t, err)
	assert.Equal(t, len(results), 1)
	assert.Equal(t, results[0].MachineInterfaceID, "d0f13e06-3640-4dfe-b0ba-34f0b86ed31f")
	record, err := os.ReadFile(dante_exec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(record), "nico forge discover DPU Machine"))
	assert.Assert(t, strings.Contains(string(record), "create_machine"))
}

type captureGRPCConnection struct {
	method  string
	request any
}

func (c *captureGRPCConnection) Invoke(_ context.Context, method string, args, _ any, _ ...grpc.CallOption) error {
	c.method = method
	c.request = args
	return nil
}

func (c *captureGRPCConnection) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("unexpected stream")
}

func testForgeServiceDescriptor(t *testing.T) protoreflect.ServiceDescriptor {
	t.Helper()
	optional := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
	repeated := descriptorpb.FieldDescriptorProto_LABEL_REPEATED
	stringType := descriptorpb.FieldDescriptorProto_TYPE_STRING
	enumType := descriptorpb.FieldDescriptorProto_TYPE_ENUM
	messageType := descriptorpb.FieldDescriptorProto_TYPE_MESSAGE
	boolType := descriptorpb.FieldDescriptorProto_TYPE_BOOL
	uint32Type := descriptorpb.FieldDescriptorProto_TYPE_UINT32
	file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name:    proto.String("forge_test.proto"),
		Package: proto.String("forge"),
		Syntax:  proto.String("proto3"),
		EnumType: []*descriptorpb.EnumDescriptorProto{{
			Name: proto.String("CredentialType"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("Unspecified"), Number: proto.Int32(0)},
				{Name: proto.String("RootBmcByMacAddress"), Number: proto.Int32(8)},
			},
		}, {
			Name: proto.String("ConfigSetting"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("LOG_FILTER"), Number: proto.Int32(0)},
				{Name: proto.String("CREATE_MACHINES"), Number: proto.Int32(1)},
			},
		}, {
			Name: proto.String("MachineDiscoveryReporter"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("MACHINE_DISCOVERY_REPORTER_UNSPECIFIED"), Number: proto.Int32(0)},
				{Name: proto.String("MACHINE_DISCOVERY_REPORTER_SCOUT"), Number: proto.Int32(1)},
				{Name: proto.String("MACHINE_DISCOVERY_REPORTER_DPU_AGENT"), Number: proto.Int32(2)},
			},
		}, {
			Name: proto.String("CpuArchitecture"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("AARCH64"), Number: proto.Int32(0)},
				{Name: proto.String("X86_64"), Number: proto.Int32(1)},
			},
		}, {
			Name: proto.String("LockdownAction"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("ENABLE"), Number: proto.Int32(0)},
				{Name: proto.String("DISABLE"), Number: proto.Int32(1)},
			},
		}},
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: proto.String("Empty")},
			{Name: proto.String("MachinesByIdsRequest"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("machine_ids"), Number: proto.Int32(1), Label: &repeated, Type: &messageType, TypeName: proto.String(".forge.MachineId")},
				{Name: proto.String("include_history"), Number: proto.Int32(2), Label: &optional, Type: &boolType},
			}},
			{Name: proto.String("Machine"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("id"), Number: proto.Int32(1), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.MachineId")},
				{Name: proto.String("state"), Number: proto.Int32(7), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("MachineList"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("machines"), Number: proto.Int32(1), Label: &repeated, Type: &messageType, TypeName: proto.String(".forge.Machine")},
			}},
			{Name: proto.String("ExpectedMachineRequest"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("id"), Number: proto.Int32(1), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.UUID")},
			}},
			{Name: proto.String("MachineId"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("id"), Number: proto.Int32(1), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("UUID"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("value"), Number: proto.Int32(1), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("LinkedExpectedMachine"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("chassis_serial_number"), Number: proto.Int32(1), Label: &optional, Type: &stringType},
				{Name: proto.String("bmc_mac_address"), Number: proto.Int32(2), Label: &optional, Type: &stringType},
				{Name: proto.String("interface_id"), Number: proto.Int32(3), Label: &optional, Type: &stringType},
				{Name: proto.String("explored_endpoint_address"), Number: proto.Int32(4), Label: &optional, Type: &stringType},
				{Name: proto.String("machine_id"), Number: proto.Int32(5), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.MachineId")},
				{Name: proto.String("expected_machine_id"), Number: proto.Int32(6), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.UUID")},
			}},
			{Name: proto.String("LinkedExpectedMachineList"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("expected_machines"), Number: proto.Int32(1), Label: &repeated, Type: &messageType, TypeName: proto.String(".forge.LinkedExpectedMachine")},
			}},
			{Name: proto.String("MachinesByIdsRequest"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("machine_ids"), Number: proto.Int32(1), Label: &repeated, Type: &messageType, TypeName: proto.String(".forge.MachineId")},
			}},
			{Name: proto.String("Machine"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("id"), Number: proto.Int32(1), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.MachineId")},
				{Name: proto.String("state"), Number: proto.Int32(7), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("MachineList"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("machines"), Number: proto.Int32(1), Label: &repeated, Type: &messageType, TypeName: proto.String(".forge.Machine")},
			}},
			{Name: proto.String("MachineInterfaceId"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("value"), Number: proto.Int32(1), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("DmiData"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("board_name"), Number: proto.Int32(1), Label: &optional, Type: &stringType},
				{Name: proto.String("board_version"), Number: proto.Int32(2), Label: &optional, Type: &stringType},
				{Name: proto.String("product_serial"), Number: proto.Int32(4), Label: &optional, Type: &stringType},
				{Name: proto.String("board_serial"), Number: proto.Int32(5), Label: &optional, Type: &stringType},
				{Name: proto.String("chassis_serial"), Number: proto.Int32(6), Label: &optional, Type: &stringType},
				{Name: proto.String("product_name"), Number: proto.Int32(8), Label: &optional, Type: &stringType},
				{Name: proto.String("sys_vendor"), Number: proto.Int32(9), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("DpuData"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("part_number"), Number: proto.Int32(1), Label: &optional, Type: &stringType},
				{Name: proto.String("part_description"), Number: proto.Int32(2), Label: &optional, Type: &stringType},
				{Name: proto.String("product_version"), Number: proto.Int32(3), Label: &optional, Type: &stringType},
				{Name: proto.String("factory_mac_address"), Number: proto.Int32(4), Label: &optional, Type: &stringType},
				{Name: proto.String("firmware_version"), Number: proto.Int32(5), Label: &optional, Type: &stringType},
				{Name: proto.String("firmware_date"), Number: proto.Int32(6), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("CpuInfo"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("model"), Number: proto.Int32(1), Label: &optional, Type: &stringType},
				{Name: proto.String("vendor"), Number: proto.Int32(2), Label: &optional, Type: &stringType},
				{Name: proto.String("sockets"), Number: proto.Int32(3), Label: &optional, Type: &uint32Type},
				{Name: proto.String("cores"), Number: proto.Int32(4), Label: &optional, Type: &uint32Type},
				{Name: proto.String("threads"), Number: proto.Int32(5), Label: &optional, Type: &uint32Type},
			}},
			{Name: proto.String("MemoryDeviceGroup"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("size_mb"), Number: proto.Int32(1), Label: &optional, Type: &uint32Type},
				{Name: proto.String("mem_type"), Number: proto.Int32(2), Label: &optional, Type: &stringType},
				{Name: proto.String("count"), Number: proto.Int32(3), Label: &optional, Type: &uint32Type},
			}},
			{Name: proto.String("DiscoveryInfo"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("machine_type"), Number: proto.Int32(4), Label: &optional, Type: &stringType},
				{Name: proto.String("dmi_data"), Number: proto.Int32(8), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.DmiData")},
				{Name: proto.String("dpu_info"), Number: proto.Int32(10), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.DpuData")},
				{Name: proto.String("machine_arch"), Number: proto.Int32(14), Label: &optional, Type: &enumType, TypeName: proto.String(".forge.CpuArchitecture")},
				{Name: proto.String("cpu_info"), Number: proto.Int32(16), Label: &repeated, Type: &messageType, TypeName: proto.String(".forge.CpuInfo")},
				{Name: proto.String("memory_device_groups"), Number: proto.Int32(17), Label: &repeated, Type: &messageType, TypeName: proto.String(".forge.MemoryDeviceGroup")},
			}},
			{Name: proto.String("MachineDiscoveryInfo"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("machine_interface_id"), Number: proto.Int32(1), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.MachineInterfaceId")},
				{Name: proto.String("info"), Number: proto.Int32(2), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.DiscoveryInfo")},
				{Name: proto.String("create_machine"), Number: proto.Int32(3), Label: &optional, Type: &boolType},
				{Name: proto.String("discovery_reporter"), Number: proto.Int32(4), Label: &optional, Type: &enumType, TypeName: proto.String(".forge.MachineDiscoveryReporter")},
			}},
			{Name: proto.String("CredentialCreationRequest"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("credential_type"), Number: proto.Int32(1), Label: &optional, Type: &enumType, TypeName: proto.String(".forge.CredentialType")},
				{Name: proto.String("username"), Number: proto.Int32(2), Label: &optional, Type: &stringType},
				{Name: proto.String("password"), Number: proto.Int32(3), Label: &optional, Type: &stringType},
				{Name: proto.String("mac_address"), Number: proto.Int32(5), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("SetDynamicConfigRequest"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("setting"), Number: proto.Int32(1), Label: &optional, Type: &enumType, TypeName: proto.String(".forge.ConfigSetting")},
				{Name: proto.String("value"), Number: proto.Int32(2), Label: &optional, Type: &stringType},
				{Name: proto.String("expiry"), Number: proto.Int32(3), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("BmcEndpointRequest"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("ip_address"), Number: proto.Int32(1), Label: &optional, Type: &stringType},
			}},
			{Name: proto.String("LockdownRequest"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("bmc_endpoint_request"), Number: proto.Int32(1), Label: &optional, Type: &messageType, TypeName: proto.String(".forge.BmcEndpointRequest")},
				{Name: proto.String("action"), Number: proto.Int32(3), Label: &optional, Type: &enumType, TypeName: proto.String(".forge.LockdownAction")},
			}},
		},
		Service: []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("Forge"),
			Method: []*descriptorpb.MethodDescriptorProto{
				{Name: proto.String("GetRouteServers"), InputType: proto.String(".forge.Empty"), OutputType: proto.String(".forge.Empty")},
				{Name: proto.String("CreateCredential"), InputType: proto.String(".forge.CredentialCreationRequest"), OutputType: proto.String(".forge.Empty")},
				{Name: proto.String("SetDynamicConfig"), InputType: proto.String(".forge.SetDynamicConfigRequest"), OutputType: proto.String(".forge.Empty")},
				{Name: proto.String("DiscoverMachine"), InputType: proto.String(".forge.MachineDiscoveryInfo"), OutputType: proto.String(".forge.Empty")},
				{Name: proto.String("GetAllExpectedMachinesLinked"), InputType: proto.String(".forge.Empty"), OutputType: proto.String(".forge.LinkedExpectedMachineList")},
				{Name: proto.String("FindMachinesByIds"), InputType: proto.String(".forge.MachinesByIdsRequest"), OutputType: proto.String(".forge.MachineList")},
				{Name: proto.String("DeleteExpectedMachine"), InputType: proto.String(".forge.ExpectedMachineRequest"), OutputType: proto.String(".forge.Empty")},
				{Name: proto.String("Lockdown"), InputType: proto.String(".forge.LockdownRequest"), OutputType: proto.String(".forge.Empty")},
			},
		}},
	}, nil)
	assert.NilError(t, err)
	return file.Services().ByName("Forge")
}
