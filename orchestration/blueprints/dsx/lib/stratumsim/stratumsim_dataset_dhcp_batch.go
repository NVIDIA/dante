// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

// EnsureStratumSIMDatasetHostLeases amortizes remote process and inventory
// reads over bounded batches. Only actual ACKs are imported, never guessed IPs.
func (c Client) EnsureStratumSIMDatasetHostLeases(ctx context.Context, requests []StratumSIMHostRequest) (map[string]StratumSIMNativeLease, error) {
	return c.ensureStratumSIMDatasetHostLeases(ctx, requests, func(batch []StratumSIMHostRequest) ([]map[string]any, error) {
		return c.acquireStratumSIMDatasetLeaseBatch(batch, datasetWorkers(ctx, 1, 16))
	})
}

func (c Client) ensureStratumSIMDatasetHostLeases(ctx context.Context, requests []StratumSIMHostRequest, acquire func([]StratumSIMHostRequest) ([]map[string]any, error)) (map[string]StratumSIMNativeLease, error) {
	result := map[string]StratumSIMNativeLease{}
	if len(requests) == 0 {
		return result, nil
	}
	if err := validateStratumSIMDatasetLeaseBatch(requests); err != nil {
		return nil, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return result, dante_exec.RecordActionEvent("nico plan batched dataset DHCP acquisition", map[string]any{"hosts": len(requests), "batch_size": stratumSIMDatasetReadBatch})
	}
	if !c.remote {
		return nil, fmt.Errorf("dataset DHCP acquisition requires the remote client")
	}
	if err := acquireStratumSIMDatasetDHCP(ctx); err != nil {
		return nil, err
	}
	defer func() { <-stratumSIMDatasetDHCPGate }()
	first := requests[0]
	read := func() ([]StratumSIMNativeLease, error) {
		return stratumSIMDatasetLeaseRead(ctx, first.NativeEndpoint, first.HostNetworkName)
	}
	all, err := read()
	if err != nil {
		return nil, err
	}
	indexed, err := indexStratumSIMDatasetLeases(all)
	if err != nil {
		return nil, err
	}
	pending := []StratumSIMHostRequest{}
	for _, req := range requests {
		lease, found, err := matchStratumSIMDatasetLease(indexed, req)
		if err != nil {
			return nil, err
		}
		if found {
			result[req.ExpectedMachineID] = lease
		} else {
			pending = append(pending, req)
		}
	}
	started := time.Now()
	for start := 0; start < len(pending); start += stratumSIMDatasetReadBatch {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch := pending[start:min(start+stratumSIMDatasetReadBatch, len(pending))]
		batchStarted := time.Now()
		leases, err := acquire(batch)
		if err != nil {
			return nil, err
		}
		acquiredAt := time.Now()
		var imported struct {
			Imported int `json:"imported"`
			Rejected int `json:"rejected"`
		}
		if err := stratumSIMNativeJSON(ctx, first.NativeEndpoint, http.MethodPost, "/api/v1/management-networks/"+first.HostNetworkName+"/leases/import", map[string]any{"leases": leases, "allow_unknown_interfaces": false}, &imported); err != nil {
			return nil, err
		}
		if imported.Imported != len(batch) || imported.Rejected != 0 {
			return nil, fmt.Errorf("native simulator rejected exact NICo DHCP lease batch")
		}
		importedAt := time.Now()
		// Read once per batch, not once per host, and verify every imported lease.
		all, err = read()
		if err != nil {
			return nil, fmt.Errorf("dataset DHCP batch imported %d hosts; verified %d of %d hosts; readback failed (import not replayed): %w", len(batch), len(result), len(requests), err)
		}
		indexed, err = indexStratumSIMDatasetLeases(all)
		if err != nil {
			return nil, err
		}
		for _, req := range batch {
			lease, found, err := matchStratumSIMDatasetLease(indexed, req)
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, fmt.Errorf("native simulator omitted imported lease for %s", req.SimulatorLabel)
			}
			result[req.ExpectedMachineID] = lease
		}
		log.Notice("Dataset DHCP batch progress", "prepared_hosts", len(result), "selected_hosts", len(requests), "elapsed_seconds", time.Since(started).Seconds(), "acquire_seconds", acquiredAt.Sub(batchStarted).Seconds(), "import_seconds", importedAt.Sub(acquiredAt).Seconds(), "readback_seconds", time.Since(importedAt).Seconds())
	}
	return result, nil
}

func validateStratumSIMDatasetLeaseBatch(requests []StratumSIMHostRequest) error {
	if len(requests) == 0 {
		return nil
	}
	first := requests[0]
	prefix, err := netip.ParsePrefix(first.HostNetworkCIDR)
	if err != nil || !prefix.Addr().Is4() || prefix != prefix.Masked() || prefix.Bits() < 20 || prefix.Bits() > 28 {
		return fmt.Errorf("dataset DHCP batch requires a canonical IPv4 /20 through /28")
	}
	ids, labels, macs, uuids := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[uuid.UUID]bool{}
	for _, req := range requests {
		sha, err := hex.DecodeString(req.DatasetSHA256)
		id, uuidErr := uuid.Parse(req.Identity.SystemUUID)
		mac := strings.ToLower(req.Identity.HostMACAddress)
		if !req.Enabled || req.ExpectedMachineID == "" || ids[req.ExpectedMachineID] || labels[req.SimulatorLabel] || macs[mac] || uuids[id] || !validKubernetesName(req.DatasetNamespace) || !validKubernetesName(req.SimulatorLabel) || !validKubernetesName(req.HostNetworkName) || err != nil || len(sha) != 32 || uuidErr != nil || id == uuid.Nil || !nico.ValidMACAddress(mac) || !strings.HasPrefix(mac, "02:") || !strings.HasPrefix(req.Identity.ChassisSerialNumber, "STRATUMSIM-") {
			return fmt.Errorf("dataset DHCP batch requires exact distinct simulated host identities")
		}
		if req.DatasetNamespace != first.DatasetNamespace || req.DatasetSHA256 != first.DatasetSHA256 || req.HostNetworkName != first.HostNetworkName || req.HostNetworkCIDR != first.HostNetworkCIDR || req.NativeEndpoint != first.NativeEndpoint {
			return fmt.Errorf("dataset DHCP batch cannot span simulator networks or sources")
		}
		ids[req.ExpectedMachineID], labels[req.SimulatorLabel], macs[mac] = true, true, true
		uuids[id] = true
	}
	return nil
}

func indexStratumSIMDatasetLeases(all []StratumSIMNativeLease) (map[string]StratumSIMNativeLease, error) {
	result := map[string]StratumSIMNativeLease{}
	for _, lease := range all {
		if lease.Interface != stratumSIMBootInterface {
			continue
		}
		if _, exists := result[lease.Equipment]; exists {
			return nil, fmt.Errorf("duplicate native host lease for %s", lease.Equipment)
		}
		result[lease.Equipment] = lease
	}
	return result, nil
}

func matchStratumSIMDatasetLease(all map[string]StratumSIMNativeLease, req StratumSIMHostRequest) (StratumSIMNativeLease, bool, error) {
	lease, found := all[req.SimulatorLabel]
	if !found {
		return lease, false, nil
	}
	expiry, err := time.Parse(time.RFC3339, lease.ExpiresAt)
	if err != nil || !expiry.After(time.Now().Add(10*time.Second)) {
		return lease, false, nil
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

func (c Client) acquireStratumSIMDatasetLeaseBatch(batch []StratumSIMHostRequest, workers int) ([]map[string]any, error) {
	first := batch[0]
	hosts := make([]map[string]string, len(batch))
	for i, req := range batch {
		hosts[i] = map[string]string{"mac": req.Identity.HostMACAddress, "uuid": req.Identity.SystemUUID}
	}
	config, _ := json.Marshal(map[string]any{"namespace": first.DatasetNamespace, "sha256": first.DatasetSHA256, "cidr": first.HostNetworkCIDR, "hosts": hosts, "workers": workers})
	started := time.Now()
	output, err := c.RemoteScriptCapture(c.WithRemoteKubeconfig("python3 -c "+nico.ShellQuote(stratumSIMDatasetDHCPBatchWrapper)+" "+nico.ShellQuote(string(config))+" "+nico.ShellQuote(stratumSIMDatasetDHCPScript)), nil)
	if err != nil {
		return nil, fmt.Errorf("acquire actual dataset DHCP batch: %w", err)
	}
	var leases []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &leases); err != nil {
		return nil, err
	}
	if len(leases) != len(batch) {
		return nil, fmt.Errorf("DHCP batch omitted leases")
	}
	for i, req := range batch {
		if leases[i]["mac"] != req.Identity.HostMACAddress {
			return nil, fmt.Errorf("DHCP batch returned a different MAC")
		}
		// Conservatively include the SSH/Kubernetes round trip in the lease
		// age as well; transport delays must never extend an actual ACK expiry.
		seconds, ok := leases[i]["lease_seconds"].(float64)
		seconds -= math.Ceil(time.Since(started).Seconds())
		if !ok || seconds <= 10 || seconds >= math.MaxUint32 {
			return nil, fmt.Errorf("DHCP batch lease expired in transit or has invalid duration")
		}
		leases[i]["lease_seconds"] = int64(seconds)
		leases[i]["equipment"], leases[i]["interface"] = req.SimulatorLabel, stratumSIMBootInterface
	}
	return leases, nil
}

const stratumSIMDatasetDHCPBatchWrapper = `import ipaddress,json,subprocess,sys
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
if any(h['mac'].lower() not in allowed for h in config['hosts']): raise RuntimeError('foreign host MAC')
if cmd[cmd.index('--gateway')+1]!=str(ipaddress.ip_network(config['cidr'])[1]): raise RuntimeError('foreign DHCP subnet')
config['server']=cmd[cmd.index('--server')+1]
print(kube('exec','-n',ns,pod['metadata']['name'],'-c','dhcp-compatibility-proxy','--','python3','-c',source,json.dumps(config)),end='')
`
