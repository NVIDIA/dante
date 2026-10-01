// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	golangssh "golang.org/x/crypto/ssh"
)

type chartSSHInvocation struct {
	command string
	input   []byte
}
type chartSessionConn struct {
	golangssh.Conn
	env        []string
	observed   chan chartSSHInvocation
	fixtureBin string
}
type chartSessionChannel struct {
	golangssh.Channel
	input    *io.PipeWriter
	source   *io.PipeReader
	stdout   *io.PipeReader
	output   *io.PipeWriter
	stderr   *io.PipeReader
	errors   *io.PipeWriter
	requests chan *golangssh.Request
	owner    chartSessionConn
	once     sync.Once
}

func (c chartSessionConn) OpenChannel(string, []byte) (golangssh.Channel, <-chan *golangssh.Request, error) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	ch := &chartSessionChannel{input: inW, source: inR, stdout: outR, output: outW, stderr: errR, errors: errW, requests: make(chan *golangssh.Request, 1), owner: c}
	return ch, ch.requests, nil
}
func (c *chartSessionChannel) Read(p []byte) (int, error)  { return c.stdout.Read(p) }
func (c *chartSessionChannel) Write(p []byte) (int, error) { return c.input.Write(p) }
func (c *chartSessionChannel) CloseWrite() error           { return c.input.Close() }
func (c *chartSessionChannel) Stderr() io.ReadWriter {
	return struct {
		io.Reader
		io.Writer
	}{c.stderr, io.Discard}
}
func (c *chartSessionChannel) Close() error {
	c.once.Do(func() {
		c.input.Close()
		c.source.Close()
		c.stdout.Close()
		c.output.Close()
		c.stderr.Close()
		c.errors.Close()
	})
	return nil
}
func (c *chartSessionChannel) SendRequest(kind string, _ bool, payload []byte) (bool, error) {
	if kind != "exec" {
		return false, errors.New("unexpected SSH request")
	}
	var request struct{ Command string }
	if err := golangssh.Unmarshal(payload, &request); err != nil {
		return false, err
	}
	go func() {
		input, _ := io.ReadAll(c.source)
		c.owner.observed <- chartSSHInvocation{command: request.Command, input: append([]byte(nil), input...)}
		// Execute the actual remote shell command with deterministic fixture tools.
		// Override only its executable-search prefix, never its headers or stdin.
		command := strings.ReplaceAll(request.Command, `$HOME/.local/bin:$HOME/bin:/usr/local/bin:/snap/bin:$PATH`, c.owner.fixtureBin+`:$PATH`)
		cmd := exec.Command("sh", "-c", command)
		cmd.Env = c.owner.env
		cmd.Stdin = bytes.NewReader(input)
		cmd.Stdout = c.output
		cmd.Stderr = c.errors
		status := uint32(0)
		if err := cmd.Run(); err != nil {
			status = 1
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				status = uint32(exit.ExitCode())
			}
		}
		c.output.Close()
		c.errors.Close()
		c.requests <- &golangssh.Request{Type: "exit-status", Payload: golangssh.Marshal(struct{ Status uint32 }{status})}
		close(c.requests)
	}()
	return true, nil
}
func newChartSessionClient(env []string, observed chan chartSSHInvocation, bin string) dantessh.Client {
	memory := &golangssh.Client{Conn: chartSessionConn{env: env, observed: observed, fixtureBin: bin}}
	return &cancellationSSHClient{session: memory.NewSession}
}

func TestRemoteHelmForwardsOnlyChartCacheIdentity(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			observed := make(chan chartSSHInvocation, 1)
			client := newChartSessionClient(os.Environ(), observed, "")
			runner := remoteRunner{client: client}
			log.SetTaskContext("chart-cache-forwarding", 1)
			defer log.SetTaskContext("", 0)
			command := `printf '%s\n' '{"ok":true}'; printf '%s\n' 'rendered-private-helm-values' 'DANTE_CHART_CACHE {"event":"bypass","reason":"local_chart"}' >&2`
			if fail {
				command += "; exit 7"
			}
			output, err := runner.runCommand(context.Background(), nil, command, "helm", "template")
			if (err != nil) != fail {
				t.Fatalf("unexpected command result: %v", err)
			}
			if !fail && string(output) != "{\"ok\":true}\n" {
				t.Fatal("chart evidence corrupted machine-readable Helm stdout")
			}
			if err != nil && strings.Contains(err.Error(), "rendered-private") {
				t.Fatal("command error exposed private Helm output")
			}
			report := log.GetReport()
			if !strings.Contains(report, "DSX chart cache event=bypass reason=local_chart") || strings.Contains(report, "rendered-private") {
				t.Fatal("safe evidence was dropped or private stderr was exposed")
			}
		})
	}
}

func TestChartRegistrySSHProtectsKeyAndPreservesInput(t *testing.T) {
	if output, err := exec.Command("python3", "-c", "import yaml").CombinedOutput(); err != nil {
		t.Skipf("Python/PyYAML required: %s", output)
	}
	for _, micro := range []bool{false, true} {
		for _, post := range []bool{false, true} {
			for _, fail := range []bool{false, true} {
				name := map[bool]string{false: "host", true: "microk8s"}[micro] + map[bool]string{false: "-plain", true: "-postrender"}[post] + map[bool]string{false: "-success", true: "-failure"}[fail]
				t.Run(name, func(t *testing.T) {
					dir := t.TempDir()
					bin := filepath.Join(dir, "bin")
					tmp := filepath.Join(dir, "private-tmp")
					chart := filepath.Join(dir, "explicit source")
					for _, p := range []string{bin, tmp, chart} {
						if err := os.MkdirAll(p, 0700); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: fixture\nversion: 0.1.0\n"), 0600); err != nil {
						t.Fatal(err)
					}
					key := "chart-key-with-'-$()-literal"
					values := []byte("password: value-with-'-$()-literal\n")
					overlay := []byte("resources: [resources.yaml]\n# private-overlay\n")
					trace := filepath.Join(dir, "trace.jsonl")
					oldRegistry := filepath.Join(dir, "old-registry.json")
					old := []byte("{\"auths\":{\"elsewhere.example\":{\"auth\":\"unchanged\"}}}")
					if err := os.WriteFile(oldRegistry, old, 0600); err != nil {
						t.Fatal(err)
					}
					tool := `#!/usr/bin/env python3
import base64,json,os,pathlib,subprocess,sys
args=sys.argv[1:]
tool=pathlib.Path(sys.argv[0]).name
if tool=='microk8s': tool,args=args[0],args[1:]
assert 'DANTE_CHART_NGC_KEY' not in os.environ
if tool in ('helm','helm3'):
 if args[:2]==['registry','login']:
  secret=sys.stdin.read()
  path=pathlib.Path(args[args.index('--registry-config')+1])
  data=json.loads(path.read_text()) if path.exists() else {'auths':{}}
  data['auths']['nvcr.io']={'auth':base64.b64encode(('$oauthtoken:'+secret.rstrip('\n')).encode()).decode()}
  path.write_text(json.dumps(data))
  with open(os.environ['TRACE'],'a') as f:f.write(json.dumps({'kind':'login','tool':tool,'args':args,'stdin':secret})+'\n')
  sys.exit(0)
 if args[0]=='env': print('HELM_REGISTRY_CONFIG="'+os.environ['HELM_REGISTRY_CONFIG']+'"');sys.exit(0)
 assert args[0]=='template',args
 data=sys.stdin.buffer.read()
 registry_path=pathlib.Path(os.environ['HELM_REGISTRY_CONFIG'])
 assert registry_path.stat().st_mode & 0o777 == 0o600
 registry=json.loads(registry_path.read_text())
 credential=base64.b64decode(registry['auths']['nvcr.io']['auth']).decode()
 assert credential.partition(':')[2] not in os.environ.values()
 assert registry['auths']['elsewhere.example']['auth']=='unchanged'
 with open(os.environ['TRACE'],'a') as f:f.write(json.dumps({'kind':'template','tool':tool,'args':args,'stdin':data.decode(),'credential':credential})+'\n')
 if os.environ['FAIL']=='true': print('value-with-secret-do-not-report',file=sys.stderr);sys.exit(23)
 if '--post-renderer' in args:
  sys.exit(subprocess.run([args[args.index('--post-renderer')+1]],input=data).returncode)
 sys.stdout.buffer.write(data)
elif tool=='kubectl':
 assert args[0]=='kustomize'
 directory=pathlib.Path(args[1]);sys.stdout.buffer.write((directory/'resources.yaml').read_bytes()+(directory/'kustomization.yaml').read_bytes())
else: raise AssertionError(tool)
`
					for _, name := range []string{"helm", "kubectl", "microk8s"} {
						if err := os.WriteFile(filepath.Join(bin, name), []byte(tool), 0755); err != nil {
							t.Fatal(err)
						}
					}
					observed := make(chan chartSSHInvocation, 1)
					env := append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "TMPDIR="+tmp, "TRACE="+trace, "HELM_REGISTRY_CONFIG="+oldRegistry, "FAIL="+map[bool]string{false: "false", true: "true"}[fail])
					ssh := newChartSessionClient(env, observed, bin)
					client := NewRemote(ssh, "/cluster/config", false)
					if micro {
						client = NewMicroK8sRemote(ssh, false)
					}
					client = client.WithChartRegistry(charttypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: key})
					var output []byte
					var err error
					if post {
						output, err = client.HelmWithKustomize(context.Background(), values, overlay, "template", "fixture", chart, "--values", "-")
					} else {
						output, err = client.Helm(context.Background(), values, "template", "fixture", chart, "--values", "-")
					}
					if (err != nil) != fail {
						t.Fatalf("unexpected Helm result: %v", err)
					}
					if err != nil {
						if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "value-with-secret") {
							t.Fatal("remote error exposed credentials/output")
						}
						var exit interface{ ExitStatus() int }
						if !errors.As(err, &exit) || exit.ExitStatus() != 23 {
							t.Fatalf("exit status lost: %v", err)
						}
					}
					invocation := <-observed
					if strings.Contains(invocation.command, key) || strings.Contains(invocation.command, string(values)) || strings.Contains(invocation.command, "private-overlay") {
						t.Fatal("private key, values or overlay appeared in SSH command")
					}
					expected := append([]byte(key+"\n"), values...)
					if post {
						expected = append([]byte(key+"\n"+base64.StdEncoding.EncodeToString(overlay)+"\n"), values...)
					}
					if !bytes.Equal(invocation.input, expected) {
						t.Fatalf("SSH stdin headers/values changed: got %d bytes want %d", len(invocation.input), len(expected))
					}
					if micro && !strings.Contains(invocation.command, `["microk8s","helm3"]`) {
						t.Fatal("MicroK8s bundled Helm selection lost")
					}
					if !fail {
						want := values
						if post {
							want = append(append([]byte{}, values...), overlay...)
						}
						if !bytes.Equal(output, want) {
							t.Fatalf("Helm values/post-renderer input changed: %q", output)
						}
					}
					logged, err := os.ReadFile(trace)
					if err != nil {
						t.Fatal(err)
					}
					lines := strings.Split(strings.TrimSpace(string(logged)), "\n")
					if len(lines) != 1 {
						t.Fatalf("explicit source must execute only template, got %s", logged)
					}
					for _, line := range lines {
						var call struct {
							Kind, Tool, Stdin, Credential string
							Args                          []string
						}
						if err := json.Unmarshal([]byte(line), &call); err != nil {
							t.Fatal(err)
						}
						if strings.Contains(strings.Join(call.Args, " "), key) {
							t.Fatal("login key appeared in Helm arguments")
						}
						if call.Kind != "template" || call.Stdin != string(values) || call.Credential != "$oauthtoken:"+key {
							t.Fatal("private registry credentials or values did not survive SSH headers")
						}
						if micro && call.Tool != "helm3" {
							t.Fatal("MicroK8s used standalone Helm")
						}
					}
					after, err := os.ReadFile(oldRegistry)
					if err != nil || !bytes.Equal(after, old) {
						t.Fatal("original Helm registry credentials changed")
					}
					entries, err := os.ReadDir(tmp)
					if err != nil || len(entries) != 0 {
						t.Fatalf("temporary credentials/values leaked: %v %v", entries, err)
					}
				})
			}
		}
	}
}

func TestChartRegistryDisabledAndDryRun(t *testing.T) {
	disabled := false
	config := charttypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "private-key", Enabled: &disabled}
	runner := remoteRunner{}
	command := "exec 'helm' 'template' '/custom/chart'"
	input := []byte("private-values\n")
	wrapped, payload, err := runner.wrapChartCommand(command, input, config)
	if err != nil || wrapped != command || !bytes.Equal(payload, input) {
		t.Fatal("disabled cache changed command or stdin")
	}
	originalMode, originalRecord := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = originalMode, originalRecord })
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	config.Enabled = nil
	client := NewRemote(nil, "", true).WithChartRegistry(config)
	if _, err := client.Helm(context.Background(), input, "template", "fixture", "/custom/chart"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.HelmWithKustomize(context.Background(), input, []byte("private-overlay"), "template", "fixture", "/custom/chart"); err != nil {
		t.Fatal(err)
	}
	if err := client.HydrateCharts(context.Background(), "/absent", config); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(danteexec.DefaultRecordFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{config.NGCAPIKey, string(input), "private-overlay"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("dry-run exposed key or Helm input")
		}
	}
}

func TestChartRegistryRejectsUnsupportedAlternateRunner(t *testing.T) {
	calls := 0
	original := NewWithRunner(runnerFunc(func(context.Context, []byte, ...string) ([]byte, error) { calls++; return nil, nil }), "", false)
	cached := original.WithChartRegistry(charttypes.Config{Repository: "nvcr.io/org/team"})
	if _, err := cached.Helm(context.Background(), nil, "template", "fixture", "/source"); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Fatalf("unsupported runner silently bypassed cache: %v", err)
	}
	if _, err := cached.HelmWithKustomize(context.Background(), nil, nil, "template", "fixture", "/source"); err == nil {
		t.Fatal("post-renderer silently bypassed cache")
	}
	if calls != 0 {
		t.Fatal("unsupported cache invoked underlying runner")
	}
	if _, err := cached.Kubectl(context.Background(), nil, "get", "pods"); err != nil {
		t.Fatal(err)
	}
	if _, err := original.Helm(context.Background(), nil, "template", "fixture", "/source"); err != nil {
		t.Fatal("configuring copy changed original runner")
	}
	disabled := false
	uncached := cached.WithChartRegistry(charttypes.Config{Enabled: &disabled})
	if _, err := uncached.Helm(context.Background(), nil, "template", "fixture", "/source"); err != nil {
		t.Fatal("explicit cache opt-out did not restore alternate runner")
	}
	if calls != 3 {
		t.Fatalf("unexpected underlying calls: %d", calls)
	}
}
