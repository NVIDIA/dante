// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

type object = map[string]any

var invalid = errors.New("unsupported NVUE operation or invalid material")

func action(data object, key string) (object, bool) {
	a, ok := data[key].(map[string]any)
	if !ok {
		return nil, false
	}
	if state, present := a["state"]; present && state != "start" {
		return nil, false
	}
	p, _ := a["parameters"].(map[string]any)
	return p, true
}
func str(data object, key string) string { s, _ := data[key].(string); return s }

func (c *controller) certificate(method, kind, id string, data object) (object, error) {
	if !identifier.MatchString(id) {
		return nil, invalid
	}
	if method == "GET" {
		m, ok := c.current.Material[id]
		if !ok || (kind == "certificate") != (len(m.Key) > 0) {
			return nil, invalid
		}
		cert, err := certFor(m)
		if err != nil {
			return nil, err
		}
		installed := []string{}
		for _, s := range services {
			b := c.current.Bindings[s]
			if b.Active && (b.Entity == id || b.CA == id) {
				installed = append(installed, s)
			}
		}
		return object{"valid-to": cert.NotAfter.UTC().Format(time.RFC3339), "installed": installed}, nil
	}
	params, ok := action(data, "@import")
	if method != "POST" || !ok {
		return nil, invalid
	}
	var m material
	var err error
	if kind == "certificate" {
		m.Cert, err = c.staged(str(params, "uri-public-key"), "client.pem")
		if err == nil {
			m.Key, err = c.staged(str(params, "uri-private-key"), "client.key")
		}
		if err == nil {
			_, err = tls.X509KeyPair(m.Cert, m.Key)
		}
	} else {
		m.Cert, err = c.staged(str(params, "uri"), "ca.pem")
	}
	if err != nil {
		return nil, invalid
	}
	cert, err := certFor(m)
	if err != nil || cert.IsCA != (kind == "ca-certificate") || !time.Now().Before(cert.NotAfter) || time.Now().Before(cert.NotBefore) {
		return nil, invalid
	}
	d := c.current.clone()
	d.Material[id] = m
	return object{}, c.commit(d)
}

func (c *controller) revision(method, id string, data object) (object, error) {
	if method == "POST" && id == "" {
		if len(c.revisions) >= 64 {
			return nil, errors.New("candidate revision limit reached")
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		id = hex.EncodeToString(nonce[:])
		c.revisions[id] = c.current.clone()
		return object{"revision-id": id}, nil
	}
	d, ok := c.revisions[id]
	switch {
	case method == "GET" && ((id == c.applied && id != "") || id == "applied"):
		return object{"state": "applied"}, nil
	case method == "GET" && ok:
		return object{"state": "pending"}, nil
	case method == "DELETE" && ok:
		delete(c.revisions, id)
		return object{}, nil
	case method == "PATCH" && ((id == c.applied && id != "") || id == "applied") && str(data, "state") == "save":
		return object{"state": "applied"}, nil
	case method == "PATCH" && ok && str(data, "state") == "apply":
		if d.Version != c.current.Version {
			return nil, errors.New("candidate base changed")
		}
		if err := c.commit(d); err != nil {
			return nil, err
		}
		delete(c.revisions, id)
		c.applied = id
		return object{"state": "applied"}, nil
	}
	return nil, invalid
}

func (c *controller) management(r *http.Request, data object) (object, bool, error) {
	path := strings.TrimPrefix(r.URL.Path, "/nvue_v1/")
	parts := strings.Split(path, "/")
	method := r.Method
	c.mu.Lock()
	defer c.mu.Unlock()
	if parts[0] == "revision" && len(parts) <= 2 {
		id := ""
		if len(parts) == 2 {
			id = parts[1]
		}
		out, err := c.revision(method, id, data)
		return out, true, err
	}
	if len(parts) == 4 && parts[0] == "system" && parts[1] == "security" && (parts[2] == "certificate" || parts[2] == "ca-certificate") {
		out, err := c.certificate(method, parts[2], parts[3], data)
		return out, true, err
	}
	rev := r.URL.Query().Get("rev")
	d, ok := c.revisions[rev]
	if !ok {
		d = c.current.clone()
	}
	b := d.Bindings[api]
	switch {
	case method == "GET" && path == "" && rev == "startup":
		return object{"cluster": object{"state": d.Cluster}}, true, nil
	case method == "GET" && path == "system/api":
		return object{"certificate": b.Entity, "mtls": object{"ca-certificate": b.CA}}, true, nil
	case method == "GET" && path == "system/api/mtls":
		return object{"ca-certificate": b.CA}, true, nil
	case method == "GET" && path == "cluster":
		return object{"state": d.Cluster}, true, nil
	case method == "PATCH" && ok:
		switch path {
		case "system/api":
			b.Entity = str(data, "certificate")
			if !identifier.MatchString(b.Entity) {
				return nil, true, invalid
			}
			d.Bindings[api] = b
		case "system/api/mtls":
			b.CA = str(data, "ca-certificate")
			if !identifier.MatchString(b.CA) {
				return nil, true, invalid
			}
			b.Active = true
			d.Bindings[api] = b
		case "cluster":
			v := str(data, "state")
			if v != "enabled" && v != "disabled" {
				return nil, true, invalid
			}
			d.Cluster = v
		default:
			return nil, false, nil
		}
		c.revisions[rev] = d
		return object{}, true, nil
	}
	if len(parts) >= 3 && parts[0] == "cluster" && parts[1] == "apps" && (parts[2] == manager || parts[2] == telemetry) {
		app := parts[2]
		b := d.Bindings[app]
		mode := "disabled"
		if b.Active {
			mode = "mtls"
		}
		fields := object{"certificate": b.Entity, "ca-certificate": b.CA, "encryption": mode, "state": d.AppStates[app]}
		if fields["state"] == "" {
			fields["state"] = "disabled"
		}
		if method == "GET" && len(parts) == 3 {
			return object{"status": "ok", "additional-info": "CONTROL_PLANE_STATE_CONFIGURED", "manager": fields}, true, nil
		}
		if method == "GET" && len(parts) >= 4 && parts[3] == "manager" {
			if len(parts) == 4 {
				return fields, true, nil
			}
			if len(parts) == 5 {
				if v, yes := fields[parts[4]]; yes {
					return object{parts[4]: v}, true, nil
				}
			}
		}
		if method == "POST" {
			if len(parts) == 3 {
				if _, yes := action(data, "@stop"); yes {
					d.AppStates[app] = "disabled"
					return object{}, true, c.commit(d)
				}
				if _, yes := action(data, "@start"); yes {
					d.AppStates[app] = "enabled"
					return object{}, true, c.commit(d)
				}
			}
			p, yes := action(data, "@update")
			if !yes || len(parts) < 4 || parts[3] != "manager" {
				return nil, true, invalid
			}
			if len(parts) == 4 {
				state := str(p, "state")
				if state != "enabled" && state != "disabled" {
					return nil, true, invalid
				}
				d.AppStates[app] = state
			} else if len(parts) == 5 {
				switch parts[4] {
				case "certificate":
					b.Entity = str(p, "cert-id")
					if !identifier.MatchString(b.Entity) {
						return nil, true, invalid
					}
				case "ca-certificate":
					b.CA = str(p, "cacert-id")
					if !identifier.MatchString(b.CA) {
						return nil, true, invalid
					}
				case "encryption":
					if str(p, "mode") != "mtls" {
						return nil, true, invalid
					}
					b.Active = true
				case "state":
					s := str(p, "state")
					if s != "enabled" && s != "disabled" {
						return nil, true, invalid
					}
					d.AppStates[app] = s
				default:
					return nil, true, invalid
				}
			} else {
				return nil, true, invalid
			}
			d.Bindings[app] = b
			return object{}, true, c.commit(d)
		}
	}
	return nil, false, nil
}
func readObject(w http.ResponseWriter, r *http.Request) (object, error) {
	var o object
	if r.Method == "GET" || r.Method == "HEAD" || r.Method == "DELETE" {
		return nil, nil
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&o)
	return o, err
}
