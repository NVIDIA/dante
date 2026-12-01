# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import sys
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "assets/mirage"))
import prepare_simulated_nodes as workers


class WorkerDNSTests(unittest.TestCase):
    def setUp(self):
        self.objects = {}
        self.services = []
        for service, component, addr, port, protocol in [
                ("nico-api-external", "api", "10.0.0.1", 443, "TCP"),
                ("nico-pxe-external-80", "pxe", "10.0.0.2", 80, "TCP"),
                ("nico-ntp-external-0", "ntp", "10.0.0.3", 123, "UDP"),
                ("nico-ntp-external-1", "ntp", "10.0.0.4", 123, "UDP")]:
            self.services.append({"metadata": {"name": service},
                                  "spec": {"ports": [{"port": port, "protocol": protocol}],
                                           "selector": {"app.kubernetes.io/name": "nico-"+component}},
                                  "status": {"loadBalancer": {"ingress": [{"ip": addr}]}}})

    def get(self, kube, kind, name=None):
        if kube == ["core"]:
            self.assertEqual(kind, "services")
            return self.services
        return self.objects.get((tuple(kube), kind.lower(), name))

    def apply(self, kube, op, *args, body):
        key = (tuple(kube), body["kind"].lower(), body["metadata"]["name"])
        prior = self.objects.get(key)
        self.assertEqual(op, "replace" if prior else "create")
        if prior:
            self.assertEqual(body["metadata"]["resourceVersion"], prior["metadata"]["resourceVersion"])
        self.objects[key] = deepcopy(body)
        self.objects[key]["metadata"]["resourceVersion"] = "1" if not prior else "2"

    def test_reconciles_stock_service_addresses_and_refuses_foreign_record(self):
        with patch.object(workers, "get", self.get), patch.object(workers, "call", self.apply):
            for _ in range(2):
                workers.prepare_worker_dns(["core"], ["tenant"], "workshop")
            namespace = ("tenant", "-n", "forge")
            for name, end, ips in [("api", "forge", ["10.0.0.1"]), ("pxe", "pxe", ["10.0.0.2"]),
                                   ("ntp", "ntp", ["10.0.0.3", "10.0.0.4"])]:
                service = self.objects[(namespace, "service", "carbide-"+name)]
                self.assertEqual(service["spec"]["clusterIP"], "None")
                addresses = self.objects[(namespace, "endpointslice", "workshop-"+end)]
                self.assertEqual(addresses["metadata"]["labels"]["kubernetes.io/service-name"], "carbide-"+name)
                self.assertEqual([e["addresses"][0] for e in addresses["endpoints"]], ips)
            service = self.objects[(namespace, "service", "carbide-api")]
            service["metadata"]["labels"][workers.OWNER] = "another-fleet"
            with self.assertRaisesRegex(ValueError, "foreign Service/carbide-api"):
                workers.prepare_worker_dns(["core"], ["tenant"], "workshop")
