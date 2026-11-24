// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvke

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const ek = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validRequest() ProvisionRequest {
	return ProvisionRequest{
		HostContainer: "dsx-site-host", Operator: "ubuntu", Guest: "csc-host", GuestDir: "/opt/dante-nvke", Dir: "/var/lib/dante/nvke",
		ClusterName: "dsx-sim-csc", NodeIP: "10.44.0.13", K8sVersion: DefaultK8sVersion, CNIName: DefaultCNIName,
		PodCIDR: "10.244.0.0/16", ServiceCIDR: "10.96.0.0/16", EtcdEncryption: true, MaxPods: 220, DataVolume: true,
		NVKEControllerImage:      "registry.example.com/nvke/nvke-controller:v0.2.0-23-g229df843",
		ProvisionedProviderImage: "registry.example.com/nvke/cluster-api-provider-provisioned@sha256:" + ek,
		Tools: []Tool{
			{Name: "nvkectl", URL: "https://example.com/nvkectl", SHA256: ek},
			{Name: "nerdctl-full", URL: "file:///srv/nerdctl-full.tar.gz", SHA256: ek, Archive: "nerdctl-full"},
		},
		TimeoutMinutes: 45,
	}
}

// scriptedRemote answers each phase from a table and records the calls.
type scriptedRemote struct {
	calls   []map[string]string
	outputs map[string][]string
	errs    map[string][]error
}

func (r *scriptedRemote) Run(_ context.Context, script string, env map[string]string) ([]byte, error) {
	if !strings.Contains(script, "nvkectl bootstrap site") {
		return nil, fmt.Errorf("unexpected script")
	}
	r.calls = append(r.calls, env)
	phase := env["PHASE"]
	if errs := r.errs[phase]; len(errs) > 0 {
		r.errs[phase] = errs[1:]
		if errs[0] != nil {
			return nil, errs[0]
		}
	}
	outs := r.outputs[phase]
	if len(outs) == 0 {
		return nil, fmt.Errorf("no output scripted for %s", phase)
	}
	if len(outs) > 1 {
		r.outputs[phase] = outs[1:]
	}
	return []byte(outs[0]), nil
}

func (r *scriptedRemote) phases() []string {
	var p []string
	for _, c := range r.calls {
		p = append(p, c["PHASE"])
	}
	return p
}

func testClient(r Remote) Client {
	return Client{remote: r, sleep: func(time.Duration) {}, maxTransportRetries: 2}
}

func TestValidateProvisionRejectsUnusableSettings(t *testing.T) {
	if err := ValidateProvision(validRequest()); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*ProvisionRequest){
		"controller image": func(r *ProvisionRequest) { r.NVKEControllerImage = "" },
		"provider no tag":  func(r *ProvisionRequest) { r.ProvisionedProviderImage = "registry.example.com/provider" },
		"node ip":          func(r *ProvisionRequest) { r.NodeIP = "csc-host" },
		"k8s v prefix":     func(r *ProvisionRequest) { r.K8sVersion = "v1.36.3" },
		"cni":              func(r *ProvisionRequest) { r.CNIName = "calico" },
		"pod cidr":         func(r *ProvisionRequest) { r.PodCIDR = "10.244.0.0" },
		"root operator":    func(r *ProvisionRequest) { r.Operator = "root" },
		"guest dir":        func(r *ProvisionRequest) { r.GuestDir = "opt/nvke" },
		"tool sha":         func(r *ProvisionRequest) { r.Tools[0].SHA256 = "abc" },
		"tool archive":     func(r *ProvisionRequest) { r.Tools[0].Archive = "zip" },
		"tar no member":    func(r *ProvisionRequest) { r.Tools[0].Archive = "tar" },
		"tar escape":       func(r *ProvisionRequest) { r.Tools[0].Archive, r.Tools[0].Member = "tar", "../x" },
		"tool repeated":    func(r *ProvisionRequest) { r.Tools[1].Name = "nvkectl" },
		"login half":       func(r *ProvisionRequest) { r.RegistryUser = "me" },
		"env name":         func(r *ProvisionRequest) { r.Env = map[string]string{"PATH": "/tmp"} },
		"timeout":          func(r *ProvisionRequest) { r.TimeoutMinutes = 1 },
		"memory":           func(r *ProvisionRequest) { r.SystemReservedMemory = "4GB" },
		"oidc http": func(r *ProvisionRequest) {
			r.OIDCProviders = []map[string]any{{"name": "lab", "issuerURL": "http://10.44.0.1:8580/realms/dsx",
				"audiences": []any{"dsx"}, "usernameClaim": "sub", "usernamePrefix": "", "caBundle": "PEM"}}
		},
		"oidc prefix missing": func(r *ProvisionRequest) {
			r.OIDCProviders = []map[string]any{{"name": "lab", "issuerURL": "https://idp.example.com/realms/dsx",
				"audiences": []any{"dsx"}, "usernameClaim": "sub", "caBundle": "PEM"}}
		},
		"oidc too many": func(r *ProvisionRequest) {
			for i := 0; i < 6; i++ {
				r.OIDCProviders = append(r.OIDCProviders, map[string]any{})
			}
		},
	} {
		req := validRequest()
		req.Tools = append([]Tool(nil), req.Tools...)
		mutate(&req)
		if err := ValidateProvision(req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSiteSpecIsAOneNodeProvisionedClusterWithAnUpstreamCA(t *testing.T) {
	req := validRequest()
	req.SystemReservedMemory = "4Gi"
	req.CNIVersion = "2.4.2"
	req.OIDCProviders = []map[string]any{{"name": "site", "issuerURL": "https://idp.example.com/realms/dsx",
		"audiences": []any{"dsx"}, "usernameClaim": "sub", "usernamePrefix": "oidc:", "caBundle": "PEM"}}
	data, err := SiteSpec(req, "dsx-sim-csc", ek)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		ClusterName string `json:"clusterName"`
		Cluster     struct {
			Nodes []struct {
				Name, IP        string
				TPMEKThumbprint string `json:"tpmEkThumbprint"`
			}
			K8sVersion     string `json:"k8sVersion"`
			CNIName        string `json:"cniName"`
			CNIVersion     string `json:"cniVersion"`
			EtcdEncryption *bool  `json:"etcdEncryption"`
			KubeletConfig  struct {
				SystemReservedMemory string `json:"systemReservedMemory"`
			} `json:"kubeletConfig"`
			OIDCProviders []map[string]any `json:"oidcProviders"`
		}
		Spire struct {
			UpstreamCA bool `json:"upstreamCA"`
		}
		Infra any `json:"infra"`
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	n := spec.Cluster.Nodes
	if spec.ClusterName != "dsx-sim-csc" || len(n) != 1 || n[0].Name != "dsx-sim-csc" || n[0].IP != "10.44.0.13" || n[0].TPMEKThumbprint != ek ||
		spec.Cluster.K8sVersion != "1.36.3" || spec.Cluster.CNIName != "ovn-kubernetes" || spec.Cluster.CNIVersion != "2.4.2" ||
		spec.Cluster.EtcdEncryption == nil || !*spec.Cluster.EtcdEncryption || spec.Cluster.KubeletConfig.SystemReservedMemory != "4Gi" ||
		len(spec.Cluster.OIDCProviders) != 1 || !spec.Spire.UpstreamCA || spec.Infra != nil {
		t.Fatalf("spec:\n%s", data)
	}
	// No pod-limit field: nvkectl rejects unknown fields, so max_pods goes through kubelet instead.
	if strings.Contains(string(data), "maxPods") || strings.Contains(string(data), "kubeletConfig\": {}") {
		t.Fatalf("spec carries a field nvkectl does not know:\n%s", data)
	}
	req.SystemReservedMemory, req.OIDCProviders = "", nil
	data, _ = SiteSpec(req, "csc", "")
	if strings.Contains(string(data), "kubeletConfig") || strings.Contains(string(data), "oidcProviders") || strings.Contains(string(data), "tpmEkThumbprint") {
		t.Fatalf("empty optional settings are written:\n%s", data)
	}
	if _, err := SiteSpec(req, "Bad_Name", ""); err == nil {
		t.Fatal("bad node name accepted")
	}
	if _, err := SiteSpec(req, "csc", "XYZ"); err == nil {
		t.Fatal("bad thumbprint accepted")
	}
}

func TestBootstrapArgsCarryTheImagesAndTimeout(t *testing.T) {
	req := validRequest()
	req.KeepBootstrapCluster = true
	got := strings.Join(BootstrapArgs(req), " ")
	want := "--nvke-controller-image " + req.NVKEControllerImage + " --provisioned-provider-image " + req.ProvisionedProviderImage +
		" --timeout 45m --keep-bootstrap-cluster"
	if got != want {
		t.Fatalf("args = %q", got)
	}
}

func TestProvisionDryRunPlansWithoutRemoteAccess(t *testing.T) {
	result, err := Client{DryRun: true}.Provision(context.Background(), validRequest())
	if err != nil || result.Validation != "dry-run" || result.KubeconfigPath != "/var/lib/dante/nvke/dsx-sim-csc.kubeconfig" ||
		result.CAPath != "/var/lib/dante/nvke/dsx-sim-csc-ca.crt" || result.APIEndpoint != "https://10.44.0.13:6443" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}

func provisionOutputs() map[string][]string {
	return map[string][]string{
		"prepare": {`NVKE_PREPARE_RESULT {"hostname":"dsx-sim-csc","tpm_ek_thumbprint":"` + ek + `","kubeadm":"v1.36.3"}`},
		"start":   {"nvke-provision: staged nvkectl\nNVKE_START_RESULT {\"state\":\"running\"}"},
		"wait":    {`NVKE_WAIT_RESULT {"state":"running"}`, `NVKE_WAIT_RESULT {"state":"succeeded"}`},
		"collect": {`NVKE_PROVISION_RESULT {"kubeconfig_path":"/var/lib/dante/nvke/dsx-sim-csc.kubeconfig","ca_path":"/var/lib/dante/nvke/dsx-sim-csc-ca.crt","api_endpoint":"https://10.44.0.13:6443","node_name":"dsx-sim-main-cp-abcde","encryption_key_path":"/var/lib/dante/nvke/dsx-sim-csc-etcd-encryption-key.json","api_reachable":true}`},
	}
}

func TestProvisionRunsThePhasesAndReadsTheCluster(t *testing.T) {
	remote := &scriptedRemote{outputs: provisionOutputs(), errs: map[string][]error{"wait": {errors.New("ssh: connection lost")}}}
	req := validRequest()
	req.RegistryHost, req.RegistryUser, req.RegistryToken = "registry.example.com", "reader", "token-value"
	result, err := testClient(remote).Provision(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(remote.phases(), ","); got != "prepare,start,wait,wait,wait,collect" {
		t.Fatalf("phases = %s", got)
	}
	if result.NodeName != "dsx-sim-main-cp-abcde" || result.APIEndpoint != "https://10.44.0.13:6443" || !result.APIReachable ||
		result.TPMEKThumbprint != ek || result.Validation != "provisioned" || result.SiteSpecPath != "/opt/dante-nvke/site.yaml" {
		t.Fatalf("result = %+v", result)
	}
	start := remote.calls[1]
	if !strings.Contains(start["SITE_SPEC"], `"tpmEkThumbprint": "`+ek+`"`) || !strings.Contains(start["SITE_SPEC"], `"name": "dsx-sim-csc"`) ||
		start["REGISTRY_TOKEN"] != "token-value" || start["HOST_CONTAINER"] != "dsx-site-host" || start["GUEST"] != "csc-host" ||
		!strings.Contains(start["BOOTSTRAP_ARGS_JSON"], "--provisioned-provider-image") || !strings.Contains(start["TOOLS_JSON"], "nerdctl-full") {
		t.Fatalf("start env = %v", start)
	}
	if remote.calls[0]["MAX_PODS"] != "220" || remote.calls[0]["DATA_VOLUME"] != "true" || remote.calls[0]["K8S_VERSION"] != "1.36.3" ||
		remote.calls[0]["CNI_VERSION"] != "2.4.2" || remote.calls[0]["NODE_IP"] != "10.44.0.13" || remote.calls[0]["TRUST_DOMAIN"] != "dsx-sim-csc.nvke.local" ||
		!strings.Contains(start["SITE_SPEC"], `"trustDomain": "dsx-sim-csc.nvke.local"`) {
		t.Fatalf("prepare env = %v", remote.calls[0])
	}
	if c := remote.calls[len(remote.calls)-1]; c["KUBECONFIG_PATH"] != "/var/lib/dante/nvke/dsx-sim-csc.kubeconfig" || c["CA_PATH"] != "/var/lib/dante/nvke/dsx-sim-csc-ca.crt" {
		t.Fatalf("collect env = %v", c)
	}
}

func TestProvisionUsesTheConfiguredNodeName(t *testing.T) {
	remote := &scriptedRemote{outputs: provisionOutputs()}
	req := validRequest()
	req.NodeName = "csc-node"
	if _, err := testClient(remote).Provision(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(remote.calls[1]["SITE_SPEC"], `"name": "csc-node"`) {
		t.Fatalf("spec = %s", remote.calls[1]["SITE_SPEC"])
	}
}

func TestProvisionStopsOnAFailedBootstrap(t *testing.T) {
	outputs := provisionOutputs()
	outputs["start"] = []string{`NVKE_START_RESULT {"state":"failed"}`}
	remote := &scriptedRemote{outputs: outputs}
	_, err := testClient(remote).Provision(context.Background(), validRequest())
	if err == nil || !strings.Contains(err.Error(), "retry_failed") {
		t.Fatalf("err = %v", err)
	}
	outputs = provisionOutputs()
	outputs["wait"] = []string{`NVKE_WAIT_RESULT {"state":"failed"}`}
	remote = &scriptedRemote{outputs: outputs}
	if _, err := testClient(remote).Provision(context.Background(), validRequest()); err == nil || strings.Contains(strings.Join(remote.phases(), ","), "collect") {
		t.Fatalf("err = %v, phases = %v", err, remote.phases())
	}
}

func TestProvisionAlreadyDoneOnlyCollects(t *testing.T) {
	outputs := provisionOutputs()
	outputs["start"] = []string{`NVKE_START_RESULT {"state":"succeeded"}`}
	remote := &scriptedRemote{outputs: outputs}
	if _, err := testClient(remote).Provision(context.Background(), validRequest()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(remote.phases(), ","); got != "prepare,start,collect" {
		t.Fatalf("phases = %s", got)
	}
}

func TestProvisionGivesUpAfterRepeatedTransportErrors(t *testing.T) {
	boom := errors.New("ssh: handshake failed")
	remote := &scriptedRemote{outputs: provisionOutputs(), errs: map[string][]error{"wait": {boom, boom, boom}}}
	if _, err := testClient(remote).Provision(context.Background(), validRequest()); err == nil || !strings.Contains(err.Error(), "handshake") {
		t.Fatalf("err = %v", err)
	}
}

func TestScriptKeepsSecretsOffCommandLines(t *testing.T) {
	// The token reaches nerdctl on stdin, and every guest script travels on vm shell's stdin.
	if !strings.Contains(provisionScript, `printf '%s\n' "$REGISTRY_TOKEN" | nerdctl login --username "$REGISTRY_USER" --password-stdin`) {
		t.Fatal("registry login does not read the token from stdin")
	}
	if !strings.Contains(provisionScript, `guest() { vm shell "$GUEST" -- sudo -n bash -s; }`) {
		t.Fatal("guest scripts are not passed on stdin")
	}
	for _, phase := range []string{"prepare)", "start)", "wait)", "route)", "collect)", "destroy)"} {
		if !strings.Contains(provisionScript, phase) {
			t.Fatalf("script lacks phase %s", phase)
		}
	}
}

func TestArtifactsDirFillsTheImagesFromDeployDsxSite(t *testing.T) {
	req := validRequest()
	req.NVKEControllerImage, req.ProvisionedProviderImage = "", ""
	if err := ValidateProvision(req); err == nil || !strings.Contains(err.Error(), "artifacts_dir") {
		t.Fatalf("err = %v", err)
	}
	req.ArtifactsDir = "/data/dsx-site/dsx-site/outputs/nvke"
	if err := ValidateProvision(req); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(BootstrapArgs(req), " ")
	if !strings.Contains(args, "--nvke-controller-image "+controllerPlaceholder) || !strings.Contains(args, "--provisioned-provider-image "+providerPlaceholder) {
		t.Fatalf("args = %s", args)
	}
	remote := &scriptedRemote{outputs: provisionOutputs()}
	if _, err := testClient(remote).Provision(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if remote.calls[1]["ARTIFACTS_DIR"] != req.ArtifactsDir {
		t.Fatalf("start env = %v", remote.calls[1])
	}
	// The script loads the archives and replaces the placeholders with registry-less names nvkectl side-loads.
	for _, want := range []string{"gzip -dc | nerdctl load", "${image#localhost/}", "@artifacts:$component@"} {
		if !strings.Contains(provisionScript, want) {
			t.Fatalf("script lacks %q", want)
		}
	}
	req.ArtifactsDir = "relative/dir"
	if err := ValidateProvision(req); err == nil {
		t.Fatal("relative artifacts_dir accepted")
	}
}

func TestPrepareInstallsTheStagedPackagesAndConfiguresTheSpireAgent(t *testing.T) {
	for _, want := range []string{"nvke-kubeadm-distro-$K8S_VERSION", "nvke-cni-ovn-images-$CNI_VERSION", "/etc/nke/spire.env",
		"/etc/nke/trust-bundle.pem", "SPIRE_SERVER_PORT=30081", "nvke-spire-configure.service"} {
		if !strings.Contains(provisionScript, want) {
			t.Fatalf("script lacks %q", want)
		}
	}
	req := validRequest()
	req.TrustDomain = "Bad_Domain"
	if err := ValidateProvision(req); err == nil {
		t.Fatal("bad trust domain accepted")
	}
	req.TrustDomain = "site.example.com"
	if EffectiveTrustDomain(req) != "site.example.com" {
		t.Fatal("configured trust domain not kept")
	}
}

func TestHostRoutesNeedTheHostContainerAndNetworkCIDRs(t *testing.T) {
	req := validRequest()
	for name, mutate := range map[string]func(*ProvisionRequest){
		"route no ctr": func(r *ProvisionRequest) { r.HostContainer, r.HostRoutes = "", []string{"10.44.0.0/15"} },
		"route host":   func(r *ProvisionRequest) { r.HostRoutes = []string{"10.44.0.1/15"} },
		"route v6":     func(r *ProvisionRequest) { r.HostRoutes = []string{"fd00::/64"} },
		"route wide":   func(r *ProvisionRequest) { r.HostRoutes = []string{"0.0.0.0/0"} },
	} {
		r := req
		mutate(&r)
		if err := ValidateProvision(r); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestHostRoutesRunBeforeCollect(t *testing.T) {
	req := validRequest()
	req.HostRoutes = []string{"10.44.0.0/15"}
	outputs := provisionOutputs()
	outputs["start"] = []string{`NVKE_START_RESULT {"state":"succeeded"}`}
	outputs["route"] = []string{`NVKE_ROUTE_RESULT {"routes":["10.44.0.0/15 via 172.17.0.2 dev docker0"]}`}
	remote := &scriptedRemote{outputs: outputs}
	result, err := testClient(remote).Provision(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(remote.phases(), ","); got != "prepare,start,route,collect" {
		t.Fatalf("phases = %s", got)
	}
	if remote.calls[2]["HOST_ROUTES"] != "10.44.0.0/15" || strings.Join(result.HostRoutes, ",") != "10.44.0.0/15 via 172.17.0.2 dev docker0" {
		t.Fatalf("route env = %v, result = %+v", remote.calls[2], result)
	}
	for _, want := range []string{`sudo -n ip -4 route replace "$cidr" via "$cip" dev "$dev"`, `ip -4 route show exact "$cidr"`} {
		if !strings.Contains(provisionScript, want) {
			t.Fatalf("script lacks %q", want)
		}
	}
	planned, _ := Client{DryRun: true}.Provision(context.Background(), req)
	if strings.Join(planned.HostRoutes, ",") != "10.44.0.0/15" {
		t.Fatalf("planned = %+v", planned)
	}
}

func TestPrepareMovesKubernetesDataOntoTheVolumeOnlyBeforeABootstrap(t *testing.T) {
	// The bind mounts are checked on every run, not only when the volume is first mounted, and a directory with
	// content moves only while no bootstrap has run.
	i := strings.Index(provisionScript, `if [[ $DATA_VOLUME == true ]] && findmnt -n "$mount_root" >/dev/null; then`)
	j := strings.Index(provisionScript, "# The NVKE node image only stages Kubernetes")
	k := strings.Index(provisionScript, "pkgs=(nvke-kubeadm-distro-")
	if i < 0 || j < i || k < j {
		t.Fatal("the data volume is not mounted before the packages are installed")
	}
	block := provisionScript[i:j]
	for _, want := range []string{`-e $GUEST_DIR/run/rc || -e /etc/kubernetes/admin.conf`, "of a bootstrapped node is on the root disk; left in place",
		`systemctl stop "$service"`, `cp -a "$target/." "$mount_root/$dir/"`, `systemctl start "$service"`, "x-systemd.requires-mounts-for"} {
		if !strings.Contains(block, want) {
			t.Fatalf("data volume block lacks %q", want)
		}
	}
}

func destroyRequest() DestroyRequest {
	return DestroyRequest{HostContainer: "dsx-site-host", Operator: "ubuntu", Guest: "csc-host", GuestDir: "/opt/dante-nvke",
		Dir: "/var/lib/dante/nvke", ClusterName: "dsx-sim-csc", ConfirmCluster: "dsx-sim-csc", ResetNode: true}
}

func TestDestroyValidatesAndPlans(t *testing.T) {
	if err := ValidateDestroy(destroyRequest()); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*DestroyRequest){
		"confirm": func(r *DestroyRequest) { r.ConfirmCluster = "other" },
		"dir":     func(r *DestroyRequest) { r.Dir = "/" },
		"root":    func(r *DestroyRequest) { r.Operator = "root" },
	} {
		r := destroyRequest()
		mutate(&r)
		if err := ValidateDestroy(r); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	result, err := Client{DryRun: true}.Destroy(context.Background(), destroyRequest())
	if err != nil || result.Validation != "dry-run" || len(result.RemovedFiles) != 4 || result.RemovedFiles[3] != "/var/lib/dante/nvke/dsx-sim-csc.dante-state.json" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}

func TestDestroyRunsOnePhaseAndReportsWhatItRemoved(t *testing.T) {
	remote := &scriptedRemote{outputs: map[string][]string{"destroy": {`NVKE_DESTROY_RESULT {"state":"removed","guest_reachable":true,"node_reset":true,"removed_files":["/var/lib/dante/nvke/dsx-sim-csc.kubeconfig"],"removed_routes":["10.44.0.0/15"]}`}}}
	result, err := testClient(remote).Destroy(context.Background(), destroyRequest())
	if err != nil {
		t.Fatal(err)
	}
	env := remote.calls[0]
	if env["PHASE"] != "destroy" || env["RESET_NODE"] != "true" || env["ENCRYPTION_KEY_PATH"] != "/var/lib/dante/nvke/dsx-sim-csc-etcd-encryption-key.json" {
		t.Fatalf("env = %v", env)
	}
	if result.State != "removed" || !result.GuestReachable || !result.NodeReset || result.Validation != "destroyed" || result.RemovedRoutes[0] != "10.44.0.0/15" {
		t.Fatalf("result = %+v", result)
	}
	remote = &scriptedRemote{errs: map[string][]error{"destroy": {errors.New("exit status 1")}}}
	if _, err := testClient(remote).Destroy(context.Background(), destroyRequest()); err == nil {
		t.Fatal("a failed destroy was reported as success")
	}
}
