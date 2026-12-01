// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
)

// DPUCredentialStore follows the DPF installer's rotation of a guestless DPU.
type DPUCredentialStore struct {
	Client
	HTTP                                                  *http.Client
	TokenNamespace, TokenSecret, VaultNamespace, VaultPod string
	FactoryUsername, FactoryPassword                      string
}

type passwordRecord struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (v vaultClient) password(ctx context.Context, path string) (passwordRecord, int, error) {
	var entry struct {
		Data struct {
			Data     map[string]map[string]string
			Metadata struct{ Version int }
		}
	}
	raw, err := v.run(ctx, nil, "sh", "-c", readCredential, "sh", path)
	if err != nil || json.Unmarshal(raw, &entry) != nil {
		return passwordRecord{}, 0, fmt.Errorf("read Vault BMC credential %s", path)
	}
	fields := entry.Data.Data["UsernamePassword"]
	value := passwordRecord{fields["username"], fields["password"]}
	if entry.Data.Metadata.Version < 1 || len(entry.Data.Data) != 1 || len(fields) != 2 || value.Username == "" || value.Password == "" {
		return passwordRecord{}, 0, fmt.Errorf("expected an initialized BMC credential at %s", path)
	}
	return value, entry.Data.Metadata.Version, nil
}

// Align changes only an observed factory record after the selected DPU has
// completed provisioning and authenticates using the site root instead.
func (s DPUCredentialStore) Align(ctx context.Context, mac, address string, port int) error {
	hw, err := net.ParseMAC(mac)
	ip, parseErr := netip.ParseAddr(address)
	if err != nil || len(hw) != 6 || parseErr != nil || !ip.IsPrivate() || port < 1 || port > 65535 {
		return fmt.Errorf("invalid guestless DPU BMC identity")
	}
	if s.DryRun {
		return nil
	}
	token, err := s.secretValue(ctx, s.TokenNamespace, s.TokenSecret, "token")
	if err != nil {
		return err
	}
	if bytes.ContainsAny(token, "\r\n") {
		return fmt.Errorf("invalid Vault token")
	}
	v := vaultClient{s.Kube, s.VaultNamespace, s.VaultPod, token}
	path := "secrets/machines/bmc/" + strings.ToUpper(hw.String()) + "/root"
	current, version, err := v.password(ctx, path)
	if err != nil {
		return err
	}
	if current != (passwordRecord{s.FactoryUsername, s.FactoryPassword}) {
		return nil
	}
	transport, ok := s.HTTP.Transport.(*http.Transport)
	if !ok {
		return fmt.Errorf("missing direct BMC transport")
	}
	transport = transport.Clone()
	// Only the owned simulator's private endpoint is dialed through the site SSH client.
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}
	defer transport.CloseIdleConnections()
	client := *s.HTTP
	client.Transport = transport
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	check := func(cred passwordRecord) (int, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+net.JoinHostPort(address, strconv.Itoa(port))+"/redfish/v1/Managers/", nil)
		if err != nil {
			return 0, err
		}
		if cred.Username != "" {
			req.SetBasicAuth(cred.Username, cred.Password)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, fmt.Errorf("probe DPU BMC %s", mac)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
		return resp.StatusCode, nil
	}
	if code, err := check(passwordRecord{}); err != nil || code != http.StatusUnauthorized {
		return fmt.Errorf("DPU BMC %s did not present an authentication challenge", mac)
	}
	code, err := check(current)
	if err != nil {
		return err
	}
	if code == http.StatusOK {
		return nil
	}
	if code != http.StatusUnauthorized {
		return fmt.Errorf("DPU BMC %s returned HTTP %d", mac, code)
	}
	site, _, err := v.password(ctx, "secrets/machines/bmc/site/root")
	if err != nil {
		return err
	}
	if site.Username != current.Username {
		return fmt.Errorf("unexpected site root username for DPU %s", mac)
	}
	if code, err = check(site); err != nil || code != http.StatusOK {
		return fmt.Errorf("site root failed authentication on DPU %s", mac)
	}
	payload, err := json.Marshal(map[string]passwordRecord{"UsernamePassword": site})
	if err != nil {
		return err
	}
	// A concurrent writer installing the same authenticated value also converges.
	_, writeErr := v.run(ctx, payload, "vault", "kv", "put", "-cas="+strconv.Itoa(version), path, "-")
	observed, updated, err := v.password(ctx, path)
	if err != nil || updated <= version || observed != site {
		if writeErr != nil {
			return fmt.Errorf("DPU %s credential compare-and-set failed", mac)
		}
		return fmt.Errorf("DPU %s credential verification failed", mac)
	}
	return nil
}
