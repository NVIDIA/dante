// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

const bmcFixtureMAC = "02:00:00:01:00:01"
const bmcFixtureAddress = "192.168.50.201"

func TestEnsureBMCCredentialsPreservesRotatedCredentialsAndFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		statuses                      []bool
		statusErrorAt                 int
		verifyError                   bool
		interfaceJSON                 string
		wantWrites, wantVerifications int
		wantError                     bool
	}{
		{name: "existing credential is preserved", statuses: []bool{true}},
		{name: "verified initial credential is supplied", statuses: []bool{false, false}, wantWrites: 1, wantVerifications: 1},
		{name: "concurrent readable credential is preserved", statuses: []bool{false, true}, wantVerifications: 1},
		{name: "unavailable credential backend cannot trigger authentication", statusErrorAt: 1, wantError: true},
		{name: "backend error after verification cannot trigger write", statuses: []bool{false}, statusErrorAt: 2, wantVerifications: 1, wantError: true},
		{name: "invalid configured password never overwrites", statuses: []bool{false, false}, verifyError: true, wantVerifications: 1, wantError: true},
		{name: "credential rotated by Site Explorer during verification is preserved", statuses: []bool{false, true}, verifyError: true, wantVerifications: 1},
		{name: "backend error after failed verification is reported", statuses: []bool{false}, statusErrorAt: 2, verifyError: true, wantVerifications: 1, wantError: true},
		{name: "absent interface fails", interfaceJSON: `{"interfaces":[]}`, wantError: true},
		{name: "ambiguous interface fails", interfaceJSON: `{"interfaces":[{"mac_address":"02:00:00:01:00:01","address":["192.168.50.201"]},{"mac_address":"02:00:00:01:00:01","address":["192.168.50.202"]}]}`, wantError: true},
		{name: "multiple addresses fail", interfaceJSON: `{"interfaces":[{"mac_address":"02:00:00:01:00:01","address":["192.168.50.201","192.168.50.202"]}]}`, wantError: true},
		{name: "non-BMC loopback address fails", interfaceJSON: `{"interfaces":[{"mac_address":"02:00:00:01:00:01","address":["127.0.0.1"]}]}`, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func(wait time.Duration) { bmcCredentialRotationWait = wait }(bmcCredentialRotationWait)
			bmcCredentialRotationWait = 0
			service := bmcCredentialService(t)
			connection := &bmcCredentialConnection{t: t, statuses: tc.statuses, statusErrorAt: tc.statusErrorAt, interfaceJSON: tc.interfaceJSON}
			verifications := 0
			credential := BMCRootCredential{MACAddress: bmcFixtureMAC, Username: "root", Password: "configured-secret-never-print"}
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			err := ensureBMCRootCredentials(ctx, connection, service, []BMCRootCredential{credential}, func(_ context.Context, address string, actual BMCRootCredential) error {
				verifications++
				if address != bmcFixtureAddress || actual != credential {
					t.Fatal("authentication did not use exact inventoried endpoint and configured credential")
				}
				if tc.verifyError {
					return errors.New("configured-secret-never-print")
				}
				return nil
			})
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v, wanted error=%v", err, tc.wantError)
			}
			if err != nil && strings.Contains(err.Error(), credential.Password) {
				t.Fatal("error disclosed credential")
			}
			if connection.writes != tc.wantWrites || verifications != tc.wantVerifications {
				t.Fatalf("writes=%d verification=%d, wanted %d/%d", connection.writes, verifications, tc.wantWrites, tc.wantVerifications)
			}
		})
	}
}

func TestEnsureBMCCredentialsDryRunUsesNoConnectionAndDoesNotRecordSecret(t *testing.T) {
	previousMode, previousFile := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = previousMode, previousFile })
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	err := NewRemoteClient(nil, "").EnsureBMCRootCredentials(context.Background(), &ClientCertificate{dryRun: true}, ForgeAdminRequest{Credentials: []BMCRootCredential{{MACAddress: bmcFixtureMAC, Username: "root", Password: "dry-run-secret-must-not-appear"}}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(danteexec.DefaultRecordFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "without replacing existing") || strings.Contains(string(data), "dry-run-secret-must-not-appear") {
		t.Fatal("invalid dry-run action")
	}
}

func TestEnsureBMCCredentialsWaitsForInitialDHCPInventory(t *testing.T) {
	connection := &bmcCredentialConnection{t: t, statuses: []bool{true}, pendingInterfaces: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := ensureBMCRootCredentials(ctx, connection, bmcCredentialService(t), []BMCRootCredential{{MACAddress: bmcFixtureMAC}}, func(context.Context, string, BMCRootCredential) error {
		t.Fatal("existing credential was unnecessarily authenticated")
		return nil
	})
	if err != nil || connection.writes != 0 || connection.interfaceCalls != 2 {
		t.Fatalf("initial inventory recovery failed: error=%v writes=%d inventory_calls=%d", err, connection.writes, connection.interfaceCalls)
	}
}

func TestWaitForBMCService(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statuses  []int
		wantError bool
	}{
		{name: "ready", statuses: []int{200}},
		{name: "authentication required", statuses: []int{401}},
		{name: "authorization required", statuses: []int{403}},
		{name: "proxy before backend", statuses: []int{503, 502, 504, 200}},
		{name: "connection closed during startup", statuses: []int{0, 200}},
		{name: "unexpected endpoint", statuses: []int{404}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/redfish/v1" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Auth-Token") != "" || r.ContentLength > 0 {
					t.Error("readiness must be an unauthenticated service-root GET")
				}
				if calls >= len(tc.statuses) {
					t.Error("unexpected extra readiness request")
					w.WriteHeader(500)
					return
				}
				code := tc.statuses[calls]
				calls++
				if code == 0 {
					panic(http.ErrAbortHandler)
				}
				w.WriteHeader(code)
			}))
			defer server.Close()
			err := waitForBMCService(context.Background(), server.Client(), server.URL)
			if (err != nil) != tc.wantError || calls != len(tc.statuses) {
				t.Fatalf("error=%v calls=%d; wanted error=%v calls=%d", err, calls, tc.wantError, len(tc.statuses))
			}
		})
	}
}

func TestWaitForBMCServiceHonorsCallerDeadline(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := waitForBMCService(ctx, server.Client(), server.URL); err == nil || time.Since(start) > time.Second {
		t.Fatalf("readiness did not honor the caller deadline: %v", err)
	}
}

func TestVerifyBMCSessionRoundTripAndCleanup(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		postStatus, getStatus, deleteStatus int
		location                            string
		missingToken                        bool
		wantError                           bool
		wantGets, wantDeletes               int
	}{
		{name: "complete round trip", postStatus: 201, getStatus: 200, deleteStatus: 204, wantGets: 1, wantDeletes: 1},
		{name: "bad password", postStatus: 401, wantError: true},
		{name: "session validation failed still cleans up", postStatus: 201, getStatus: 401, deleteStatus: 204, wantGets: 1, wantDeletes: 1, wantError: true},
		{name: "cleanup failure prevents write", postStatus: 201, getStatus: 200, deleteStatus: 500, wantGets: 1, wantDeletes: 1, wantError: true},
		{name: "missing token", postStatus: 201, missingToken: true, wantError: true},
		{name: "foreign session URL refused", postStatus: 201, location: "https://example.invalid/redfish/v1/SessionService/Sessions/owned", wantError: true},
		{name: "relative session URL escape refused", postStatus: 201, location: "//example.invalid/redfish/v1/SessionService/Sessions/owned", wantError: true},
		{name: "encoded path refused", postStatus: 201, location: "/redfish/v1/SessionService/Sessions/%2e%2e", wantError: true},
		{name: "literal parent path refused", postStatus: 201, location: "/redfish/v1/SessionService/Sessions/..", wantError: true},
		{name: "literal current path refused", postStatus: 201, location: "/redfish/v1/SessionService/Sessions/.", wantError: true},
		{name: "NUL path refused", postStatus: 201, location: "/redfish/v1/SessionService/Sessions/%00", wantError: true},
		{name: "redirect response is not followed", postStatus: 302, location: "https://example.invalid/", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gets, deletes := 0, 0
			const token = "test-session-token-sensitive"
			const session = "/redfish/v1/SessionService/Sessions/owned"
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					if r.URL.Path != "/redfish/v1/SessionService/Sessions" {
						t.Error("unexpected session collection")
					}
					var payload map[string]string
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["UserName"] != "root" || payload["Password"] != "secret-only-in-body" {
						t.Error("incorrect credential body")
					}
					if r.Header.Get("Authorization") != "" {
						t.Error("unexpected basic authorization")
					}
					location := tc.location
					if location == "" {
						location = session
					}
					w.Header().Set("Location", location)
					if !tc.missingToken {
						w.Header().Set("X-Auth-Token", token)
					}
					w.WriteHeader(tc.postStatus)
					return
				}
				if r.URL.Path != session || r.Header.Get("X-Auth-Token") != token {
					t.Error("wrong session or missing token")
				}
				switch r.Method {
				case http.MethodGet:
					gets++
					w.WriteHeader(tc.getStatus)
				case http.MethodDelete:
					deletes++
					w.WriteHeader(tc.deleteStatus)
				default:
					t.Error("unexpected session operation")
				}
			}))
			defer server.Close()
			client := server.Client()
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			err := verifyBMCSession(context.Background(), client, server.URL, BMCRootCredential{Username: "root", Password: "secret-only-in-body"})
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v wanted error=%v", err, tc.wantError)
			}
			if err != nil && (strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "secret-only-in-body")) {
				t.Fatal("error disclosed secret")
			}
			if gets != tc.wantGets || deletes != tc.wantDeletes {
				t.Fatalf("GET/DELETE=%d/%d wanted %d/%d", gets, deletes, tc.wantGets, tc.wantDeletes)
			}
		})
	}
}

type bmcCredentialConnection struct {
	wantDeadline                       time.Time
	t                                  *testing.T
	statuses                           []bool
	statusErrorAt, statusCalls, writes int
	interfaceJSON                      string
	pendingInterfaces, interfaceCalls  int
}

func (c *bmcCredentialConnection) Invoke(ctx context.Context, method string, args, response any, _ ...grpc.CallOption) error {
	if !c.wantDeadline.IsZero() {
		deadline, ok := ctx.Deadline()
		if !ok || !deadline.Equal(c.wantDeadline) {
			c.t.Fatal("BMC inventory did not preserve the configured discovery deadline")
		}
	}
	switch method {
	case "/forge.Forge/FindInterfaces":
		c.interfaceCalls++
		if c.interfaceCalls <= c.pendingInterfaces {
			return nil
		}
		data := c.interfaceJSON
		if data == "" {
			data = `{"interfaces":[{"mac_address":"02:00:00:01:00:01","address":["192.168.50.201"]}]}`
		}
		return protojson.Unmarshal([]byte(data), response.(proto.Message))
	case "/forge.Forge/BmcCredentialStatus":
		request := args.(proto.Message).ProtoReflect()
		if dynamicOptionalString(request, "mac_address") != bmcFixtureMAC || dynamicOptionalString(request, "ip_address") != bmcFixtureAddress {
			c.t.Fatal("status request did not match inventoried BMC")
		}
		c.statusCalls++
		if c.statusCalls == c.statusErrorAt {
			return status.Error(codes.Unavailable, "backend-sensitive-detail")
		}
		if c.statusCalls > len(c.statuses) {
			c.t.Fatal("unexpected status request")
		}
		if c.statuses[c.statusCalls-1] {
			return protojson.Unmarshal([]byte(`{"have_credentials":true}`), response.(proto.Message))
		}
		return nil
	case "/forge.Forge/CreateCredential":
		c.writes++
		request := args.(proto.Message).ProtoReflect()
		if dynamicOptionalString(request, "mac_address") != bmcFixtureMAC || dynamicOptionalString(request, "username") != "root" || dynamicOptionalString(request, "password") != "configured-secret-never-print" {
			c.t.Fatal("unexpected credential write")
		}
		return nil
	default:
		c.t.Fatalf("unexpected RPC %s", method)
		return errors.New("unexpected RPC")
	}
}
func (c *bmcCredentialConnection) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("unexpected stream")
}

func bmcCredentialService(t *testing.T) protoreflect.ServiceDescriptor {
	t.Helper()
	file := protodesc.ToFileDescriptorProto(testForgeServiceDescriptor(t).ParentFile())
	str, boolType, msg := descriptorpb.FieldDescriptorProto_TYPE_STRING, descriptorpb.FieldDescriptorProto_TYPE_BOOL, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE
	optional, repeated := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL, descriptorpb.FieldDescriptorProto_LABEL_REPEATED
	for _, message := range file.MessageType {
		if message.GetName() == "BmcEndpointRequest" {
			message.Field = append(message.Field, &descriptorpb.FieldDescriptorProto{Name: proto.String("mac_address"), Number: proto.Int32(2), Label: &optional, Type: &str})
		}
	}
	file.MessageType = append(file.MessageType,
		&descriptorpb.DescriptorProto{Name: proto.String("MachineInterface"), Field: []*descriptorpb.FieldDescriptorProto{{Name: proto.String("mac_address"), Number: proto.Int32(8), Label: &optional, Type: &str}, {Name: proto.String("address"), Number: proto.Int32(9), Label: &repeated, Type: &str}}},
		&descriptorpb.DescriptorProto{Name: proto.String("InterfaceList"), Field: []*descriptorpb.FieldDescriptorProto{{Name: proto.String("interfaces"), Number: proto.Int32(1), Label: &repeated, Type: &msg, TypeName: proto.String(".forge.MachineInterface")}}},
		&descriptorpb.DescriptorProto{Name: proto.String("BmcCredentialStatusResponse"), Field: []*descriptorpb.FieldDescriptorProto{{Name: proto.String("have_credentials"), Number: proto.Int32(1), Label: &optional, Type: &boolType}}})
	file.Service[0].Method = append(file.Service[0].Method, &descriptorpb.MethodDescriptorProto{Name: proto.String("FindInterfaces"), InputType: proto.String(".forge.Empty"), OutputType: proto.String(".forge.InterfaceList")}, &descriptorpb.MethodDescriptorProto{Name: proto.String("BmcCredentialStatus"), InputType: proto.String(".forge.BmcEndpointRequest"), OutputType: proto.String(".forge.BmcCredentialStatusResponse")})
	descriptor, err := protodesc.NewFile(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	return descriptor.Services().ByName("Forge")
}

func TestBMCInventoryHonorsLongDiscoveryDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	deadline, _ := ctx.Deadline()
	connection := &bmcCredentialConnection{t: t, wantDeadline: deadline}
	addresses, err := waitForBMCInterfaces(ctx, connection, bmcCredentialService(t), []BMCRootCredential{{MACAddress: bmcFixtureMAC}})
	if err != nil || len(addresses) != 1 || addresses[0] != bmcFixtureAddress {
		t.Fatalf("inventory lookup failed: addresses=%v error=%v", addresses, err)
	}
}
