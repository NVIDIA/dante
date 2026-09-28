// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"os/exec"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestKamajiValuesRenderFromPins(t *testing.T) {
	values, err := kamajiValues(KamajiRequest{}.withDefaults())
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(values, "DANTE_"))
	assert.Assert(t, strings.Contains(values, "repository: "+KamajiImageRepo))
	assert.Assert(t, strings.Contains(values, "tag: "+KamajiImageTag))
	assert.Assert(t, strings.Contains(values, "tag: "+KamajiCfsslTag))
	assert.Assert(t, strings.Contains(values, "storageClassName: local-path"))
	assert.Assert(t, strings.Contains(values, "name: "+KamajiDataStore))
	// The chart's 100Mi default limit OOM-kills the operator; dsx-sbom and
	// dante both remove the limits.
	assert.Assert(t, strings.Contains(values, "\nresources: null\n"))
	// No control-plane affinity in the rendered values (comments excepted):
	// a single-node MicroK8s lab has no such label.
	for _, line := range strings.Split(values, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		assert.Assert(t, !strings.Contains(line, "node-role.kubernetes.io"), line)
	}
}

func TestRenderPrefersLongestPlaceholder(t *testing.T) {
	for i := 0; i < 50; i++ { // map order is random; must be stable every time
		out, err := render("a: DANTE_TENANT_NAME\nb: DANTE_TENANT_NAMESPACE\n",
			map[string]string{"DANTE_TENANT_NAME": "tenant", "DANTE_TENANT_NAMESPACE": "ns"})
		assert.NilError(t, err)
		assert.Equal(t, out, "a: tenant\nb: ns\n")
	}
}

func TestRenderRefusesUnrenderedPlaceholder(t *testing.T) {
	_, err := render("a: DANTE_MISSING_KEY\n", map[string]string{"DANTE_OTHER": "x"})
	assert.ErrorContains(t, err, "DANTE_MISSING_KEY")
}

func TestTenantControlPlaneManifestPinnedAddress(t *testing.T) {
	manifest, err := tenantControlPlaneManifest(TenantControlPlaneRequest{TenantAPIIP: "192.0.2.10", Replicas: 3})
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(manifest, "DANTE_"))
	assert.Assert(t, strings.Contains(manifest, `metallb.universe.tf/loadBalancerIPs: "192.0.2.10"`))
	assert.Assert(t, strings.Contains(manifest, "address: 192.0.2.10"))
	assert.Assert(t, strings.Contains(manifest, "certSANs:\n      - 192.0.2.10"))
	assert.Assert(t, strings.Contains(manifest, "replicas: 3"))
	assert.Assert(t, strings.Contains(manifest, "version: "+DefaultKubernetesVersion))
	assert.Assert(t, strings.Contains(manifest, "serviceCidr: "+DefaultServiceCIDR))
	assert.Assert(t, strings.Contains(manifest, "podCidr: "+DefaultPodCIDR))
	assert.Assert(t, strings.Contains(manifest, "dataStore: "+KamajiDataStore))
	assert.Assert(t, strings.Contains(manifest, "namespace: "+DefaultTenantNamespace))
	// Bootstrap-chart shape kept: konnectivity DaemonSet agent on hostNetwork.
	assert.Assert(t, strings.Contains(manifest, "mode: DaemonSet"))
	assert.Assert(t, strings.Contains(manifest, "hostNetwork: true"))
}

func TestTenantControlPlaneManifestDynamicAddress(t *testing.T) {
	manifest, err := tenantControlPlaneManifest(TenantControlPlaneRequest{})
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(manifest, "DANTE_"))
	assert.Assert(t, strings.Contains(manifest, "annotations:\n          {}"))
	assert.Assert(t, !strings.Contains(manifest, "address:"))
	assert.Assert(t, strings.Contains(manifest, "certSANs:\n      []"))
	assert.Assert(t, strings.Contains(manifest, "replicas: 1"))
}

func TestTenantControlPlaneManifestRejectsBadIP(t *testing.T) {
	_, err := tenantControlPlaneManifest(TenantControlPlaneRequest{TenantAPIIP: "not-an-ip"})
	assert.ErrorContains(t, err, "not an IP address")
}

func TestScriptsParse(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	for name, script := range map[string]string{
		"sriovDevicePlugin":  installTenantSRIOVScript,
		"kamajiReady":        kamajiReadyScript,
		"tenantResources":    tenantResourcesScript,
		"tenantControlPlane": tenantControlPlaneScript,
		"mirrorKubeconfig":   mirrorKubeconfigScript,
		"validateBootstrap":  validateBootstrapScript,
	} {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, "%s: %s", name, string(out))
	}
}

func TestScriptContracts(t *testing.T) {
	// Readiness markers the Go side parses.
	assert.Assert(t, strings.Contains(tenantControlPlaneScript, "echo \"DANTE_TCP_ENDPOINT=${endpoint}\""))
	assert.Assert(t, strings.Contains(tenantControlPlaneScript, "echo \"DANTE_TCP_KUBECONFIG_SECRET=${secret}\""))
	// deploy-kamaji does not trust a completed rollout alone.
	assert.Assert(t, strings.Contains(kamajiReadyScript, "restartCount"))
	// Every wait has a bounded failure with diagnostics.
	for _, script := range []string{kamajiReadyScript, tenantControlPlaneScript, tenantResourcesScript} {
		assert.Assert(t, strings.Contains(script, "POSTCONDITION FAILED"))
	}
	// The mirror keeps every kubeconfig key and records provenance.
	assert.Assert(t, strings.Contains(mirrorKubeconfigScript, `"data": data`))
	assert.Assert(t, strings.Contains(mirrorKubeconfigScript, "dante.nvidia.com/mirrored-from"))
	// Pull secret has the NGC shape.
	assert.Assert(t, strings.Contains(tenantResourcesScript, "--docker-username='$oauthtoken'"))
	assert.Assert(t, strings.Contains(tenantResourcesScript, "--docker-server=nvcr.io"))
	assert.Equal(t, KubeconfigSecretName(DefaultTenantName), "tenant-admin-kubeconfig")
	assert.Equal(t, markerValue("x\nDANTE_TCP_ENDPOINT=10.0.0.1:6443\n", "DANTE_TCP_ENDPOINT"), "10.0.0.1:6443")
}

func TestTenantSDNValuesRender(t *testing.T) {
	req := TenantSDNRequest{}.withDefaults()
	ovn, err := ovnKubernetesValues(req, "https://192.0.2.10:6443")
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(ovn, "DANTE_"))
	assert.Assert(t, strings.Contains(ovn, "k8sAPIServer: https://192.0.2.10:6443"))
	assert.Assert(t, strings.Contains(ovn, "podNetwork: "+DefaultPodNetwork))
	assert.Assert(t, strings.Contains(ovn, "serviceNetwork: "+DefaultServiceCIDR))
	assert.Assert(t, strings.Contains(ovn, "corednsClusterIP: "+DefaultCoreDNSClusterIP))
	assert.Assert(t, strings.Contains(ovn, "mtu: 1392"))
	assert.Assert(t, strings.Contains(ovn, "clusterDefaultNad: "+ClusterDefaultNAD))
	// A Kamaji tenant has no control-plane nodes: the profile's affinity
	// must be removed or ovnkube-control-plane never schedules.
	assert.Assert(t, strings.Contains(ovn, "key: kubernetes.io/os"))
	for _, line := range strings.Split(ovn, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		assert.Assert(t, !strings.Contains(line, "NGN-MASTER") && !strings.Contains(line, "control-plane\n"), line)
	}
	assert.Assert(t, strings.Contains(ovn, "replicas: 1"))
	_, err = ovnKubernetesValues(req, "192.0.2.10:6443")
	assert.ErrorContains(t, err, "not an https URL")

	multus, err := render(multusValuesTemplate, map[string]string{
		"DANTE_IMAGE_REPOSITORY_PREFIX": VMaaSImageRepositoryPrefix, "DANTE_PULL_SECRET_NAME": PullSecretName,
		"DANTE_MULTUS_NAMESPACE": MultusNamespace, "DANTE_MULTUS_IMAGE_TAG": MultusImageTag, "DANTE_CLUSTER_DEFAULT_NAD": ClusterDefaultNAD,
	})
	assert.NilError(t, err)
	// multus and ovn-kubernetes must agree on the default-network NAD.
	assert.Assert(t, strings.Contains(multus, "clusterDefaultNad: "+ClusterDefaultNAD))
	assert.Assert(t, strings.Contains(multus, "repository: "+VMaaSImageRepositoryPrefix+"/multus-cni"))
	assert.Assert(t, strings.Contains(multus, "imagePullSecretName: "+PullSecretName))

	frr, err := render(frrK8sValuesTemplate, map[string]string{
		"DANTE_IMAGE_REPOSITORY_PREFIX": VMaaSImageRepositoryPrefix, "DANTE_PULL_SECRET_NAME": PullSecretName,
	})
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(frr, "repository: "+VMaaSImageRepositoryPrefix+"/frr\n"))
	assert.Assert(t, strings.Contains(frr, "create: true"))
}

func TestTenantScriptsParse(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	for name, script := range map[string]string{
		"tenantKubeconfigAndNamespaces": tenantKubeconfigAndNamespacesScript,
		"submitWorker":                  submitWorkerScript,
		"waitWorker":                    waitWorkerScript,
		"workerStatus":                  workerStatusScript,
		"validateTenant":                validateTenantScript,
		"frrCRDPresent":                 frrCRDPresentScript,
	} {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, "%s: %s", name, string(out))
	}
	// Every wait has a bounded failure with diagnostics, and the tenant-side
	// scripts never assume a standalone kubectl binary.
	for name, script := range map[string]string{
		"tenantKubeconfigAndNamespaces": tenantKubeconfigAndNamespacesScript,
		"submitWorker":                  submitWorkerScript,
		"waitWorker":                    waitWorkerScript,
		"validateTenant":                validateTenantScript,
		"validateBootstrap":             validateBootstrapScript,
	} {
		assert.Assert(t, strings.Contains(script, kubectlFallback), name)
	}
	assert.Assert(t, strings.Contains(waitWorkerScript, "POSTCONDITION FAILED: worker not RUNNING+Ready"))
	assert.Assert(t, strings.Contains(submitWorkerScript, `"compute-form"`) == false)
	// The request keeps the shape compute-api v1.1.34 accepts (owner,
	// security_groups, BEST_EFFORT) and only ever asks for one node.
	assert.Assert(t, strings.Contains(submitWorkerScript, `"num_instances": 1`))
	assert.Assert(t, strings.Contains(submitWorkerScript, `"fulfillment_strategy": "BEST_EFFORT"`))
	assert.Assert(t, strings.Contains(tenantKubeconfigAndNamespacesScript, "echo \"DANTE_TENANT_API_SERVER=${server}\""))
}

// On a MicroK8s host `kubectl` is usually a wrapper for `microk8s kubectl`,
// which ignores the KUBECONFIG variable (seen live: an exported KUBECONFIG
// pointed every call at the host cluster). Tenant access must always pass
// --kubeconfig explicitly, to helm as well as kubectl.
func TestTenantAccessAlwaysPassesKubeconfigFlag(t *testing.T) {
	for name, script := range map[string]string{
		"tenantKubeconfigAndNamespaces": tenantKubeconfigAndNamespacesScript,
		"submitWorker":                  submitWorkerScript,
		"waitWorker":                    waitWorkerScript,
		"workerStatus":                  workerStatusScript,
		"validateTenant":                validateTenantScript,
	} {
		assert.Assert(t, !strings.Contains(script, `export KUBECONFIG="$target"`), name)
		assert.Assert(t, !strings.Contains(script, "export KUBECONFIG="+tenantKubeconfigExpr), name)
		assert.Assert(t, strings.Contains(script, `kubectl --kubeconfig "$`), name)
	}
	script, _ := releaseScript(release{name: "x", namespace: "ns", chartRef: "repo/x", version: "1", tenant: true, noWait: true})
	assert.Assert(t, strings.Contains(script, `helm '--kubeconfig' ${tenant_kubeconfig} 'upgrade' '--install'`), script)
	assert.Assert(t, strings.Contains(script, `helm --kubeconfig ${tenant_kubeconfig} status`), script)
	assert.Assert(t, !strings.Contains(script, "'--install' '--namespace' 'ns' '--create-namespace' '--version' '1' '--wait'"), script)
	host, _ := releaseScript(release{name: "x", namespace: "ns", chartRef: "repo/x", version: "1"})
	assert.Assert(t, strings.Contains(host, "'--install' 'ns' 'x'") || strings.Contains(host, "'--version' '1' '--wait'"), host)
	assert.Assert(t, !strings.Contains(host, "tenant_kubeconfig"), host)
}

func TestJumpServerManifest(t *testing.T) {
	manifest, err := jumpServerManifest(JumpServerRequest{TenantNamespace: DefaultTenantNamespace, TenantName: DefaultTenantName})
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(manifest, "DANTE_"))
	assert.Assert(t, strings.Contains(manifest, "namespace: "+DefaultTenantNamespace))
	assert.Assert(t, strings.Contains(manifest, "secretName: tenant-admin-kubeconfig"))
	// In-cluster endpoint: the pod runs in the host cluster next to Kamaji.
	assert.Assert(t, strings.Contains(manifest, "subPath: admin.svc"))
	assert.Assert(t, strings.Contains(manifest, "image: "+JumpServerImage))
	out, err := exec.Command("bash", "-n", "-c", jumpServerScript).CombinedOutput()
	assert.NilError(t, err, string(out))
}

func TestVirtualizationAssets(t *testing.T) {
	cr, err := render(kubevirtCRTemplate, map[string]string{"DANTE_PULL_SECRET_NAME": PullSecretName, "DANTE_KUBEVIRT_USE_EMULATION": "true"})
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(cr, "useEmulation: true"))
	assert.Assert(t, strings.Contains(cr, "- name: "+PullSecretName))
	assert.Assert(t, !strings.Contains(cr, "ngc-ncp-registry-creds"))
	// The dsx build of KubeVirt, arm64 default, l2bridge binding: unchanged from ytl.
	assert.Assert(t, strings.Contains(cr, "productVersion: \"1.7.3-dsx-kubevirt-aie-8f18b96b\""))
	assert.Assert(t, strings.Contains(cr, "defaultArchitecture: arm64"))
	assert.Equal(t, strings.Count(kubevirtOperatorManifest, "- name: DANTE_PULL_SECRET_NAME"), 1, "one pull secret entry: duplicates are rejected by server-side apply (seen live)")
	assert.Equal(t, strings.Count(cr, "- name: "+PullSecretName), 1)
	assert.Assert(t, strings.Contains(kubevirtOperatorManifest, "virt-operator:1-7-3-dsx-kubevirt-aie-8f18b96b"))
	assert.Assert(t, len(kubevirtCRDManifest) > 128*1024, "the CRD is the reason manifests are staged as files")
	assert.Assert(t, strings.Contains(cdiOperatorManifest, "cdi-operator:v1.63.0"))
	assert.Assert(t, strings.Contains(longhornValues, "defaultClassReplicaCount: 1"))
	assert.Assert(t, strings.Contains(longhornValues, "jobEnabled: false"), "ytl-dev2 preUpgradeChecker override")
	for _, k := range []string{"attacherReplicaCount: 1", "provisionerReplicaCount: 1", "resizerReplicaCount: 1", "snapshotterReplicaCount: 1", "replicas: 1"} {
		assert.Assert(t, strings.Contains(longhornLabValues, k), k)
	}
	assert.Assert(t, strings.Contains(gpuOperatorValues, "sandboxWorkloads:"))
	for name, script := range map[string]string{"kubevirtCDI": kubevirtCDIScript, "gpuOperatorResources": gpuOperatorResourcesScript, "deprovision": deprovisionScript, "longhornSizing": longhornSizingScript} {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, "%s: %s", name, string(out))
		assert.Assert(t, strings.Contains(script, `kubectl --kubeconfig "$`), name)
		assert.Assert(t, !strings.Contains(script, "printf '%s' \"${DANTE_KUBEVIRT"), name)
	}
	assert.Assert(t, strings.Contains(kubevirtCDIScript, "--server-side"))
	script, _ := releaseScript(release{name: "longhorn", namespace: "ns", chartRef: "longhorn/longhorn", version: "1.7.2", repo: helmRepo{name: "longhorn", url: "https://charts.longhorn.io"}, tenant: true})
	assert.Assert(t, strings.Contains(script, "helm repo add 'longhorn' 'https://charts.longhorn.io' --force-update"), script)
}

func TestHostQEMUContracts(t *testing.T) {
	// The pinned release must be one with KVM EL2 (nested) support: 10.1.0+.
	assert.Assert(t, strings.HasPrefix(HostQEMUVersion, "10.") && HostQEMUVersion >= "10.1.0", HostQEMUVersion)
	assert.Equal(t, len(HostQEMUSHA256), 64)
	assert.Assert(t, !strings.Contains(HostQEMUSHA256, "PLACEHOLDER"))
	for name, script := range map[string]string{"build": hostQEMUScript, "probe": hostQEMUProbeScript, "drop-in": hostQEMUDropInScript, "firmware": hostFirmwareScript} {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, "%s: %s", name, string(out))
	}
	// The digest is verified before anything is extracted or built, the
	// build never touches the distro QEMU, and the probe checks both
	// virtualization=on and KVM before reporting success.
	assert.Assert(t, strings.Index(hostQEMUScript, "sha256sum") < strings.Index(hostQEMUScript, "tar -C"))
	assert.Assert(t, !strings.Contains(hostQEMUScript, "apt-get remove") && !strings.Contains(hostQEMUScript, "/usr/bin/qemu"))
	assert.Assert(t, strings.Contains(hostQEMUProbeScript, `^[[:space:]]*virtualization=`))
	assert.Assert(t, strings.Contains(hostQEMUProbeScript, "-accel help"))
	assert.Assert(t, strings.Contains(hostQEMUScript, "--target-list=aarch64-softmmu"))
	// The drop-in is marker-guarded, reloaded but never restarted, and
	// names the variable the vm tool reads (src/vm EnvQEMUSystemAArch64).
	assert.Equal(t, HostQEMUEnvironmentVariable, "VM_QEMU_SYSTEM_AARCH64")
	assert.Assert(t, strings.Contains(hostQEMUDropInScript, "systemctl --user daemon-reload"))
	// The daemon is restarted only when no guest is running (fresh bring-up).
	assert.Assert(t, strings.Index(hostQEMUDropInScript, `[ "${running}" -eq 0 ]`) < strings.Index(hostQEMUDropInScript, "systemctl --user restart vm-daemon.service"))
	assert.Assert(t, strings.Contains(hostQEMUDropInScript, "guest(s) running; the vm daemon keeps the current QEMU"))
	assert.Assert(t, strings.Contains(hostQEMUDropInScript, "refusing unmanaged drop-in"))
	assert.Assert(t, strings.Contains(hostQEMUDropInScript, "DANTE_QEMU_DROPIN_PATH="))
	// The nested-virt firmware is digest-verified before extraction, extracted
	// (never dpkg -i), and exposed at the path the host manifests use.
	assert.Equal(t, len(HostFirmwareSHA256), 64)
	assert.Assert(t, strings.Index(hostFirmwareScript, "sha256sum") < strings.Index(hostFirmwareScript, "dpkg-deb -x"))
	assert.Assert(t, !strings.Contains(hostFirmwareScript, "dpkg -i") && !strings.Contains(hostFirmwareScript, "apt-get"))
	assert.Equal(t, HostFirmwarePath, "/opt/qemu-efi-aarch64/QEMU_EFI.fd")
	_, firmwareErr := InstallHostQEMU(nico.NewClient(""), HostQEMURequest{FirmwareVersion: "2026.05-2ubuntu2"})
	assert.ErrorContains(t, firmwareErr, "SHA-256 is required")
	// Unpinned versions are refused without a digest.
	_, err := InstallHostQEMU(nico.NewClient(""), HostQEMURequest{Version: "10.1.5"})
	assert.ErrorContains(t, err, "SHA-256 is required")
	_, err = InstallHostQEMU(nico.NewClient(""), HostQEMURequest{Version: "latest"})
	assert.ErrorContains(t, err, "not X.Y.Z")
}

func TestVMScriptsParse(t *testing.T) {
	for name, script := range map[string]string{"vm-image": vmImageScript, "provision-vm": provisionVMScript, "vm-report": vmReportScript} {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, "%s: %s", name, string(out))
	}
	// A missing image is created, never waited on: the 404 must map to absent.
	assert.Assert(t, strings.Contains(vmImageScript, "404) echo absent"))
	// A "ready" image is trusted only while its Longhorn volume still has a
	// live replica; a lost one is deleted and imported again, never adopted
	// (the clone from it would hang on FailedAttachVolume).
	assert.Assert(t, strings.Contains(vmImageScript, `backing="$(image_backing_state)"`))
	assert.Assert(t, strings.Contains(vmImageScript, `-X DELETE "$api/v1/vm-images/${DANTE_IMAGE_NAME}"`))
	assert.Assert(t, strings.Contains(vmImageScript, `.status.referenceCount`))
	// The VM request is shown before it is sent, with the key elided.
	assert.Assert(t, strings.Contains(provisionVMScript, `echo "POST $compute_api/v1/requests:`))
	// The wait fails fast when the root-disk clone cannot attach the golden
	// image instead of running out the timeout.
	assert.Assert(t, strings.Contains(provisionVMScript, `blocker="$(clone_blocker)"`))
	assert.Assert(t, strings.Contains(provisionVMScript, "reason=FailedAttachVolume"))
}
