// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"gotest.tools/v3/assert"
)

func TestBootInterfaceUsesOnlyUnambiguousInterfaceUUID(t *testing.T) {
	field := func(name string, number int32, kind descriptorpb.FieldDescriptorProto_Type, typeName string, repeated bool) *descriptorpb.FieldDescriptorProto {
		label := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
		if repeated {
			label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED
		}
		f := &descriptorpb.FieldDescriptorProto{Name: proto.String(name), Number: proto.Int32(number), Type: &kind, Label: &label}
		if typeName != "" {
			f.TypeName = proto.String(typeName)
		}
		return f
	}
	desc, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name: proto.String("boot_interfaces.proto"), Package: proto.String("boot"), Syntax: proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: proto.String("ID"), Field: []*descriptorpb.FieldDescriptorProto{field("value", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, "", false)}},
			{Name: proto.String("Interface"), Field: []*descriptorpb.FieldDescriptorProto{
				field("id", 1, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE, ".boot.ID", false),
				field("mac_address", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING, "", false),
			}},
			{Name: proto.String("Interfaces"), Field: []*descriptorpb.FieldDescriptorProto{field("interfaces", 1, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE, ".boot.Interface", true)}},
		},
	}, nil)
	assert.NilError(t, err)
	const id = "b3a99ce2-a472-488c-be71-26b44930f3ee"
	const valid = `{"id":{"value":"` + id + `"},"macAddress":"02:00:00:02:00:03"}`
	for _, test := range []struct{ name, payload, wantError string }{
		{"unique", `{"interfaces":[` + valid + `]}`, ""},
		{"unseen", `{"interfaces":[]}`, "DHCP has not created an interface"},
		{"other_mac", `{"interfaces":[{"id":{"value":"` + id + `"},"macAddress":"02:00:00:03:00:03"}]}`, "DHCP has not created an interface"},
		{"ambiguous", `{"interfaces":[` + valid + `,` + valid + `]}`, "multiple interfaces match"},
		{"endpoint_ip", `{"interfaces":[{"id":{"value":"192.168.50.6"},"macAddress":"02:00:00:02:00:03"}]}`, "invalid interface UUID"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := dynamicpb.NewMessage(desc.Messages().ByName("Interfaces"))
			assert.NilError(t, protojson.Unmarshal([]byte(test.payload), response))
			got, err := machineBootInterfaceID(response, "02:00:00:02:00:03")
			if test.wantError != "" {
				assert.ErrorContains(t, err, test.wantError)
				assert.Equal(t, got, "")
			} else {
				assert.NilError(t, err)
				assert.Equal(t, got, id)
			}
		})
	}
}
