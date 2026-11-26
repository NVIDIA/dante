// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type sshSetupKey struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
}
type sshSetupGroup struct {
	ID               string        `json:"id"`
	Name             string        `json:"name"`
	Status           string        `json:"status"`
	SSHKeys          []sshSetupKey `json:"sshKeys"`
	SiteAssociations []struct {
		Site struct {
			ID string `json:"id"`
		} `json:"site"`
		Status string `json:"status"`
	} `json:"siteAssociations"`
}

func (p terminalProfile) publicKey() (ssh.PublicKey, error) {
	path := p.config.PrivateKeyFile
	if p.config.Route == "simulator" {
		raw, err := os.ReadFile(p.config.HelperConfigFile)
		if err != nil {
			return nil, fmt.Errorf("configure the profile's simulator credential file first")
		}
		var config struct {
			PrivateKeyFile string `json:"private_key_file"`
		}
		if json.Unmarshal(raw, &config) != nil {
			return nil, fmt.Errorf("invalid simulator credential configuration")
		}
		path = config.PrivateKeyFile
	}
	if err := terminalFile(path, true); err != nil {
		return nil, fmt.Errorf("the profile's private key is unavailable or has unsafe file permissions")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("could not read the configured SSH identity")
	}
	signer, err := ssh.ParsePrivateKey(raw)
	clear(raw)
	if err != nil {
		return nil, fmt.Errorf("the configured identity must be a valid noninteractive SSH private key")
	}
	return signer.PublicKey(), nil
}
func (h *instanceTerminalHandler) authorizedProfiles(ctx context.Context) ([]terminalProfile, error) {
	var tenant struct{ ID string }
	if err := h.read(ctx, "tenant/current", &tenant); err != nil || tenant.ID == "" {
		return nil, fmt.Errorf("NICo could not verify the current tenant")
	}
	var user struct{ ID string }
	if h.requireUser {
		if err := h.read(ctx, "user/current", &user); err != nil || user.ID == "" {
			return nil, fmt.Errorf("NICo could not verify your user identity")
		}
	}
	result := []terminalProfile{}
	for _, p := range h.profiles {
		if !p.legacy && !slices.Contains(p.config.TenantIDs, tenant.ID) {
			continue
		}
		if h.requireUser && !slices.Contains(p.config.UserIDs, user.ID) {
			continue
		}
		if !h.requireUser && (p.config.AllowDevelopmentIdentity == nil || !*p.config.AllowDevelopmentIdentity) {
			continue
		}
		result = append(result, p)
	}
	return result, nil
}

// The list endpoints are paginated. Never mistake the first page for all keys.
func sshReadAll[T any](ctx context.Context, h *instanceTerminalHandler, path string) ([]T, error) {
	all := []T{}
	for offset := 0; offset < 10000; offset += 100 {
		var page []T
		if err := h.read(ctx, fmt.Sprintf("%s?limit=100&offset=%d", path, offset), &page); err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < 100 {
			return all, nil
		}
	}
	return nil, fmt.Errorf("NICo inventory exceeded the SSH setup limit")
}
func (h *instanceTerminalHandler) writeNICo(ctx context.Context, method, path string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, h.baseURL+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token, _ := ctx.Value(terminalTokenKey{}).(string); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("NICo did not confirm the operation; refresh before retrying")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("NICo rejected %s %s (HTTP %d); existing guest access was not removed", method, strings.Split(path, "/")[0], resp.StatusCode)
	}
	if out != nil {
		if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
			return fmt.Errorf("NICo returned an invalid setup response; refresh before retrying")
		}
	}
	return nil
}
func (h *instanceTerminalHandler) setup(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "POST" {
		terminalError(w, 405, "GET or POST required")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		terminalError(w, 403, "Same-origin request required")
		return
	}
	if r.Method == "POST" && (!h.origin(r) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Nico-Terminal-CSRF")), []byte(h.csrf)) != 1 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")) {
		terminalError(w, 403, "Same-origin terminal authorization required")
		return
	}
	ctx, err := h.requestContext(r)
	if err != nil {
		terminalError(w, 401, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	profiles, err := h.authorizedProfiles(ctx)
	if err != nil {
		terminalError(w, 403, err.Error())
		return
	}
	if r.Method == "GET" {
		groups, err := sshReadAll[sshSetupGroup](ctx, h, "sshkeygroup")
		if err != nil {
			terminalError(w, 502, err.Error())
			return
		}
		result := []map[string]any{}
		for _, p := range profiles {
			item := map[string]any{"id": p.config.ID, "name": p.config.Name, "user": p.config.GuestUser, "siteIds": p.config.SiteIDs, "route": p.routeLabel()}
			key, err := p.publicKey()
			if err != nil {
				item["error"] = err.Error()
			} else {
				fingerprint := ssh.FingerprintSHA256(key)
				item["fingerprint"] = fingerprint
				item["publicKey"] = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
				matched := []sshSetupGroup{}
				for _, g := range groups {
					for _, k := range g.SSHKeys {
						if strings.TrimPrefix(k.Fingerprint, "SHA256:") == strings.TrimPrefix(fingerprint, "SHA256:") {
							matched = append(matched, g)
							break
						}
					}
				}
				item["groups"] = matched
			}
			result = append(result, item)
		}
		terminalJSON(w, 200, map[string]any{"profiles": result, "developmentAuth": !h.requireUser})
		return
	}
	var req struct {
		ProfileID  string `json:"profileId"`
		SiteID     string `json:"siteId"`
		InstanceID string `json:"instanceId"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&req) != nil {
		terminalError(w, 400, "Invalid SSH setup request")
		return
	}
	var profile *terminalProfile
	for i := range profiles {
		if profiles[i].config.ID == req.ProfileID && slices.Contains(profiles[i].config.SiteIDs, req.SiteID) {
			profile = &profiles[i]
			break
		}
	}
	if profile == nil {
		terminalError(w, 403, "SSH profile is not authorized for this account and Site")
		return
	}
	if req.InstanceID != "" {
		target, err := h.resolveProfile(ctx, req.InstanceID, "", req.ProfileID)
		if err != nil || target.SiteID != req.SiteID {
			terminalError(w, 403, "Select an authorized Ready Instance at this Site")
			return
		}
	}
	// Serialize setup in this DANTE process. Reuse existing API records on retry,
	// including after restart or a partially completed create sequence.
	if !h.setupMu.TryLock() {
		terminalError(w, 409, "SSH setup is already in progress; refresh before retrying")
		return
	}
	defer h.setupMu.Unlock()
	group, err := h.registerPublicKey(ctx, *profile, req.SiteID)
	if err != nil {
		terminalError(w, 502, err.Error())
		return
	}
	if req.InstanceID != "" {
		var instance struct {
			SSHKeyGroupIDs []string `json:"sshKeyGroupIds"`
			SSHKeyGroups   []struct {
				ID string `json:"id"`
			} `json:"sshKeyGroups"`
		}
		if err = h.read(ctx, "instance/"+url.PathEscape(req.InstanceID), &instance); err != nil {
			terminalError(w, 502, err.Error())
			return
		}
		ids := instance.SSHKeyGroupIDs
		for _, g := range instance.SSHKeyGroups {
			if !slices.Contains(ids, g.ID) {
				ids = append(ids, g.ID)
			}
		}
		if !slices.Contains(ids, group.ID) {
			ids = append(ids, group.ID)
			if err = h.writeNICo(ctx, "PATCH", "instance/"+url.PathEscape(req.InstanceID), map[string]any{"sshKeyGroupIds": ids}, nil); err != nil {
				terminalError(w, 502, err.Error())
				return
			}
		}
	}
	terminalJSON(w, 200, map[string]any{"keyGroupId": group.ID, "keyGroupName": group.Name, "instanceId": req.InstanceID, "message": "Public key registered with NICo. Guest provisioning or metadata consumption must install it; existing SSH access is preserved."})
}
func (h *instanceTerminalHandler) registerPublicKey(ctx context.Context, p terminalProfile, siteID string) (sshSetupGroup, error) {
	key, err := p.publicKey()
	if err != nil {
		return sshSetupGroup{}, err
	}
	fingerprint := strings.TrimPrefix(ssh.FingerprintSHA256(key), "SHA256:")
	keys, err := sshReadAll[sshSetupKey](ctx, h, "sshkey")
	if err != nil {
		return sshSetupGroup{}, err
	}
	keyID := ""
	for _, k := range keys {
		if strings.TrimPrefix(k.Fingerprint, "SHA256:") == fingerprint {
			keyID = k.ID
			break
		}
	}
	// Hex makes stable names valid for NICo regardless of the base64 fingerprint.
	name := fmt.Sprintf("dante-%s-%x", p.config.ID, key.Marshal()[len(key.Marshal())-8:])
	if keyID == "" {
		var created sshSetupKey
		err = h.writeNICo(ctx, "POST", "sshkey", map[string]string{"name": name, "publicKey": strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}, &created)
		if err != nil {
			return sshSetupGroup{}, err
		}
		keyID = created.ID
		if keyID == "" {
			return sshSetupGroup{}, fmt.Errorf("NICo did not return an SSH key ID")
		}
	}
	groups, err := sshReadAll[sshSetupGroup](ctx, h, "sshkeygroup")
	if err != nil {
		return sshSetupGroup{}, err
	}
	for _, g := range groups {
		hasSite := false
		for _, a := range g.SiteAssociations {
			hasSite = hasSite || a.Site.ID == siteID
		}
		if hasSite && len(g.SSHKeys) == 1 && g.SSHKeys[0].ID == keyID {
			return g, nil
		}
	}
	name += "-" + siteID[:min(len(siteID), 8)]
	var created sshSetupGroup
	err = h.writeNICo(ctx, "POST", "sshkeygroup", map[string]any{"name": name, "description": "DANTE-managed SSH public key", "siteIds": []string{siteID}, "sshKeyIds": []string{keyID}}, &created)
	if err == nil && created.ID == "" {
		err = fmt.Errorf("NICo did not return an SSH key group ID")
	}
	return created, err
}
func (h *instanceTerminalHandler) instances(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		terminalError(w, 405, "GET required")
		return
	}
	ctx, err := h.requestContext(r)
	if err != nil {
		terminalError(w, 401, err.Error())
		return
	}
	var records []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	records, err = sshReadAll[struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}](ctx, h, "instance")
	if err != nil {
		terminalError(w, 502, err.Error())
		return
	}
	targets := []map[string]any{}
	for _, record := range records {
		if !strings.EqualFold(record.Status, "Ready") {
			continue
		}
		choices, err := h.targets(ctx, record.ID, "")
		if err != nil {
			continue
		}
		for _, t := range choices {
			targets = append(targets, map[string]any{"id": t.InstanceID, "name": t.Name, "siteId": t.SiteID, "address": t.Address, "user": t.User, "profileId": t.ProfileID, "profileName": t.ProfileName})
		}
	}
	terminalJSON(w, 200, map[string]any{"instances": targets})
}
