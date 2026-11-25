// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

// EnsureImagePullSecret reconciles the dedicated DSX cache credential before a
// Helm deployment. Secret bytes travel only over process or SSH stdin; an
// existing secret without Dante ownership is never replaced.
func (c Client) EnsureImagePullSecret(namespace, name, apiKey string) error {
	if len(namespace) > 63 || !regexp.MustCompile(`^[a-z0-9](?:[-a-z0-9]*[a-z0-9])?$`).MatchString(namespace) {
		return fmt.Errorf("invalid image-pull secret namespace")
	}
	if name != "dante-dsx-registry" {
		return fmt.Errorf("automatic DSX credentials require the dedicated dante-dsx-registry secret")
	}
	key := strings.TrimSpace(apiKey)
	if key == "" || strings.ContainsAny(key, "\x00\r\n") {
		return fmt.Errorf("ngc.api_key must be a nonempty single-line NGC key")
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("prepare DSX image-pull secret", map[string]any{
			"namespace": namespace, "name": name, "registry": "nvcr.io",
		})
	}
	input, err := json.Marshal(map[string]string{"namespace": namespace, "name": name, "key": key})
	if err != nil {
		return fmt.Errorf("encode DSX image-pull credential")
	}
	if c.remote {
		if err := dantessh.RequireClient(c.sshClient); err != nil {
			return err
		}
		session, sessionErr := c.sshClient.NewSession()
		if sessionErr != nil {
			return fmt.Errorf("open DSX image-pull credential transport")
		}
		defer session.Close()
		timer := time.AfterFunc(2*time.Minute, func() { _ = session.Close() })
		defer timer.Stop()
		session.Stdin = bytes.NewReader(input)
		session.Stdout, session.Stderr = io.Discard, io.Discard
		script := "set +x\nset -eu\nunset NGC_CLI_API_KEY NGC_PERSONAL_API_KEY DANTE_NGC_API_KEY DSX_NVCR_KEY DANTE_DSX_NGC_KEY\nexport PATH=\"${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}\"\n"
		script += c.withRemoteKubeconfig("exec python3 -c " + shellQuote(imagePullSecretProgram))
		err = session.Run("bash -c " + shellQuote(script))
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		command := exec.CommandContext(ctx, "python3", "-c", imagePullSecretProgram)
		command.Stdin = bytes.NewReader(input)
		command.Stdout, command.Stderr = io.Discard, io.Discard
		for _, value := range os.Environ() {
			variable, _, _ := strings.Cut(value, "=")
			switch variable {
			case "NGC_CLI_API_KEY", "NGC_PERSONAL_API_KEY", "DANTE_NGC_API_KEY", "DSX_NVCR_KEY", "DANTE_DSX_NGC_KEY":
				continue
			case "KUBECONFIG":
				if c.kubeconfigPath != "" {
					continue
				}
			}
			command.Env = append(command.Env, value)
		}
		if c.kubeconfigPath != "" {
			command.Env = append(command.Env, "KUBECONFIG="+c.kubeconfigPath)
		}
		err = command.Run()
	}
	if err != nil {
		return fmt.Errorf("prepare DSX image-pull secret %s/%s failed; check Kubernetes access and that any existing secret is Dante-owned", namespace, name)
	}
	return nil
}

const imagePullSecretProgram = `import base64, json, subprocess, sys
try:
    request = json.load(sys.stdin)
    namespace, name = request['namespace'], request['name']
    def kubectl(*arguments, document=None):
        result = subprocess.run(['kubectl', '--request-timeout=30s', *arguments],
            input=None if document is None else json.dumps(document).encode(),
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=35)
        if result.returncode:
            raise RuntimeError('Kubernetes request failed')
        return result.stdout
    if not kubectl('get', 'namespace', namespace, '--ignore-not-found', '-o', 'name').strip():
        kubectl('create', 'namespace', namespace)
    raw = kubectl('get', 'secret', name, '-n', namespace, '--ignore-not-found', '-o', 'json')
    owner = 'dante-dsx-images'
    if raw.strip():
        secret = json.loads(raw)
        metadata = secret['metadata']
        if (metadata.get('labels', {}).get('app.kubernetes.io/managed-by') != owner
                or metadata.get('ownerReferences')
                or secret.get('type') != 'kubernetes.io/dockerconfigjson'):
            raise RuntimeError('Existing secret is not owned by Dante')
        operation = 'replace'
    else:
        secret = {'apiVersion': 'v1', 'kind': 'Secret', 'type': 'kubernetes.io/dockerconfigjson',
            'metadata': {'name': name, 'namespace': namespace,
                'labels': {'app.kubernetes.io/managed-by': owner}}}
        operation = 'create'
    auth = base64.b64encode(('$oauthtoken:' + request['key']).encode()).decode()
    config = json.dumps({'auths': {'nvcr.io': {'auth': auth}}}).encode()
    secret['data'] = {'.dockerconfigjson': base64.b64encode(config).decode()}
    # create refuses a raced existing Secret; replace retains resourceVersion
    # so a concurrent ownership/credential change causes a conflict.
    kubectl(operation, '-f', '-', document=secret)
except Exception:
    sys.exit(1)
`
