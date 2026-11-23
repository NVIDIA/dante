// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

type initialPXEConnection struct {
	grpc.ClientConnInterface
	state      string
	powers     int
	powerError error
}

func (c *initialPXEConnection) Invoke(_ context.Context, method string, request, response any, _ ...grpc.CallOption) error {
	if method == "/forge.Forge/FindMachinesByIds" {
		if c.state == "" {
			return nil
		}
		return setDynamicMessageFields(response.(*dynamicpb.Message), map[protoreflect.Name]any{
			"machines": []map[protoreflect.Name]any{{"id": map[protoreflect.Name]any{"id": "core-host-1"}, "state": c.state}},
		})
	}
	if method != "/forge.Forge/AdminPowerControl" {
		return errors.New("unexpected mutation")
	}
	c.powers++
	m := request.(*dynamicpb.Message)
	if m.Get(m.Descriptor().Fields().ByName("machine_id")).String() != "core-host-1" || m.Get(m.Descriptor().Fields().ByName("action")).Enum() != 4 {
		return errors.New("incorrect power target or action")
	}
	return c.powerError
}

func TestInitialPXERetryUsesCoreStateGuardAndNeverRetriesMutation(t *testing.T) {
	file := protodesc.ToFileDescriptorProto(testForgeServiceDescriptor(t).ParentFile())
	optional, stringType, enumType := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL, descriptorpb.FieldDescriptorProto_TYPE_STRING, descriptorpb.FieldDescriptorProto_TYPE_ENUM
	file.MessageType = append(file.MessageType, &descriptorpb.DescriptorProto{
		Name: proto.String("AdminPowerControlRequest"),
		EnumType: []*descriptorpb.EnumDescriptorProto{{Name: proto.String("SystemPowerControl"), Value: []*descriptorpb.EnumValueDescriptorProto{
			{Name: proto.String("On"), Number: proto.Int32(0)}, {Name: proto.String("ForceRestart"), Number: proto.Int32(4)},
		}}},
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("machine_id"), Number: proto.Int32(2), Label: &optional, Type: &stringType},
			{Name: proto.String("action"), Number: proto.Int32(3), Label: &optional, Type: &enumType, TypeName: proto.String(".forge.AdminPowerControlRequest.SystemPowerControl")},
		},
	})
	file.Service[0].Method = append(file.Service[0].Method, &descriptorpb.MethodDescriptorProto{
		Name: proto.String("AdminPowerControl"), InputType: proto.String(".forge.AdminPowerControlRequest"), OutputType: proto.String(".forge.Empty"),
	})
	descriptor, err := protodesc.NewFile(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		state  string
		fail   bool
		powers int
	}{
		{"HostInitializing/WaitingForDiscovery", false, 1},
		{"HostInitializing/WaitingForDiscovery", true, 1},
		{"Ready", false, 0}, {"HostInitializing/Discovering", false, 0}, {"", false, 0},
	} {
		t.Run(scenario.state+string(rune('0'+scenario.powers)), func(t *testing.T) {
			connection := &initialPXEConnection{state: scenario.state}
			if scenario.fail {
				connection.powerError = errors.New("response lost")
			}
			certificate := &ClientCertificate{privateKeyPEM: []byte("test")}
			client, err := NewClient("").WithAdminConnection(certificate, ForgeAdminRequest{}, connection, descriptor.Services().ByName("Forge"))
			if err != nil {
				t.Fatal(err)
			}
			retried, err := client.RetryInitialHostPXE(context.Background(), certificate, "core-host-1")
			if (err != nil) != scenario.fail || connection.powers != scenario.powers || retried != (scenario.powers == 1 && !scenario.fail) {
				t.Fatalf("retried=%v calls=%d err=%v", retried, connection.powers, err)
			}
		})
	}
}
