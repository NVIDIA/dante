// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The site credential of the test: 64 hexadecimal characters, as stage_credentials requires.
const healthSitePassword = "5e1fc0de5e1fc0de5e1fc0de5e1fc0de5e1fc0de5e1fc0de5e1fc0de5e1fc0de"

// healthBMCCurl models the site's ten BMCs for curl, as the outer host reaches them. Each BMC keeps its password in a
// JSON file under $FAKE_BMC_STATE, and every request is appended to $FAKE_BMC_LOG as "METHOD BMC-ADDRESS PATH". A
// request without a credential reaches only the service root. A wrong password gets 401. A DPU BMC on its factory
// password serves only AccountService (403 elsewhere), as BlueField does. ResetToDefaults restores the factory password.
const healthBMCCurl = `#!/usr/bin/env python3
import json, os, sys

TAKES_VALUE = {"--config", "--cacert", "--noproxy", "--resolve", "--request", "--header", "--data", "--data-binary",
               "--output", "--write-out"}
FLAGS = {"--fail", "--silent", "--show-error"}
ROLES = {"10.44.1.1": 1, "10.44.1.2": 2, "10.45.1.3": 3, "10.45.1.4": 4, "10.45.1.5": 5}

options, url, index, args = {}, None, 0, sys.argv[1:]
while index < len(args):
    arg = args[index]
    if arg in TAKES_VALUE:
        options.setdefault(arg, []).append(args[index + 1])
        index += 2
        continue
    if arg in FLAGS:
        options[arg] = True
    elif arg.startswith("https://library-bmc/"):
        url = arg
    else:
        sys.exit("curl stub: unexpected argument " + arg)
    index += 1
if url is None or "--resolve" not in options:
    sys.exit("curl stub: missing URL or --resolve")

address = options["--resolve"][-1].split(":")[2]
kind = "dpu" if address.endswith("1") else "host"
role = ROLES[address[:-1]]
factory = "0penBmc" if kind == "dpu" else "factory_password"
path = url[len("https://library-bmc"):]
method = options.get("--request", ["POST" if "--data" in options or "--data-binary" in options else "GET"])[-1]
with open(os.environ["FAKE_BMC_LOG"], "a") as handle:
    handle.write("%s %s %s\n" % (method, address, path))

user = None
for config in options.get("--config", []):
    if config == "-":
        text = sys.stdin.read()
    else:
        with open(config) as handle:
            text = handle.read()
    for line in text.splitlines():
        if line.startswith("user = "):
            user = line.split('"')[1]

state_file = os.path.join(os.environ["FAKE_BMC_STATE"], address + ".json")
with open(state_file) as handle:
    state = json.load(handle)

def mac(suffix):
    return {"MACAddress": "02:00:00:%02d:00:%02d" % (role, suffix)}

def body_password():
    data = (options.get("--data-binary") or options.get("--data"))[-1]
    if data.startswith("@"):
        with open(data[1:]) as handle:
            data = handle.read()
    return json.loads(data)["Password"]

def respond():
    if user is None:
        return (200, {}) if path == "/redfish/v1" else (401, {})
    if user != "root:" + state["password"]:
        return 401, {}
    if kind == "dpu" and state["password"] == factory and not path.startswith("/redfish/v1/AccountService"):
        return 403, {}
    if method == "GET":
        reads = {
            "/redfish/v1/Systems": {},
            "/redfish/v1/Systems/1": {"PowerState": "On"},
            "/redfish/v1/AccountService/Accounts": {"Members": [{"@odata.id": "/redfish/v1/AccountService/Accounts/root"}]},
            "/redfish/v1/Systems/1/EthernetInterfaces/DA000000": mac(2),
            "/redfish/v1/Managers/1/EthernetInterfaces/1": mac(4),
            "/redfish/v1/Systems/Bluefield": {"Model": "BlueField-3", "PowerState": "On"},
            "/redfish/v1/Systems/Bluefield/EthernetInterfaces/oob_net0": mac(3),
            "/redfish/v1/Managers/Bluefield_BMC/EthernetInterfaces/eth0": mac(1),
            "/redfish/v1/Systems/Bluefield/Oem/Nvidia": {"DpuMode": "DpuMode"},
            "/redfish/v1/UpdateService/FirmwareInventory": {"Members": []},
            "/redfish/v1/UpdateService/FirmwareInventory/BMC_Firmware": {"Version": "BF-25.10-24"},
        }
        return (200, reads[path]) if path in reads else (404, {})
    if method == "PATCH" and path == "/redfish/v1/AccountService/Accounts/root":
        state["password"] = body_password()
        return 200, {}
    if method == "POST" and path == "/redfish/v1/Systems/Bluefield/Oem/Nvidia/Actions/HostRshim.Set":
        return 200, {}
    if method == "POST" and path == "/redfish/v1/Managers/Bluefield_BMC/Actions/Manager.ResetToDefaults":
        state["password"] = factory
        return 200, {}
    return 404, {}

code, body = respond()
with open(state_file, "w") as handle:
    json.dump(state, handle)
if "--fail" in options and code >= 400:
    sys.stderr.write("curl: (22) The requested URL returned error: %d\n" % code)
    sys.exit(22)
output = options.get("--output", ["-"])[-1]
if output == "-":
    sys.stdout.write(json.dumps(body, separators=(",", ":")))
elif output != "/dev/null":
    with open(output, "w") as handle:
        json.dump(body, handle, separators=(",", ":"))
if "--write-out" in options:
    sys.stdout.write(options["--write-out"][-1].replace("\\n", "\n").replace("%{http_code}", str(code)))
`

// healthVM answers "vm ps" and "vm inspect" for the site's guests. Every host and DPU runs a blank image, as on a site
// whose machines NICo has not provisioned yet, so the checks read hardware identity without a guest shell.
const healthVM = `#!/usr/bin/env python3
import json, sys

ROLES = {"csc": ("DSX-CSC-0001", "MT020000010003"), "dhs": ("DSX-DHS-0001", "MT020000020003"),
         "dh": ("DSX-DH-0001", "MT020000030003"), "dh2": ("DSX-DH-0002", "MT020000040003"),
         "dh3": ("DSX-DH-0003", "MT020000050003")}
command = sys.argv[1:]
if command == ["ps"]:
    for role in ROLES:
        for suffix in ("host", "host-bmc", "dpu", "dpu-bmc"):
            print("x %s-%s x x Up" % (role, suffix))
    sys.exit(0)
if len(command) == 2 and command[0] == "inspect":
    role, _, suffix = command[1].partition("-")
    if role in ROLES and suffix in ("host", "dpu"):
        serial = ROLES[role][0 if suffix == "host" else 1]
        print(json.dumps({"image": "nico-local/blank-" + suffix, "smbios_serial": serial, "arch": "aarch64"}))
        sys.exit(0)
sys.exit("vm stub: unexpected command " + " ".join(command))
`

// healthHarness runs the embedded dsx-site.sh health and acceptance stages with the embedded site scripts. Only the
// host commands are stubs: vm, curl (healthBMCCurl), sudo, id, getent and sleep. They are in the operator's
// ~/.local/bin, which as_operator puts first on PATH.
type healthHarness struct {
	t                       *testing.T
	root, home, work, stubs string
}

var healthBMCs = map[string]string{
	"csc-host-bmc": "10.44.1.14", "csc-dpu-bmc": "10.44.1.11",
	"dhs-host-bmc": "10.44.1.24", "dhs-dpu-bmc": "10.44.1.21",
	"dh-host-bmc": "10.45.1.34", "dh-dpu-bmc": "10.45.1.31",
	"dh2-host-bmc": "10.45.1.44", "dh2-dpu-bmc": "10.45.1.41",
	"dh3-host-bmc": "10.45.1.54", "dh3-dpu-bmc": "10.45.1.51",
}

func newHealthHarness(t *testing.T) *healthHarness {
	t.Helper()
	for _, tool := range []string{"bash", "python3", "awk", "grep", "mktemp", "openssl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
	dir := t.TempDir()
	h := &healthHarness{t: t, root: dir, home: filepath.Join(dir, "home"), work: filepath.Join(dir, "work/dsx-site"),
		stubs: filepath.Join(dir, "home/.local/bin")}
	for _, d := range []string{h.home, h.stubs, filepath.Join(dir, "bmcs"), filepath.Join(dir, "inputs"), filepath.Join(dir, "tmp"),
		filepath.Join(dir, "assets/site"), filepath.Join(h.work, "markers"), filepath.Join(h.work, "secrets"),
		filepath.Join(h.work, "certificates")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"dsx-site.sh", "catalog.sh"} {
		h.copyAsset(name, filepath.Join(dir, "assets", name))
	}
	for _, name := range []string{"dsx-site-health-check.sh", "check-dsx-new-hardware-contracts.sh",
		"check-dsx-host-ssh-auth.sh", "configure-dsx-bmc-auth.sh", "dsx-redfish-curl.sh"} {
		h.copyAsset("site/"+name, filepath.Join(dir, "assets/site", name))
	}
	// The site scripts find the Redfish helper in the operator's home, where the bring-up links it.
	h.copyAsset("site/dsx-redfish-curl.sh", filepath.Join(h.home, "dsx-redfish-curl.sh"))
	// Not under test: what acceptance publishes after its checks.
	h.write(filepath.Join(dir, "assets/site/publish-dsx-site-access.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	h.write(filepath.Join(h.home, "vm"), healthVM, 0o755)
	h.write(filepath.Join(h.work, "secrets/redfish-password"), healthSitePassword+"\n", 0o600)
	h.write(filepath.Join(h.work, "secrets/redfish.curl"), `user = "root:`+healthSitePassword+`"`+"\n", 0o600)
	h.write(filepath.Join(dir, "dsx-pxe.log"), "DHCPOFFER(eth1) 10.45.1.90 02:00:00:03:fe:03\n"+
		"DHCPACK(eth1) 10.45.1.90 02:00:00:03:fe:03\nsent /var/lib/dsx-pxe/boot.ipxe to 10.45.1.90\n", 0o644)
	// The bring-up leaves the CSC BMCs on the site credential and the DHS and DH BMCs on their factory credentials.
	for bmc, address := range healthBMCs {
		password := healthSitePassword
		switch {
		case strings.HasPrefix(bmc, "csc-"):
		case strings.HasSuffix(bmc, "-dpu-bmc"):
			password = "0penBmc"
		default:
			password = "factory_password"
		}
		h.setPassword(address, password)
	}
	h.write(filepath.Join(h.stubs, "curl"), healthBMCCurl, 0o755)
	h.write(filepath.Join(h.stubs, "id"), "#!/bin/sh\n[ $# -eq 1 ] && echo 0 || echo 1000\n", 0o755)
	h.write(filepath.Join(h.stubs, "getent"), fmt.Sprintf("#!/bin/sh\necho 'operator:x:1000:1000::%s:/bin/bash'\n", h.home), 0o755)
	// sudo runs the command as the test user, with as_operator's options dropped; the PXE log is the test's copy.
	h.write(filepath.Join(h.stubs, "sudo"), `#!/bin/bash
while [[ ${1:-} == -* ]]; do
  [[ $1 == -u ]] && shift
  shift
done
args=()
for arg in "$@"; do
  [[ $arg == /var/log/dsx-pxe.log ]] && arg=$FAKE_PXE_LOG
  args+=("$arg")
done
exec "${args[@]}"
`, 0o755)
	h.write(filepath.Join(h.stubs, "sleep"), "#!/bin/sh\nexit 0\n", 0o755)
	return h
}

func (h *healthHarness) write(name, content string, mode os.FileMode) {
	h.t.Helper()
	if err := os.WriteFile(name, []byte(content), mode); err != nil {
		h.t.Fatal(err)
	}
}

func (h *healthHarness) copyAsset(name, destination string) {
	h.t.Helper()
	content, err := assets.ReadFile("assets/" + name)
	if err != nil {
		h.t.Fatal(err)
	}
	h.write(destination, string(content), 0o755)
}

func (h *healthHarness) setPassword(address, password string) {
	h.t.Helper()
	content, err := json.Marshal(map[string]string{"password": password})
	if err != nil {
		h.t.Fatal(err)
	}
	h.write(filepath.Join(h.root, "bmcs", address+".json"), string(content), 0o600)
}

func (h *healthHarness) password(bmc string) string {
	h.t.Helper()
	content, err := os.ReadFile(filepath.Join(h.root, "bmcs", healthBMCs[bmc]+".json"))
	if err != nil {
		h.t.Fatal(err)
	}
	var state map[string]string
	if err := json.Unmarshal(content, &state); err != nil {
		h.t.Fatal(err)
	}
	return state["password"]
}

// stage runs dsx-site.sh with one stage. It returns the output and the Redfish requests that the stage sent.
func (h *healthHarness) stage(name string) (string, []string, error) {
	log := filepath.Join(h.root, "redfish.log")
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		h.t.Fatal(err)
	}
	command := exec.Command("bash", filepath.Join(h.root, "assets/dsx-site.sh"), name)
	command.Env = []string{
		"PATH=" + h.stubs + ":" + os.Getenv("PATH"), "HOME=" + h.home, "TMPDIR=" + filepath.Join(h.root, "tmp"),
		"DSX_SITE_WORK_DIR=" + filepath.Dir(h.work), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
		"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
		"DSX_SITE_OPERATOR=operator", "FAKE_BMC_STATE=" + filepath.Join(h.root, "bmcs"), "FAKE_BMC_LOG=" + log,
		"FAKE_PXE_LOG=" + filepath.Join(h.root, "dsx-pxe.log"),
	}
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	err := command.Run()
	requests, readErr := os.ReadFile(log)
	if readErr != nil {
		h.t.Fatal(readErr)
	}
	return output.String(), strings.Split(strings.TrimSpace(string(requests)), "\n"), err
}

// changes returns the requests that change a BMC: anything but GET.
func changes(requests []string) []string {
	var changed []string
	for _, request := range requests {
		if request != "" && !strings.HasPrefix(request, "GET ") {
			changed = append(changed, request)
		}
	}
	return changed
}

// The health stage (validate-dsx-site) only reads the BMCs, so it passes every time a scheduler runs it. The
// acceptance stage (deploy-dsx-site) still runs the hardware contracts, which reset every DPU BMC.
func TestHealthOnlyReadsAndRepeats(t *testing.T) {
	h := newHealthHarness(t)
	output, requests, err := h.stage("acceptance")
	if err != nil {
		t.Fatalf("acceptance failed: %v\n%s", err, output)
	}
	resets := 0
	for _, request := range changes(requests) {
		if strings.HasSuffix(request, "/Actions/Manager.ResetToDefaults") {
			resets++
		}
	}
	if resets != 5 {
		t.Errorf("acceptance reset %d DPU BMCs, want 5 (the hardware contracts):\n%s", resets, output)
	}
	if h.password("csc-dpu-bmc") != healthSitePassword {
		t.Errorf("acceptance left csc-dpu-bmc without the site credential:\n%s", output)
	}

	for run := 1; run <= 2; run++ {
		output, requests, err := h.stage("health")
		if err != nil {
			t.Fatalf("health run %d failed: %v\n%s", run, err, output)
		}
		if len(requests) == 0 || requests[0] == "" {
			t.Fatalf("health run %d sent no Redfish request; the BMCs were not checked:\n%s", run, output)
		}
		if changed := changes(requests); len(changed) > 0 {
			t.Errorf("health run %d changed BMC state:\n%s", run, strings.Join(changed, "\n"))
		}
		if strings.Contains(output, healthSitePassword) {
			t.Errorf("health run %d printed the site credential", run)
		}
	}
	for bmc := range healthBMCs {
		want := healthSitePassword
		switch {
		case strings.HasPrefix(bmc, "csc-"):
		case strings.HasSuffix(bmc, "-dpu-bmc"):
			want = "0penBmc"
		default:
			want = "factory_password"
		}
		if h.password(bmc) != want {
			t.Errorf("%s is not on the credential that the bring-up left after two health runs", bmc)
		}
	}
}
