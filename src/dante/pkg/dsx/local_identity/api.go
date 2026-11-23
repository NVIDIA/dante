// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

//go:embed bao.sh
var baoScript string

var errNotFound = errors.New("not found")

// secretStore is the subset of the OpenBao API the seed uses.
type secretStore interface {
	EnsureNamespace(ctx context.Context, namespace string) error
	EnsureMount(ctx context.Context, path, kind string, options map[string]string) error
	EnsureTransitKey(ctx context.Context, key TransitKey) error
	TransitPublicKey(ctx context.Context, name string) (string, error)
	PutPolicy(ctx context.Context, name, rules string) error
	KVGet(ctx context.Context, version int, mount, path string) (map[string]any, error)
	KVPut(ctx context.Context, version int, mount, path string, data map[string]string) error
	EnsureAuth(ctx context.Context, mount, kind string) error
	Write(ctx context.Context, path string, body map[string]any) (map[string]any, error)
	Read(ctx context.Context, path string) (map[string]any, error)
	Delete(ctx context.Context, path string) error
}

// openBao runs the bao CLI in the OpenBao container on the target, through
// bao.sh. The root token stays on the target, and request bodies reach bao
// on stdin. Namespace scopes every call except namespace management.
type openBao struct {
	remote    remote
	dataDir   string
	address   string
	namespace string
}

func newOpenBao(r remote, dataDir, address string) *openBao {
	return &openBao{remote: r, dataDir: dataDir, address: address}
}

// do runs "bao read" for GET and "bao write" otherwise, on an API path
// without the /v1/ prefix. "No value found", and OpenBao's 400 for a PKI
// mount without an issuer, return errNotFound. Errors name the operation and
// path and bao's last output line, which never holds a request body.
func (o *openBao) do(ctx context.Context, namespace, method, path string, body any, out any) error {
	args := []string{"read", "-format=json", path}
	env := map[string]string{"IDENTITY_DIR": o.dataDir, "BAO_ADDRESS": o.address, "BAO_NAMESPACE": namespace}
	switch method {
	case http.MethodGet:
	case http.MethodDelete:
		args = []string{"delete", path}
	default:
		args = []string{"write", "-format=json", "-force", path}
		if body != nil {
			data, err := json.Marshal(body)
			if err != nil {
				return err
			}
			args, env["BAO_INPUT"] = []string{"write", "-format=json", path, "-"}, string(data)
		}
	}
	env["BAO_ARGS"] = strings.Join(args, "\n")
	output, err := o.remote.Capture(ctx, baoScript, env)
	if err != nil {
		if bytes.Contains(output, []byte("No value found at")) || bytes.Contains(output, []byte("no default issuer currently configured")) {
			return errNotFound
		}
		return fmt.Errorf("bao %s %s: %s", args[0], path, lastLine(output))
	}
	if out != nil {
		if start := bytes.IndexByte(output, '{'); start >= 0 {
			if err := json.Unmarshal(output[start:], out); err != nil {
				return fmt.Errorf("bao %s %s: decode the response: %w", args[0], path, err)
			}
		}
	}
	return nil
}

func lastLine(output []byte) string {
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	line := strings.TrimSpace(lines[len(lines)-1])
	if len(line) > 200 {
		line = line[:200]
	}
	if line == "" {
		return "failed with no output"
	}
	return line
}

func (o *openBao) scoped(ctx context.Context, method, path string, body any, out any) error {
	return o.do(ctx, o.namespace, method, path, body, out)
}

func (o *openBao) EnsureNamespace(ctx context.Context, namespace string) error {
	if namespace == "" {
		return nil
	}
	if err := o.do(ctx, "", http.MethodGet, "sys/namespaces/"+namespace, nil, nil); err != nil {
		if !errors.Is(err, errNotFound) {
			return err
		}
		if err := o.do(ctx, "", http.MethodPost, "sys/namespaces/"+namespace, nil, nil); err != nil {
			return err
		}
	}
	o.namespace = namespace
	return nil
}

// listed returns the entry of a sys/mounts or sys/auth listing for name, or
// nil when the listing does not hold it.
func (o *openBao) listed(ctx context.Context, listing, name string) (map[string]any, error) {
	var response struct {
		Data map[string]map[string]any `json:"data"`
	}
	if err := o.scoped(ctx, http.MethodGet, listing, nil, &response); err != nil {
		return nil, err
	}
	return response.Data[name+"/"], nil
}

// EnsureMount enables a secrets engine at a path unless it is there. An
// existing mount of another type or KV version fails: writes would go to the
// wrong paths.
func (o *openBao) EnsureMount(ctx context.Context, mount, kind string, want map[string]string) error {
	existing, err := o.listed(ctx, "sys/mounts", mount)
	if err != nil {
		return err
	}
	if existing != nil {
		options, _ := existing["options"].(map[string]any)
		version, _ := options["version"].(string)
		if existing["type"] != kind || (kind == "kv" && version != want["version"]) {
			return fmt.Errorf("mount %s is %v version %q, not %s version %q", mount, existing["type"], version, kind, want["version"])
		}
		return nil
	}
	body := map[string]any{"type": kind}
	if len(want) > 0 {
		body["options"] = want
	}
	return o.scoped(ctx, http.MethodPost, "sys/mounts/"+mount, body, nil)
}

// EnsureAuth enables an auth method at a path unless one is there.
func (o *openBao) EnsureAuth(ctx context.Context, mount, kind string) error {
	if existing, err := o.listed(ctx, "sys/auth", mount); existing != nil || err != nil {
		if err == nil && existing["type"] != kind {
			return fmt.Errorf("auth mount %s is %v, not %s", mount, existing["type"], kind)
		}
		return err
	}
	return o.scoped(ctx, http.MethodPost, "sys/auth/"+mount, map[string]any{"type": kind}, nil)
}

func (o *openBao) EnsureTransitKey(ctx context.Context, key TransitKey) error {
	if err := o.scoped(ctx, http.MethodGet, "transit/keys/"+key.Name, nil, nil); !errors.Is(err, errNotFound) {
		return err
	}
	return o.scoped(ctx, http.MethodPost, "transit/keys/"+key.Name, map[string]any{"type": key.Type, "exportable": key.Exportable != nil && *key.Exportable}, nil)
}

// TransitPublicKey returns the PEM public key of the key's latest version.
func (o *openBao) TransitPublicKey(ctx context.Context, name string) (string, error) {
	var response struct {
		Data struct {
			LatestVersion int                       `json:"latest_version"`
			Keys          map[string]map[string]any `json:"keys"`
		} `json:"data"`
	}
	if err := o.scoped(ctx, http.MethodGet, "transit/keys/"+name, nil, &response); err != nil {
		return "", err
	}
	public, _ := response.Data.Keys[fmt.Sprint(response.Data.LatestVersion)]["public_key"].(string)
	if public == "" {
		return "", fmt.Errorf("transit key %s has no public key", name)
	}
	return public, nil
}

func (o *openBao) PutPolicy(ctx context.Context, name, rules string) error {
	return o.scoped(ctx, http.MethodPut, "sys/policies/acl/"+name, map[string]string{"policy": rules}, nil)
}

func kvPath(version int, mount, path string) string {
	if version == 1 {
		return mount + "/" + path
	}
	return mount + "/data/" + path
}

// KVGet returns one KV entry's fields. A missing entry is errNotFound.
func (o *openBao) KVGet(ctx context.Context, version int, mount, path string) (map[string]any, error) {
	data, err := o.Read(ctx, kvPath(version, mount, path))
	if err != nil || version == 1 {
		return data, err
	}
	inner, ok := data["data"].(map[string]any)
	if !ok {
		return nil, errNotFound
	}
	return inner, nil
}

func (o *openBao) KVPut(ctx context.Context, version int, mount, path string, data map[string]string) error {
	var body any = data
	if version != 1 {
		body = map[string]any{"data": data}
	}
	return o.scoped(ctx, http.MethodPost, kvPath(version, mount, path), body, nil)
}

// Write writes a JSON body to an OpenBao path in the namespace and returns
// the response's data.
func (o *openBao) Write(ctx context.Context, apiPath string, body map[string]any) (map[string]any, error) {
	var out struct {
		Data map[string]any `json:"data"`
	}
	if err := o.scoped(ctx, http.MethodPost, apiPath, body, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// Read gets an OpenBao path in the namespace and returns the response's
// data. A path without data is errNotFound.
func (o *openBao) Read(ctx context.Context, apiPath string) (map[string]any, error) {
	var out struct {
		Data map[string]any `json:"data"`
	}
	if err := o.scoped(ctx, http.MethodGet, apiPath, nil, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		return nil, errNotFound
	}
	return out.Data, nil
}

// Delete removes an OpenBao path in the namespace.
func (o *openBao) Delete(ctx context.Context, apiPath string) error {
	return o.scoped(ctx, http.MethodDelete, apiPath, nil, nil)
}
