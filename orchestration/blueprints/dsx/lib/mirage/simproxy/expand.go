// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package simproxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var resourceSegment = regexp.MustCompile("^[A-Za-z0-9_-]+$")

func expandGB200(r *http.Response, id Identity) bool {
	req := r.Request
	if id.Kind != "gb200-compute-tray" || req.Method != http.MethodGet || r.StatusCode != http.StatusNotImplemented {
		return false
	}
	path := strings.TrimSuffix(req.URL.Path, "/")
	parts := strings.Split(path, "/")
	systems := path == "/redfish/v1/Systems"
	options := len(parts) == 6 && strings.HasPrefix(path, "/redfish/v1/Systems/") && resourceSegment.MatchString(parts[4]) && parts[5] == "BootOptions"
	q, err := url.ParseQuery(req.URL.RawQuery)
	return err == nil && (systems || options) && len(q) == 1 && len(q["$expand"]) == 1 && q.Get("$expand") == ".($levels=1)"
}

// Expand just the immediate members, retaining the upstream device and its
// authorization for every read. A failed member fails the whole collection.
func expandMembers(r *http.Response, tr http.RoundTripper, id Identity) error {
	const limit = 8 << 20
	path := strings.TrimSuffix(r.Request.URL.Path, "/")
	remaining := int64(limit)
	fetch := func(path string) (map[string]any, error) {
		req := r.Request.Clone(r.Request.Context())
		req.URL.Path = path
		req.URL.RawPath = ""
		req.URL.RawQuery = ""
		req.URL.ForceQuery = false
		resp, err := tr.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			r.Body.Close()
			*r = *resp
			return nil, nil
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, remaining+1))
		if err != nil {
			return nil, err
		}
		remaining -= int64(len(data))
		if remaining < 0 {
			return nil, fmt.Errorf("expanded Redfish collection exceeds size limit")
		}
		var doc map[string]any
		if err = json.Unmarshal(data, &doc); err != nil || doc == nil {
			return nil, fmt.Errorf("invalid Redfish collection resource")
		}
		project(path, doc, id, time.Now().UTC())
		return doc, nil
	}
	doc, err := fetch(path)
	if err != nil || doc == nil {
		return err
	}
	members, ok := doc["Members"].([]any)
	if !ok || len(members) > 128 {
		return fmt.Errorf("invalid Redfish member list")
	}
	for i, m := range members {
		link, _ := m.(map[string]any)
		uri, _ := link["@odata.id"].(string)
		suffix, ok := strings.CutPrefix(uri, path+"/")
		if !ok || !resourceSegment.MatchString(suffix) {
			return fmt.Errorf("unexpected Redfish collection member URI")
		}
		member, err := fetch(uri)
		if err != nil || member == nil {
			return err
		}
		members[i] = member
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(data))
	r.StatusCode = http.StatusOK
	r.Status = "200 OK"
	r.ContentLength = int64(len(data))
	for _, k := range []string{"ETag", "Content-MD5", "Digest", "Content-Encoding"} {
		r.Header.Del(k)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Content-Length", strconv.Itoa(len(data)))
	return nil
}
