// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"gotest.tools/v3/assert"
)

type factoryCredentialConnection struct {
	captureGRPCConnection
	requests []protoreflect.Message
	failure  error
}

func (c *factoryCredentialConnection) Invoke(_ context.Context, method string, request, _ any, _ ...grpc.CallOption) error {
	c.method = method
	c.requests = append(c.requests, proto.Clone(request.(proto.Message)).ProtoReflect())
	return c.failure
}

func factoryCredentialService(t *testing.T) protoreflect.ServiceDescriptor {
	t.Helper()
	file := protodesc.ToFileDescriptorProto(testForgeServiceDescriptor(t).ParentFile())
	for _, enum := range file.EnumType {
		if enum.GetName() == "CredentialType" {
			enum.Value = append(enum.Value,
				&descriptorpb.EnumValueDescriptorProto{Name: proto.String("HostBMCFactoryDefault"), Number: proto.Int32(5)},
				&descriptorpb.EnumValueDescriptorProto{Name: proto.String("DpuBMCFactoryDefault"), Number: proto.Int32(6)})
		}
	}
	for _, message := range file.MessageType {
		if message.GetName() == "CredentialCreationRequest" {
			message.Field = append(message.Field, &descriptorpb.FieldDescriptorProto{
				Name: proto.String("vendor"), Number: proto.Int32(4),
				Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			})
		}
	}
	descriptor, err := protodesc.NewFile(file, nil)
	assert.NilError(t, err)
	return descriptor.Services().ByName("Forge")
}

func factoryCredentialFixture() BMCFactoryCredentialsRequest {
	return BMCFactoryCredentialsRequest{
		HostVendor: "dell", HostUsername: "root", HostPassword: "host-factory-fixture",
		DPUUsername: "root", DPUPassword: "dpu-factory-fixture",
	}
}

// The enum values and absence of a MAC distinguish initial factory defaults
// from RootBmcByMacAddress (8), which tells Core rotation already happened.
func TestFactoryCredentialsLeavePerBMCRotationToCore(t *testing.T) {
	connection := &factoryCredentialConnection{}
	err := reconcileBMCFactoryCredentials(context.Background(), connection, factoryCredentialService(t), factoryCredentialFixture())
	assert.NilError(t, err)
	assert.Equal(t, len(connection.requests), 2)
	assert.Equal(t, connection.method, "/forge.Forge/CreateCredential")
	for i, message := range connection.requests {
		fields := message.Descriptor().Fields()
		assert.Equal(t, message.Get(fields.ByName("credential_type")).Enum(), protoreflect.EnumNumber(5+i))
		assert.Equal(t, message.Get(fields.ByName("mac_address")).String(), "")
	}
	host, dpu := connection.requests[0], connection.requests[1]
	assert.Equal(t, host.Get(host.Descriptor().Fields().ByName("vendor")).String(), "dell")
	assert.Equal(t, dpu.Get(dpu.Descriptor().Fields().ByName("vendor")).String(), "")
}

func TestFactoryCredentialFailureStopsWithoutReplayOrSecretDisclosure(t *testing.T) {
	req := factoryCredentialFixture()
	connection := &factoryCredentialConnection{failure: status.Error(codes.Unavailable, req.HostPassword)}
	err := reconcileBMCFactoryCredentials(context.Background(), connection, factoryCredentialService(t), req)
	assert.ErrorContains(t, err, "Forge RPC returned")
	assert.Equal(t, len(connection.requests), 1)
	assert.Assert(t, !strings.Contains(err.Error(), req.HostPassword))
}

func TestFactoryCredentialsDryRunNeedsNoConnectionAndRecordsNoSecrets(t *testing.T) {
	mode, record := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = mode, record })
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	req := factoryCredentialFixture()
	err := NewRemoteClient(nil, "").ReconcileBMCFactoryCredentials(context.Background(), &ClientCertificate{dryRun: true}, req)
	assert.NilError(t, err)
	contents, err := os.ReadFile(danteexec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(contents), "Core-owned password rotation"))
	assert.Assert(t, !strings.Contains(string(contents), req.HostPassword))
	assert.Assert(t, !strings.Contains(string(contents), req.DPUPassword))
	req.HostPassword = ""
	assert.ErrorContains(t, NewRemoteClient(nil, "").ReconcileBMCFactoryCredentials(context.Background(), &ClientCertificate{dryRun: true}, req), "required")
}
