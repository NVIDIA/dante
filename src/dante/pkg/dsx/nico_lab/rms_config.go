// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"gopkg.in/yaml.v3"
)

const maxRMSValuesBytes = 1 << 20

func validateRMSConnection(endpoint string, enforceTLS bool) error {
	if endpoint == "" {
		return nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(endpoint, "\x00\r\n\t ") {
		return fmt.Errorf("rms.api_url must be an HTTP(S) service URL without credentials, query, fragment or path")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("rms.api_url has an invalid service port")
		}
	}
	if enforceTLS && u.Scheme != "https" {
		return fmt.Errorf("HTTP rms.api_url requires explicit rms.enforce_tls: false for an isolated lab")
	}
	return nil
}

func rmsYAMLDocument(raw []byte) (*yaml.Node, error) {
	if len(raw) > maxRMSValuesBytes {
		return nil, fmt.Errorf("NICo RMS values exceed the size limit")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var document, extra yaml.Node
	if decoder.Decode(&document) != nil || decoder.Decode(&extra) != io.EOF || len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("NICo RMS values must contain one YAML mapping")
	}
	return &document, nil
}

func rmsYAMLChild(parent *yaml.Node, key string, create bool) (*yaml.Node, error) {
	if parent == nil || parent.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("NICo RMS values require explicit YAML mappings")
	}
	var found *yaml.Node
	for i := 0; i < len(parent.Content); i += 2 {
		if parent.Content[i].Value == key {
			if found != nil {
				return nil, fmt.Errorf("NICo RMS values contain duplicate configuration keys")
			}
			found = parent.Content[i+1]
		}
		if parent.Content[i].Tag == "!!merge" {
			return nil, fmt.Errorf("NICo RMS values do not support YAML merge keys on the modified path")
		}
	}
	if found == nil && create {
		found = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, found)
	}
	return found, nil
}

// The pinned NICo chart owns TOML rendering. Site TOML takes precedence over
// those chart values, so refuse a competing RMS definition rather than report
// a connection URL that Core would silently ignore.
var rmsSiteOverride = regexp.MustCompile(`(?m)^\s*(?:\[\[?\s*["']?rms(?:["']?\s*[.\]])|["']?rms["']?\s*[.=])`)

func renderRMSValues(raw, chartDefaults []byte, endpoint string, enforceTLS bool) ([]byte, error) {
	if err := validateRMSConnection(endpoint, enforceTLS); err != nil {
		return nil, err
	}
	if endpoint == "" {
		return append([]byte(nil), raw...), nil
	}
	chart, err := rmsYAMLDocument(chartDefaults)
	if err != nil {
		return nil, err
	}
	rms, err := rmsYAMLChild(chart.Content[0], "rms", false)
	if err != nil || rms == nil {
		return nil, fmt.Errorf("NICo chart does not expose the supported RMS connection values")
	}
	for key, tag := range map[string]string{"enabled": "!!bool", "apiUrl": "!!str", "enforceTls": "!!bool"} {
		node, err := rmsYAMLChild(rms, key, false)
		if err != nil || node == nil || node.Kind != yaml.ScalarNode || node.Tag != tag {
			return nil, fmt.Errorf("NICo chart does not expose the supported RMS connection values")
		}
	}
	document, err := rmsYAMLDocument(raw)
	if err != nil {
		return nil, err
	}
	api, err := rmsYAMLChild(document.Content[0], "nico-api", false)
	if err != nil || api == nil {
		return nil, fmt.Errorf("NICo Core values must define nico-api")
	}
	site, err := rmsYAMLChild(api, "siteConfig", false)
	if err != nil {
		return nil, err
	}
	if site != nil {
		config, err := rmsYAMLChild(site, "nicoApiSiteConfig", false)
		if err != nil || (config != nil && (config.Kind != yaml.ScalarNode || config.Tag != "!!str")) {
			return nil, fmt.Errorf("NICo site TOML must be a string")
		}
		if config != nil && rmsSiteOverride.MatchString(config.Value) {
			return nil, fmt.Errorf("NICo site TOML already defines RMS; remove that override before setting rms.api_url")
		}
	}
	rms, err = rmsYAMLChild(api, "rms", true)
	if err != nil {
		return nil, err
	}
	for _, entry := range []struct {
		key   string
		value any
	}{{"enabled", true}, {"apiUrl", endpoint}, {"enforceTls", enforceTLS}} {
		node, err := rmsYAMLChild(rms, entry.key, true)
		if err != nil {
			return nil, err
		}
		if err := node.Encode(entry.value); err != nil {
			return nil, fmt.Errorf("encode NICo RMS value")
		}
	}
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(document); err != nil {
		return nil, fmt.Errorf("encode NICo Core values")
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("finish NICo Core values")
	}
	return output.Bytes(), nil
}

// rmsFileCommand runs only file utilities; transformation and control flow stay
// in Go. Values and stderr never enter task logs, command arguments or errors.
func (c Client) rmsFileCommand(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	if c.sshClient == nil {
		return nil, fmt.Errorf("SSH is required to configure NICo RMS")
	}
	quoted := make([]string, len(args))
	for i, arg := range args {
		if strings.ContainsRune(arg, 0) {
			return nil, fmt.Errorf("invalid NICo RMS file argument")
		}
		quoted[i] = shellQuote(arg)
	}
	type response struct {
		data []byte
		err  error
	}
	ready := make(chan response, 1)
	go func() {
		session, err := c.sshClient.NewSession()
		if err != nil {
			ready <- response{err: fmt.Errorf("open NICo RMS file session: %w", err)}
			return
		}
		defer session.Close()
		if err := ctx.Err(); err != nil {
			ready <- response{err: err}
			return
		}
		var output bytes.Buffer
		session.Stdout, session.Stderr = &output, io.Discard
		session.Stdin = bytes.NewReader(input)
		if err = session.Run("LC_ALL=C exec " + strings.Join(quoted, " ")); err != nil {
			ready <- response{err: fmt.Errorf("NICo RMS file operation %s failed (output withheld): %w", args[0], err)}
			return
		}
		ready <- response{data: output.Bytes()}
	}()
	select {
	case result := <-ready:
		return result.data, result.err
	case <-ctx.Done():
		dantessh.InvalidateTransport(c.sshClient)
		return nil, ctx.Err()
	}
}

func (c Client) readRMSValues(ctx context.Context, name string) ([]byte, error) {
	info, err := c.rmsFileCommand(ctx, nil, "stat", "--format=%F:%s", "--", name)
	if err != nil {
		return nil, err
	}
	kind, size, found := strings.Cut(strings.TrimSpace(string(info)), ":")
	n, parseErr := strconv.ParseInt(size, 10, 64)
	if !found || (kind != "regular file" && kind != "regular empty file") || parseErr != nil || n < 0 || n > maxRMSValuesBytes {
		return nil, fmt.Errorf("NICo RMS values must be a bounded regular file")
	}
	raw, err := c.rmsFileCommand(ctx, nil, "head", "-c", strconv.Itoa(maxRMSValuesBytes+1), "--", name)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxRMSValuesBytes {
		return nil, fmt.Errorf("NICo RMS values exceed the size limit")
	}
	return raw, nil
}

func (c Client) configureLabRMS(outputPath, endpoint string, enforceTLS bool) error {
	if endpoint == "" {
		return nil
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("configure NICo RMS connection", map[string]any{"api_url": endpoint, "enforce_tls": enforceTLS, "source_path": outputPath})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := path.Join(outputPath, "helm-prereqs/values/nico-core.yaml")
	original, err := c.readRMSValues(ctx, name)
	if err != nil {
		return err
	}
	chart, err := c.readRMSValues(ctx, path.Join(outputPath, "helm/charts/nico-api/values.yaml"))
	if err != nil {
		return err
	}
	rendered, err := renderRMSValues(original, chart, endpoint, enforceTLS)
	if err != nil {
		return err
	}
	if bytes.Equal(original, rendered) {
		return nil
	}
	created, err := c.rmsFileCommand(ctx, nil, "mktemp", "--tmpdir="+path.Dir(name), ".dante-rms.XXXXXXXX")
	if err != nil {
		return err
	}
	temporary := strings.TrimSpace(string(created))
	if path.Dir(temporary) != path.Dir(name) || !strings.HasPrefix(path.Base(temporary), ".dante-rms.") {
		return fmt.Errorf("unexpected temporary NICo RMS file location")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, _ = c.rmsFileCommand(cleanup, nil, "rm", "-f", "--", temporary)
	}()
	if _, err = c.rmsFileCommand(ctx, rendered, "dd", "of="+temporary, "status=none"); err != nil {
		return err
	}
	current, err := c.readRMSValues(ctx, name)
	if err != nil {
		return err
	}
	if !bytes.Equal(original, current) {
		return fmt.Errorf("NICo Core values changed during RMS configuration; rerun preparation")
	}
	_, err = c.rmsFileCommand(ctx, nil, "mv", "--", temporary, name)
	return err
}
