// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

//go:embed stratumsim_dataset_dhcp.py
var stratumSIMDatasetDHCPScript string

// All dataset clients in this process share the acquisition gate: the adapter
// binds the same pod-local relay endpoint. Waiting is context-cancellable.
var stratumSIMDatasetDHCPGate = make(chan struct{}, 1)

// EnsureStratumSIMDatasetHostLease uses native lease import to work around the
// native per-request UDP backend retaining its socket. The imported address and
// expiry must come from a real NICo DHCP ACK, never from an allocated guess.
func (c Client) EnsureStratumSIMDatasetHostLease(ctx context.Context, req StratumSIMHostRequest) (StratumSIMNativeLease, error) {
	if !validKubernetesName(req.DatasetNamespace) || len(req.DatasetSHA256) != 64 || !validKubernetesName(req.SimulatorLabel) || !validKubernetesName(req.HostNetworkName) {
		return StratumSIMNativeLease{}, fmt.Errorf("dataset DHCP requires exact owned namespace, source and host identities")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return c.EnsureStratumSIMNativeHostLease(ctx, req.NativeEndpoint, req.SimulatorLabel, req.HostNetworkCIDR, req.HostNetworkName, req.Identity.HostMACAddress)
	}
	read := func() (StratumSIMNativeLease, bool, error) {
		var all struct {
			Leases []StratumSIMNativeLease `json:"leases"`
		}
		if err := stratumSIMNativeRead(ctx, req.NativeEndpoint, "/api/v1/management-networks/"+req.HostNetworkName+"/leases", &all); err != nil {
			return StratumSIMNativeLease{}, false, err
		}
		for _, lease := range all.Leases {
			if lease.Equipment != req.SimulatorLabel || lease.Interface != stratumSIMBootInterface {
				continue
			}
			expiry, e := time.Parse(time.RFC3339, lease.ExpiresAt)
			if e != nil || !expiry.After(time.Now().Add(10*time.Second)) {
				continue
			}
			check := lease
			if check.Source == "external_import" {
				check.Source = "external_dhcp"
			}
			if err := validateStratumSIMNativeHostLease(check, req.SimulatorLabel, req.HostNetworkCIDR, req.HostNetworkName, req.Identity.HostMACAddress); err != nil {
				return lease, false, err
			}
			return lease, true, nil
		}
		return StratumSIMNativeLease{}, false, nil
	}
	if lease, found, err := read(); err != nil || found {
		return lease, err
	}
	if !c.remote {
		return StratumSIMNativeLease{}, fmt.Errorf("dataset DHCP acquisition requires the remote client")
	}
	if err := acquireStratumSIMDatasetDHCP(ctx); err != nil {
		return StratumSIMNativeLease{}, err
	}
	defer func() { <-stratumSIMDatasetDHCPGate }()
	// Another caller may have renewed this host while we waited.
	if lease, found, err := read(); err != nil || found {
		return lease, err
	}
	config, _ := json.Marshal(map[string]string{"namespace": req.DatasetNamespace, "sha256": req.DatasetSHA256, "cidr": req.HostNetworkCIDR, "mac": req.Identity.HostMACAddress, "uuid": req.Identity.SystemUUID})
	const script = `import ipaddress,json,subprocess,sys
config=json.loads(sys.argv[1]); source=sys.argv[2]; ns=config['namespace']
def kube(*args):
 return subprocess.check_output(['sudo','-n','microk8s','kubectl',*args],text=True)
pods=json.loads(kube('get','pods','-n',ns,'-o','json'))['items']
pods=[p for p in pods if not p['metadata'].get('deletionTimestamp') and p['status'].get('phase')=='Running' and p['metadata'].get('labels',{}).get('app.kubernetes.io/managed-by')=='DANTE' and any(c['name']=='stratumsim' for c in p['spec']['containers'])]
if len(pods)!=1: raise RuntimeError('requires exactly one owned simulator pod')
pod=pods[0]
deployment=json.loads(kube('get','deployment','stratumsim','-n',ns,'-o','json'))
if deployment['metadata'].get('annotations',{}).get('dante.nvidia.com/dataset-sha256')!=config['sha256']: raise RuntimeError('dataset source mismatch')
proxies=[c for c in pod['spec']['containers'] if c['name']=='dhcp-compatibility-proxy']
if len(proxies)!=1: raise RuntimeError('missing owned DHCP adapter')
cmd=proxies[0]['command']; allowed=[cmd[i+1].lower() for i,v in enumerate(cmd[:-1]) if v=='--mac']
if config['mac'].lower() not in allowed: raise RuntimeError('foreign host MAC')
if cmd[cmd.index('--gateway')+1]!=str(ipaddress.ip_network(config['cidr'])[1]): raise RuntimeError('foreign DHCP subnet')
config['server']=cmd[cmd.index('--server')+1]
print(kube('exec','-n',ns,pod['metadata']['name'],'-c','dhcp-compatibility-proxy','--','python3','-c',source,json.dumps(config)),end='')
`
	output, err := c.remoteScriptCapture(c.withRemoteKubeconfig("python3 -c "+shellQuote(script)+" "+shellQuote(string(config))+" "+shellQuote(stratumSIMDatasetDHCPScript)), nil)
	if err != nil {
		return StratumSIMNativeLease{}, fmt.Errorf("acquire actual dataset DHCP lease: %w", err)
	}
	var lease map[string]any
	if err = json.Unmarshal([]byte(strings.TrimSpace(output)), &lease); err != nil {
		return StratumSIMNativeLease{}, err
	}
	lease["equipment"], lease["interface"], lease["mac"] = req.SimulatorLabel, stratumSIMBootInterface, req.Identity.HostMACAddress
	var imported struct {
		Imported int `json:"imported"`
		Rejected int `json:"rejected"`
	}
	if err = stratumSIMNativeJSON(ctx, req.NativeEndpoint, http.MethodPost, "/api/v1/management-networks/"+req.HostNetworkName+"/leases/import", map[string]any{"leases": []any{lease}, "allow_unknown_interfaces": false}, &imported); err != nil {
		return StratumSIMNativeLease{}, err
	}
	if imported.Imported != 1 || imported.Rejected != 0 {
		return StratumSIMNativeLease{}, fmt.Errorf("native simulator rejected exact NICo DHCP lease import")
	}
	observed, found, err := read()
	if err == nil && !found {
		err = fmt.Errorf("native simulator omitted imported DHCP lease")
	}
	return observed, err
}

func acquireStratumSIMDatasetDHCP(ctx context.Context) error {
	select {
	case stratumSIMDatasetDHCPGate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-stratumSIMDatasetDHCPGate
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
