// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"
)

const ForgeServiceName = forgeServiceName

const ForgeAdminReadMethod = forgeAdminReadMethod

const ForgeFindMachinesByIDsMethod = forgeFindMachinesByIDsMethod

func ValidMACAddress(value string) bool { return macAddressPattern.MatchString(value) }

func NormalizeForgeAdminRequest(req ForgeAdminRequest) (ForgeAdminRequest, error) {
	return normalizeForgeAdminRequest(req)
}

func (c Client) ResolveServiceClusterIP(namespace, service string) (string, error) {
	return c.resolveServiceClusterIP(namespace, service)
}

func LoadReflectionFiles(ctx context.Context, connection grpc.ClientConnInterface, symbol string) (*protoregistry.Files, error) {
	return loadReflectionFiles(ctx, connection, symbol)
}

func ReflectedService(files *protoregistry.Files, name protoreflect.FullName) (protoreflect.ServiceDescriptor, error) {
	return reflectedService(files, name)
}

func InvokeDynamicUnary(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, methodName protoreflect.Name, values map[protoreflect.Name]any) error {
	return invokeDynamicUnary(ctx, connection, service, methodName, values)
}

func InvokeDynamicUnaryResponse(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, methodName protoreflect.Name, values map[protoreflect.Name]any) (*dynamicpb.Message, error) {
	return invokeDynamicUnaryResponse(ctx, connection, service, methodName, values)
}

func SetDynamicMessageFields(message *dynamicpb.Message, values map[protoreflect.Name]any) error {
	return setDynamicMessageFields(message, values)
}

func ForgeMachineStateFromDynamic(message *dynamicpb.Message, machineID string) (string, bool, error) {
	return forgeMachineStateFromDynamic(message, machineID)
}

func DynamicOptionalString(message protoreflect.Message, name protoreflect.Name) string {
	return dynamicOptionalString(message, name)
}

func ShellQuote(value string) string { return shellQuote(value) }

func CanonicalOpenAPIPath(value string) string { return canonicalOpenAPIPath(value) }

func DryRunMachineFlowOperation(name, method, path, resourceType, resourceID string) LifecycleOperationResult {
	return dryRunMachineFlowOperation(name, method, path, resourceType, resourceID)
}

const DryRunOpenAPIContract = dryRunOpenAPIContract

func ValidKubernetesName(value string) bool { return kubernetesNamePattern.MatchString(value) }

func (c Client) RemoteScript(script string, env map[string]string) (string, error) {
	return c.remoteScript(script, env)
}

func (c Client) RemoteScriptCapture(script string, env map[string]string) (string, error) {
	return c.remoteScriptCapture(script, env)
}

func (c Client) WithRemoteKubeconfig(script string) string { return c.withRemoteKubeconfig(script) }

func RemoteMarker(output, key string) string { return remoteMarker(output, key) }

// ReflectForgeService loads the selected endpoint's schema without issuing an
// administrative operation. Scout callers retain their own machine credentials.
func ReflectForgeService(ctx context.Context, connection grpc.ClientConnInterface) (protoreflect.ServiceDescriptor, error) {
	files, err := loadReflectionFiles(ctx, connection, "forge.Forge")
	if err != nil {
		return nil, err
	}
	return reflectedService(files, "forge.Forge")
}
