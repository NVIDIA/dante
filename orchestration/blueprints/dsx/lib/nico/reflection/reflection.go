// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package reflection

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc"
	reflectionv1alpha "google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

func LoadFiles(ctx context.Context, connection grpc.ClientConnInterface, symbol string) (*protoregistry.Files, error) {
	stream, err := reflectionv1alpha.NewServerReflectionClient(connection).ServerReflectionInfo(ctx)
	if err != nil {
		return nil, err
	}
	defer stream.CloseSend()

	files := make(map[string]*descriptorpb.FileDescriptorProto)
	pending := []reflectionQuery{{symbol: symbol}}
	queriedFiles := make(map[string]struct{})
	for len(pending) > 0 {
		query := pending[0]
		pending = pending[1:]
		request := &reflectionv1alpha.ServerReflectionRequest{}
		if query.symbol != "" {
			request.MessageRequest = &reflectionv1alpha.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: query.symbol}
		} else {
			if _, exists := queriedFiles[query.filename]; exists {
				continue
			}
			queriedFiles[query.filename] = struct{}{}
			request.MessageRequest = &reflectionv1alpha.ServerReflectionRequest_FileByFilename{FileByFilename: query.filename}
		}
		if err := stream.Send(request); err != nil {
			return nil, err
		}
		response, err := stream.Recv()
		if err != nil {
			return nil, err
		}
		if reflectionErr := response.GetErrorResponse(); reflectionErr != nil {
			return nil, fmt.Errorf("server reflection failed with code %d: %s", reflectionErr.ErrorCode, reflectionErr.ErrorMessage)
		}
		fileResponse := response.GetFileDescriptorResponse()
		if fileResponse == nil {
			return nil, errors.New("server reflection returned no file descriptors")
		}
		for _, encoded := range fileResponse.FileDescriptorProto {
			file := &descriptorpb.FileDescriptorProto{}
			if err := proto.Unmarshal(encoded, file); err != nil {
				return nil, errors.New("server reflection returned an invalid file descriptor")
			}
			if file.GetName() == "" {
				return nil, errors.New("server reflection returned an unnamed file descriptor")
			}
			files[file.GetName()] = file
		}
		for _, file := range files {
			for _, dependency := range file.Dependency {
				if _, exists := files[dependency]; !exists {
					pending = append(pending, reflectionQuery{filename: dependency})
				}
			}
		}
	}
	set := &descriptorpb.FileDescriptorSet{File: make([]*descriptorpb.FileDescriptorProto, 0, len(files))}
	for _, file := range files {
		set.File = append(set.File, file)
	}
	registry, err := protodesc.NewFiles(set)
	if err != nil {
		return nil, fmt.Errorf("link reflected protobuf descriptors: %w", err)
	}
	return registry, nil
}

type reflectionQuery struct {
	symbol   string
	filename string
}

func Service(files *protoregistry.Files, name protoreflect.FullName) (protoreflect.ServiceDescriptor, error) {
	descriptor, err := files.FindDescriptorByName(name)
	if err != nil {
		return nil, fmt.Errorf("NICo Forge service is unavailable: %w", err)
	}
	service, ok := descriptor.(protoreflect.ServiceDescriptor)
	if !ok {
		return nil, errors.New("reflected NICo Forge symbol is not a service")
	}
	return service, nil
}

// Forge resolves the API descriptor exposed by the connected NICo Core.
func Forge(ctx context.Context, conn grpc.ClientConnInterface) (protoreflect.ServiceDescriptor, error) {
	files, err := LoadFiles(ctx, conn, "forge.Forge")
	if err != nil {
		return nil, err
	}
	return Service(files, "forge.Forge")
}
