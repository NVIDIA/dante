// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gopkg.in/yaml.v3"
)

func tenantImageManifest(manifest string, req TenantControlPlaneRequest) (string, error) {
	images := req.Images
	if err := validateTenantSecretNamespaces(req); err != nil {
		return "", err
	}
	if images.ControlPlaneRepository == "" && images.CoreDNSRepository == "" && images.CoreDNSTag == "" && images.KonnectivityServerRepository == "" && images.KonnectivityAgentRepository == "" && images.PullSecretName == "" {
		return manifest, nil
	}
	if (images.CoreDNSRepository == "") != (images.CoreDNSTag == "") {
		return "", fmt.Errorf("CoreDNS mirror requires both core_dns_repository and core_dns_tag")
	}
	validateRepository := func(repository, image, version string) error {
		if repository == "" {
			return nil
		}
		_, err := (cachetypes.Config{Repository: repository}).Resolve(image, image, version)
		return err
	}
	for _, entry := range [][3]string{{images.ControlPlaneRepository, "kube-apiserver", req.KubernetesVersion}, {images.CoreDNSRepository, "coredns", images.CoreDNSTag}} {
		if err := validateRepository(entry[0], entry[1], entry[2]); err != nil {
			return "", err
		}
	}
	for _, image := range []string{images.KonnectivityServerRepository, images.KonnectivityAgentRepository} {
		if image == "" {
			continue
		}
		repository, name, ok := strings.Cut(image, "/")
		if !ok {
			return "", fmt.Errorf("konnectivity mirror requires a full image repository without tag")
		}
		if err := validateRepository(repository, name, req.KonnectivityVersion); err != nil {
			return "", err
		}
	}
	if images.PullSecretName != "" && (!validKubernetesName(images.PullSecretName) || !validKubernetesName(tenantImageServiceAccount(req))) {
		return "", fmt.Errorf("invalid tenant image Secret or ServiceAccount name")
	}
	return transformManifest(manifest, func(doc *yaml.Node) error {
		deployment := mappingPath(doc, "spec", "controlPlane", "deployment")
		if images.ControlPlaneRepository != "" {
			setString(deployment, images.ControlPlaneRepository, "registrySettings", "registry")
		}
		if images.PullSecretName != "" {
			setString(deployment, tenantImageServiceAccount(req), "serviceAccountName")
		}
		if images.CoreDNSRepository != "" {
			setString(doc, images.CoreDNSRepository, "spec", "addons", "coreDNS", "imageRepository")
			setString(doc, images.CoreDNSTag, "spec", "addons", "coreDNS", "imageTag")
		}
		if images.KonnectivityServerRepository != "" {
			setString(doc, images.KonnectivityServerRepository, "spec", "addons", "konnectivity", "server", "image")
		}
		if images.KonnectivityAgentRepository != "" {
			setString(doc, images.KonnectivityAgentRepository, "spec", "addons", "konnectivity", "agent", "image")
		}
		return nil
	})
}

func setString(root *yaml.Node, value string, keys ...string) {
	leaf := mappingPath(root, keys...)
	*leaf = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func validKubernetesName(value string) bool {
	return len(value) <= 253 && regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`).MatchString(value)
}
func tenantImageServiceAccount(req TenantControlPlaneRequest) string {
	return "dante-" + req.Name + "-images"
}

func tenantBootstrapManifest(full string) (string, error) {
	return transformManifest(full, func(doc *yaml.Node) error {
		spec := mappingPath(doc, "spec")
		for i := 0; i+1 < len(spec.Content); i += 2 {
			if spec.Content[i].Value == "addons" {
				spec.Content = append(spec.Content[:i], spec.Content[i+2:]...)
				break
			}
		}
		return nil
	})
}

// prepareTenantImageCredentials keeps bootstrap independent of CoreDNS or a
// worker node. Credentials are supplied by an existing host namespace Secret.
func prepareTenantImageCredentials(client nico.Client, req TenantControlPlaneRequest, full string) error {
	if err := validateTenantSecretNamespaces(req); err != nil {
		return err
	}
	if req.Images.PullSecretName == "" {
		return nil
	}
	bootstrap, err := tenantBootstrapManifest(full)
	if err != nil {
		return err
	}
	namespaces, err := json.Marshal(req.Images.PullSecretNamespaces)
	if err != nil {
		return err
	}
	return client.RunScript(tenantImageCredentialsScript, map[string]string{
		"DANTE_TENANT_NAMESPACE": req.Namespace, "DANTE_TENANT_NAME": req.Name,
		"DANTE_IMAGE_SECRET": req.Images.PullSecretName, "DANTE_IMAGE_SERVICE_ACCOUNT": tenantImageServiceAccount(req),
		"DANTE_KUBECONFIG_SECRET": KubeconfigSecretName(req.Name), "DANTE_TCP_BOOTSTRAP": bootstrap,
		"DANTE_TCP_TIMEOUT":                fmt.Sprint(req.TimeoutSeconds),
		"DANTE_IMAGE_SECRET_NAMESPACES":    string(namespaces),
		"DANTE_IMAGE_REFLECTOR_SOURCE":     ReflectorSourceNamespace,
		"DANTE_IMAGE_REFLECTOR_NAMESPACES": ReflectorAutoNamespaces,
	})
}

var tenantImageCredentialsScript = `
set -euo pipefail
export KUBECONFIG="${KUBECONFIG:-/var/snap/microk8s/current/credentials/client.config}"
ns=${DANTE_TENANT_NAMESPACE}
secret=${DANTE_IMAGE_SECRET}
# No credential material is logged or placed in process arguments.
microk8s kubectl -n "$ns" get secret "$secret" -o json | python3 -c 'import json,sys; x=json.load(sys.stdin); assert x.get("type")=="kubernetes.io/dockerconfigjson" and x.get("data",{}).get(".dockerconfigjson"), "missing Docker registry credential"'
python3 - <<'PYSA' | microk8s kubectl apply -f - >/dev/null
import json,os
print(json.dumps({"apiVersion":"v1","kind":"ServiceAccount","metadata":{"name":os.environ["DANTE_IMAGE_SERVICE_ACCOUNT"],"namespace":os.environ["DANTE_TENANT_NAMESPACE"],"labels":{"app.kubernetes.io/managed-by":"dante"}},"imagePullSecrets":[{"name":os.environ["DANTE_IMAGE_SECRET"]}]}))
PYSA
# New control planes have no addons until credentials are installed in their
# API. An existing control plane retains its running addons throughout.
if [ -z "$(microk8s kubectl -n "$ns" get tenantcontrolplane "$DANTE_TENANT_NAME" --ignore-not-found -o name)" ]; then
 printf '%s' "$DANTE_TCP_BOOTSTRAP" | microk8s kubectl apply -f - >/dev/null
fi
umask 077
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
deadline=$(( $(date +%s) + DANTE_TCP_TIMEOUT ))
while :; do
 if microk8s kubectl -n "$ns" get secret "$DANTE_KUBECONFIG_SECRET" -o json > "$work/admin.json" 2>/dev/null; then
  python3 - "$work/admin.json" "$work/tenant.conf" <<'PYCONF'
import base64,json,sys
from pathlib import Path
obj=json.loads(Path(sys.argv[1]).read_text())
Path(sys.argv[2]).write_bytes(base64.b64decode(obj["data"]["admin.conf"],validate=True))
PYCONF
  if microk8s kubectl --kubeconfig "$work/tenant.conf" --request-timeout=5s get --raw /readyz >/dev/null 2>&1; then break; fi
 fi
 [ "$(date +%s)" -lt "$deadline" ] || { echo 'tenant API did not become available for image credential bootstrap' >&2; exit 1; }
 sleep 5
done
tk() { microk8s kubectl --kubeconfig "$work/tenant.conf" "$@"; }
if [ "${DANTE_IMAGE_SECRET_NAMESPACES:-null}" != null ] && [ "${DANTE_IMAGE_SECRET_NAMESPACES:-[]}" != '[]' ]; then
 DANTE_TENANT_KUBECONFIG="$work/tenant.conf" python3 - <<'PYNS'
` + tenantSecretNamespacesPython + `
PYNS
else
microk8s kubectl -n "$ns" get secret "$secret" -o json | python3 -c '
import json,sys
obj=json.load(sys.stdin)
obj={"apiVersion":"v1","kind":"Secret","type":obj["type"],"data":obj["data"],"metadata":{"name":obj["metadata"]["name"],"namespace":"kube-system","labels":{"app.kubernetes.io/managed-by":"dante"}}}
print(json.dumps(obj))
' | tk apply -f - >/dev/null
fi
# Both controller implementations preserve unrelated service-account fields.
# Seed the accounts before applying addons, so their first Pods inherit auth.
for account in coredns konnectivity-agent; do
 tk -n kube-system create serviceaccount "$account" --dry-run=client -o yaml | tk apply -f - >/dev/null
 tk -n kube-system get serviceaccount "$account" -o json > "$work/account.json"
 python3 - "$work/account.json" "$secret" <<'PYPATCH' > "$work/patch.json"
import json,sys
from pathlib import Path
obj=json.loads(Path(sys.argv[1]).read_text()); refs=obj.get("imagePullSecrets",[])
if not any(r.get("name")==sys.argv[2] for r in refs): refs.append({"name":sys.argv[2]})
print(json.dumps([{"op":"test","path":"/metadata/resourceVersion","value":obj["metadata"]["resourceVersion"]},{"op":"add","path":"/imagePullSecrets","value":refs}]))
PYPATCH
 tk -n kube-system patch serviceaccount "$account" --type=json --patch-file "$work/patch.json" >/dev/null
done
echo 'tenant image credentials ready; enabling addons can now proceed'
`
