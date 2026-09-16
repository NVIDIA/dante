# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import json
import os
import subprocess

import requests


def kube(*args, **kwargs):
    return subprocess.run(["microk8s", "kubectl", *args], check=True, **kwargs)


keycloak_ip = kube("-n", "nico-rest", "get", "svc", "keycloak", "-o",
                   "jsonpath={.spec.clusterIP}", capture_output=True, text=True).stdout
base = f"http://{keycloak_ip}:8082"
response = requests.post(f"{base}/realms/master/protocol/openid-connect/token", data={
    "grant_type": "password", "client_id": "admin-cli", "username": "admin",
    "password": os.environ["KEYCLOAK_ADMIN_PASSWORD"]
}, timeout=20)
response.raise_for_status()
admin = requests.Session()
admin.headers["Authorization"] = f"Bearer {response.json()['access_token']}"
realm_url = f"{base}/admin/realms/event-bus"


def kc(method, path, **kwargs):
    response = admin.request(method, realm_url + path, timeout=20, **kwargs)
    response.raise_for_status()
    return response


clients = kc("GET", "/clients", params={"clientId": "testwave-spark-qa"}).json()
if not clients:
    kc("POST", "/clients", json={"clientId": "testwave-spark-qa", "enabled": True,
        "protocol": "openid-connect", "publicClient": False, "serviceAccountsEnabled": True,
        "standardFlowEnabled": False, "directAccessGrantsEnabled": False})
    clients = kc("GET", "/clients", params={"clientId": "testwave-spark-qa"}).json()
assert len(clients) == 1
client_id = clients[0]["id"]
scopes = {scope["name"]: scope["id"] for scope in kc("GET", "/client-scopes").json()}
for name in ("nvll_operator_user_rw", "nvll_launch_instance", "nvll_describe_instance", "nvll_terminate_instance"):
    if name not in scopes:
        kc("POST", "/client-scopes", json={"name": name, "protocol": "openid-connect",
            "attributes": {"include.in.token.scope": "true"}})
        scopes = {scope["name"]: scope["id"] for scope in kc("GET", "/client-scopes").json()}
    kc("PUT", f"/clients/{client_id}/optional-client-scopes/{scopes[name]}")
secret = kc("GET", f"/clients/{client_id}/client-secret").json()["value"]
qa_secret = {"apiVersion": "v1", "kind": "Secret", "metadata": {
    "name": "vmaas-qa-credentials", "namespace": "spark-qa"}, "type": "Opaque",
    "stringData": {"VMAAS_STARFLEET_SERVICE_CLIENT_ID": "testwave-spark-qa",
                   "VMAAS_STARFLEET_SERVICE_CLIENT_SECRET": secret}}
kube("apply", "-f", "-", input=json.dumps({"apiVersion": "v1", "kind": "Namespace",
     "metadata": {"name": "spark-qa"}}), text=True)
kube("apply", "-f", "-", input=json.dumps(qa_secret), text=True, capture_output=True)
print("PASS: dedicated QA client and Kubernetes credential secret configured; no credentials printed")

kube("apply", "-f", "-", input=json.dumps({
    "apiVersion": "v1",
    "kind": "ServiceAccount",
    "metadata": {"name": "nico-qa", "namespace": "spark-qa"},
}), text=True, capture_output=True)
kube("apply", "-f", "-", input=json.dumps({
    "apiVersion": "rbac.authorization.k8s.io/v1",
    "kind": "Role",
    "metadata": {"name": "nico-qa-admin-cli", "namespace": "nico-system"},
    "rules": [
        {"apiGroups": [""], "resources": ["pods"], "verbs": ["get", "list"]},
        {"apiGroups": [""], "resources": ["pods/exec"], "verbs": ["create"]},
    ],
}), text=True, capture_output=True)
kube("apply", "-f", "-", input=json.dumps({
    "apiVersion": "rbac.authorization.k8s.io/v1",
    "kind": "RoleBinding",
    "metadata": {"name": "nico-qa-admin-cli", "namespace": "nico-system"},
    "subjects": [{
        "kind": "ServiceAccount", "name": "nico-qa", "namespace": "spark-qa",
    }],
    "roleRef": {
        "apiGroup": "rbac.authorization.k8s.io",
        "kind": "Role",
        "name": "nico-qa-admin-cli",
    },
}), text=True, capture_output=True)
print("PASS: Nico QA service account can exec the deployed admin CLI")

response = admin.get(f"{base}/admin/realms/nico/clients", params={"clientId": "ncx-service"}, timeout=20)
response.raise_for_status()
nico_clients = response.json()
assert len(nico_clients) == 1
response = admin.get(f"{base}/admin/realms/nico/clients/{nico_clients[0]['id']}/client-secret", timeout=20)
response.raise_for_status()
kube("apply", "-f", "-", input=json.dumps({"apiVersion": "v1", "kind": "Secret",
    "metadata": {"name": "nico-qa-credentials", "namespace": "spark-qa"}, "type": "Opaque",
    "stringData": {"NICO_CLIENT_ID": "ncx-service", "NICO_CLIENT_SECRET": response.json()["value"]}}),
    text=True, capture_output=True)
print("PASS: existing Nico CLI client supplied to QA; Nico authentication unchanged")

tenant_ip = kube("-n", "launchlayer-csc", "get", "svc", "tenant-mgmt", "-o",
                "jsonpath={.spec.clusterIP}", capture_output=True, text=True).stdout
tenant_url = f"http://{tenant_ip}:8080/v1/tenants"
response = requests.get(tenant_url, timeout=20)
response.raise_for_status()
tenants = response.json()["data"]
if not any(tenant["org_id"] == "vmaasqa1" for tenant in tenants):
    response = requests.post(tenant_url, json={"org_id": "vmaasqa1", "org_name": "SP15 TestWave QA",
        "enabled": True, "host_os_image": "rocky:10.2", "max_ib_partitions": 0,
        "max_storage_size_gb": 1, "role_mapping": {"group_or_role": "GROUP",
            "nvll_org_admin": "nvll_org_admin", "nvll_org_user_rw": "nvll_org_user_rw",
            "nvll_org_user_ro": "nvll_org_user_ro"},
        "max_instance_grant": [{"instance_types": ["spark-arm"], "max_allocated": 1}]}, timeout=20)
    if not response.ok:
        print(response.status_code, response.text)
    response.raise_for_status()
print("PASS: QA tenant exists through Launch Layer API; existing ncx tenant unchanged")
