// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"gotest.tools/v3/assert"
)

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
				{Name: proto.String("Lockdown"), InputType: proto.String(".forge.LockdownRequest"), OutputType: proto.String(".forge.Empty")},
			},
		}},
	}, nil)
	assert.NilError(t, err)
	return file.Services().ByName("Forge")
}
