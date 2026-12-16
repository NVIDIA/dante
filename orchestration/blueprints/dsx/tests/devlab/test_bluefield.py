# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import yaml

IMAGE = Path(__file__).resolve().parents[2] / "devlab/container/rack/dpu-os"


def load(name):
    spec = importlib.util.spec_from_file_location(name, IMAGE / (name + ".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class BlueFieldTests(unittest.TestCase):
    def test_ovs_adapter_preserves_profile_and_rejects_unknown_uplink(self):
        launcher = load("start-provisioner")
        lines = ["ovs-appctl --timeout 15 dpctl/del-dp system@ovs-system || true"]
        for setting in ("doca-init=true", "dpdk-max-memzones=50000", "hw-offload=true", "pmd-quiet-idle=true"):
            lines.append("_ovs-vsctl set Open_vSwitch . other_config:" + setting)
        for bridge in ("br-sfc", "br-hbn"):
            lines.extend([f"_ovs-vsctl set bridge {bridge} datapath_type=netdev",
                          f"_ovs-vsctl set bridge {bridge} fail_mode=secure"])
        lines.extend(["_ovs-vsctl --may-exist add-port br-sfc p0 -- set Interface p0 type=dpdk mtu_request=9216",
                      "_ovs-vsctl set Port p0 external_ids:dpf-type=physical"])
        raw = "\n".join(lines)
        script = launcher.software_ovs(raw)
        self.assertIn("set Interface p0 type=system mtu_request=9216", script)
        self.assertIn("set bridge br-sfc fail_mode=secure", script)
        self.assertIn(lines[-1], script)
        self.assertNotIn("dpctl/del-dp", script)
        self.assertNotIn("hw-offload=true", script)
        with self.assertRaisesRegex(ValueError, "differs from the supported BFB"):
            launcher.software_ovs(raw.replace("type=dpdk", "type=custom"))

    def test_local_flavor_preserves_other_parameters_and_source(self):
        launcher = load("start-provisioner")
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory, "dpuflavor.yaml")
            target = Path(directory, "incus-flavor.yaml")
            incoming = {"kind": "DPUFlavor", "metadata": {"name": "gb200", "uid": "original"},
                        "spec": {"grub": {"kernelParameters": ["hugepages=3072", "fixrttc", "audit=1"]},
                                 "nvconfig": [{"parameters": ["NUM_OF_PF=1"]}], "ovs": {"rawConfigScript": "conf"}}}
            source.write_text(yaml.safe_dump(incoming))
            args = ["--dpuflavor=" + str(source), "--dpu-uid=original"]
            self.assertEqual(launcher.container_flavor(args, source, target),
                             ["--dpuflavor=" + str(target), args[1]])
            self.assertEqual(yaml.safe_load(source.read_bytes()), incoming)
            incoming["metadata"] = {"name": "devlab-incus-gb200"}
            incoming["spec"]["grub"]["kernelParameters"] = ["audit=1"]
            self.assertEqual(yaml.safe_load(target.read_bytes()), incoming)
            with self.assertRaises(ValueError):
                launcher.container_flavor([*args, args[0]], source, target)

    def test_software_flavor_keeps_the_dpf_generated_argument(self):
        launcher = load("start-provisioner")
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory, "dpuflavor.yaml")
            target = source.with_name("incus-flavor.yaml")
            source.write_text(yaml.safe_dump({"kind": "DPUFlavor", "metadata": {"name": "software", "uid": "original"},
                                              "spec": {"grub": {}, "ovs": {"rawConfigScript": "ip link show p0"}}}))
            args = ["--dpuflavor=" + str(source)]
            self.assertEqual(launcher.container_flavor(args, source, target), args)
            self.assertFalse(target.exists())

    def test_inventory_uses_authored_pci_path_and_ids(self):
        adapter = load("bluefield")
        pci = {"path": "/devices/pci0000:00/0000:00:02.0/0000:42:00.1", "numa_node": 1,
               "vendor": "15b3", "device": "0xa2dc"}
        record = {"role": "dpu-os", "device": {"type": "bluefield-dpu",
                  "hardware_identity": [{"kind": "system", "serial_number": "tray3"}],
                  "dmi": {"product_name": "BlueField-3"}, "hardware": {"nics": [{"interface": "host", "pci": pci}]}}}
        serial, ports = adapter.topology(record)
        self.assertEqual(serial, "tray3")
        port = ports["0000:42:00.1"]
        self.assertEqual((port["port"], port["vendor"], port["device"], port["numa_node"]),
                         ("p0", "0x15b3", "0xa2dc", 1))

    def test_nvconfig_rejects_partial_writes_and_keeps_current(self):
        adapter = load("bluefield")
        bdf = "0000:03:00.0"
        with tempfile.TemporaryDirectory() as tmp, patch.object(adapter, "RUNTIME", Path(tmp)), \
                patch.object(adapter, "STATE", Path(tmp)):
            Path(tmp, "ports.json").write_text(json.dumps({bdf: {}}))
            path = Path(tmp, bdf + ".json")
            path.write_text(json.dumps({"default": adapter.DEFAULT, "current": adapter.DEFAULT,
                                        "next_boot": adapter.DEFAULT, "serial": "tray3", "boot": "one"}))
            adapter.register(bdf, ["-y", "--with_default", "set", "PF_TOTAL_SF=128"])
            prior = path.read_bytes()
            self.assertEqual(json.loads(prior)["next_boot"]["PF_TOTAL_SF"], "128")
            self.assertEqual(json.loads(prior)["current"]["PF_TOTAL_SF"], "0")
            for args in (["set", "PF_TOTAL_SF=64", "BOGUS=1"], ["set", "SRIOV_EN=2"], ["reset", "x"]):
                with self.assertRaises(ValueError):
                    adapter.register(bdf, args)
                self.assertEqual(path.read_bytes(), prior)
            adapter.register(bdf, ["-y", "reset"])
            self.assertEqual(json.loads(path.read_bytes())["next_boot"], adapter.DEFAULT)
