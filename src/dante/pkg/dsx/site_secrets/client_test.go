// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package site_secrets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const repo = "/var/lib/dante/ncpdk/site"

const appsYAML = `
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata: {name: nico-rest}
spec:
  destination: {namespace: nico-rest}
  sources:
    - repoURL: https://charts.example.com
      chart: nico-rest
      targetRevision: 1.2.3
    - repoURL: https://git.example.com/site.git
      ref: dsxRepo
    - repoURL: https://git.example.com/site.git
      path: materialized_files/site1/charts/nico-rest
      helm:
        releaseName: nico-rest-resources
        valueFiles:
          - $dsxRepo/materialized_files/site1/assets/nico-rest/values.yaml
          - optional.yaml
        ignoreMissingValueFiles: true
        valuesObject: {vaultNamespace: dsx}
        parameters: [{name: a.b, value: "1", forceString: true}]
    - repoURL: https://git.example.com/site.git
      path: materialized_files/site1/assets/nico-rest/extras
---
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata: {name: overlay}
spec:
  destination: {namespace: overlay}
  source: {repoURL: https://git.example.com/site.git, path: materialized_files/site1/assets/overlay}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: not-an-application}
`

// The chart's objects as "helm template" returns them. The apiVersion is
// written out so the test pins the exact strings the site's charts use.
const chartYAML = `
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: db, namespace: cnpg-shared}
spec:
  type: kv-v2
  mount: kv/components
  path: nico-rest/db
  destination:
    name: nico-rest-db
    create: true
    type: kubernetes.io/basic-auth
    labels: {purpose: database}
    transformation:
      excludeRaw: true
      excludes: [".*"]
      templates:
        username: {text: "carbide"}
        password: {text: '{{ get .Secrets "password" }}'}
        dsn: {text: '{{ printf "postgres://%s@db" (get .Secrets "password") }}'}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: client}
spec:
  type: kv-v1
  mount: services/dsx/clients/nico-rest-site
  path: client
  destination:
    name: nico-rest-client
    create: true
    transformation:
      excludeRaw: true
      excludes: [".*"]
      templates:
        credentials.json: {text: '{{ dict "client_id" (get .Secrets "client_id") "client_secret" (get .Secrets "secret") | mustToJson }}'}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultDynamicSecret
metadata: {name: keyset}
spec:
  mount: transit
  path: export/signing-key/dsx-identity-keys
  requestHTTPMethod: GET
  destination:
    name: signing-keyset
    create: true
    transformation:
      excludeRaw: true
      excludes: [".*"]
      templates:
        keyset.json: {text: '{{ dict "keys" (values (get .Secrets "keys")) | mustToJson }}'}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultAuth
metadata: {name: default}
spec: {method: jwt}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultPKISecret
metadata: {name: cert}
spec: {mount: pki, role: r, destination: {name: cert, create: true}}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: shouting}
spec:
  type: kv-v2
  mount: kv/components
  path: x
  destination:
    name: shouting
    create: true
    transformation: {templates: {v: {text: '{{ upper (get .Secrets "v") }}'}}}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: preexisting}
spec: {type: kv-v2, mount: kv/components, path: y, destination: {name: preexisting, create: false}}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: absent}
spec: {type: kv-v2, mount: kv/components, path: absent, destination: {name: absent, create: true}}
`

const extrasYAML = `
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: plain, namespace: argocd}
spec: {type: kv-v2, mount: kv/ngc, path: api-key, destination: {name: repo-creds, create: true}}
`

type fakeHost struct{}

func (fakeHost) Kind(_ context.Context, target string) (string, error) {
	switch {
	case strings.HasSuffix(target, "/charts/nico-rest"):
		return "chart", nil
	case strings.HasSuffix(target, "/extras"):
		return "dir", nil
	case strings.HasSuffix(target, "/assets/nico-rest/values.yaml"):
		return "file", nil
	case strings.HasSuffix(target, "/optional.yaml"):
		return "missing", nil
	case strings.HasSuffix(target, "/assets/overlay"):
		return "kustomize", nil
	}
	return "missing", nil
}

func (fakeHost) ReadYAML(_ context.Context, dir string, _ bool) ([]byte, error) {
	switch {
	case strings.HasSuffix(dir, "/site1/apps"):
		return []byte(appsYAML), nil
	case strings.HasSuffix(dir, "/extras"):
		return []byte(extrasYAML), nil
	}
	return nil, fmt.Errorf("unexpected read of %s", dir)
}

type call struct {
	args  []string
	input string
}

// fakeHelm returns the chart's objects (or out) for every helm template
// call, or fails as helm does when err is set.
type fakeHelm struct {
	calls []call
	out   string
	err   error
}

func (h *fakeHelm) Helm(_ context.Context, input []byte, args ...string) ([]byte, error) {
	h.calls = append(h.calls, call{args, string(input)})
	if h.err != nil {
		return nil, h.err
	}
	if h.out != "" {
		return []byte(h.out), nil
	}
	return []byte(chartYAML), nil
}

var site1 = Render{SiteRepoDir: repo, RepoPath: "materialized_files", Cluster: "site1"}

func names(refs any) string {
	data, _ := json.Marshal(refs)
	return string(data)
}

func TestPlanRendersLocalChartsAndReportsCoverage(t *testing.T) {
	h := &fakeHelm{}
	result, err := site1.planner(fakeHost{}, h).plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Applications != 2 || len(h.calls) != 1 {
		t.Fatalf("result = %+v, helm calls = %d", result, len(h.calls))
	}
	want := []string{"template", "nico-rest-resources", repo + "/materialized_files/site1/charts/nico-rest",
		"--values", repo + "/materialized_files/site1/assets/nico-rest/values.yaml", "--values", "-",
		"--set-string", "a.b=1", "--namespace", "nico-rest"}
	if strings.Join(h.calls[0].args, " ") != strings.Join(want, " ") || h.calls[0].input != `{"vaultNamespace":"dsx"}` {
		t.Fatalf("helm call = %+v", h.calls[0])
	}
	var stored []string
	for _, entry := range result.Stored {
		stored = append(stored, entry.Engine+":"+entry.Mount+"/"+entry.Path+"["+strings.Join(entry.Fields, ",")+"]")
	}
	// Every Vault*Secret that reads a named entry is listed, with the fields its templates read; the
	// VaultAuth object and the certificate (VaultPKISecret) read none.
	if got := strings.Join(stored, " "); got != "kv-v2:kv/components/nico-rest/db[password,password] kv-v1:services/dsx/clients/nico-rest-site/client[client_id,secret] "+
		"dynamic:transit/export/signing-key/dsx-identity-keys[keys] kv-v2:kv/components/x[v] kv-v2:kv/components/y[] kv-v2:kv/components/absent[] kv-v2:kv/ngc/api-key[]" {
		t.Fatalf("stored = %s", got)
	}
	if len(result.Unresolved) != 0 {
		t.Fatalf("unresolved = %s", names(result.Unresolved))
	}
	notInspected := names(result.NotInspected)
	for _, reason := range []string{"chart nico-rest", "Helm repository or OCI registry", "Kustomize sources are not rendered"} {
		if !strings.Contains(notInspected, reason) {
			t.Errorf("not_inspected lacks %q: %s", reason, notInspected)
		}
	}
}

func TestRenderValidateAndDryRunTouchNothing(t *testing.T) {
	h := &fakeHelm{}
	client := Client{DryRun: true, host: fakeHost{}, helm: h}
	if plan, err := client.SeedPlan(context.Background(), site1, seedOverrides(t, "secrets: []\n")); err != nil || len(plan.Secrets) != 0 || len(h.calls) != 0 {
		t.Fatalf("plan = %+v, err = %v, calls = %d", plan, err, len(h.calls))
	}
	if _, err := (Client{}).SeedPlan(context.Background(), site1, seedOverrides(t, "secrets: []\n")); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("unconnected: err = %v", err)
	}
	for name, mutate := range map[string]func(*Render){
		"relative": func(r *Render) { r.SiteRepoDir = "site" },
		"root":     func(r *Render) { r.SiteRepoDir = "/" },
		"quote":    func(r *Render) { r.SiteRepoDir = "/srv/site'x" },
		"escape":   func(r *Render) { r.RepoPath = "../x" },
		"cluster":  func(r *Render) { r.Cluster = "Site_1" },
	} {
		r := site1
		mutate(&r)
		if err := r.Validate(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if err := site1.Validate(); err != nil {
		t.Fatal(err)
	}
}

// files.sh is what the reader runs on the target: it tells charts, Kustomize
// folders, plain folders and files apart, and reads a folder's YAML with or
// without its subfolders.
func TestFilesScriptReadsChartsFoldersAndSubfolders(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		full := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("chart/Chart.yaml", "name: c\n")
	write("overlay/kustomization.yaml", "resources: []\n")
	write("plain/a.yaml", "kind: A\n")
	write("plain/b.yml", "kind: B\n")
	write("plain/notes.txt", "kind: Ignored\n")
	write("plain/sub/c.yaml", "kind: C\n")
	ctx := context.Background()
	for dir, want := range map[string]string{"chart": "chart", "overlay": "kustomize", "plain": "dir", "plain/a.yaml": "file", "absent": "missing"} {
		if got, err := (localHost{}).Kind(ctx, filepath.Join(root, dir)); err != nil || got != want {
			t.Errorf("%s: kind %q (%v), want %q", dir, got, err, want)
		}
	}
	shallow, err := localHost{}.ReadYAML(ctx, filepath.Join(root, "plain"), false)
	if err != nil {
		t.Fatal(err)
	}
	deep, err := localHost{}.ReadYAML(ctx, filepath.Join(root, "plain"), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		text string
		want []string
	}{{string(shallow), []string{"A", "B"}}, {string(deep), []string{"A", "B", "C"}}} {
		documents, err := decodeDocuments([]byte(c.text))
		var kinds []string
		for _, document := range documents {
			kinds = append(kinds, text(document, "kind"))
		}
		if err != nil || strings.Join(kinds, ",") != strings.Join(c.want, ",") {
			t.Errorf("read %q (%v), want %v", kinds, err, c.want)
		}
	}
	if _, err := (localHost{}).ReadYAML(ctx, filepath.Join(root, "absent"), false); err == nil {
		t.Error("reading a missing folder succeeded")
	}
}

// A chart that helm cannot render hides its objects: the plan names the
// source and fails.
func TestSeedPlanFailsWhenHelmTemplateFails(t *testing.T) {
	h := &fakeHelm{err: errors.New("Error: template: bad\nmore")}
	_, err := Client{host: renderedHost{}, helm: h}.SeedPlan(context.Background(), site1, seedOverrides(t, "secrets: []\n"))
	if err == nil || !strings.Contains(err.Error(), "materialized_files/site1/charts/nico-rest") || !strings.Contains(err.Error(), "helm template failed: Error: template: bad") {
		t.Fatalf("err = %v", err)
	}
}

// Objects that read one entry as different types cannot all be served.
func TestSeedPlanFailsOnAnEntryReadAsTwoTypes(t *testing.T) {
	h := &fakeHelm{out: `
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: a}
spec: {type: kv-v2, mount: kv/components, path: shared, destination: {name: a, create: true, transformation: {templates: {v: {text: '{{ get .Secrets "v" }}'}}}}}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: b}
spec: {type: kv-v1, mount: kv/components, path: shared, destination: {name: b, create: true}}
`}
	overrides := seedOverrides(t, "secrets:\n  - {mount: kv/ngc, path: \"*\", fields: {key: ngc_api_key}}\n")
	if _, err := (Client{host: renderedHost{}, helm: h}).SeedPlan(context.Background(), site1, overrides); err == nil || !strings.Contains(err.Error(), "kv/components/shared as both kv-v2 and kv-v1") {
		t.Fatalf("err = %v", err)
	}
}

// Only Vault*Secret objects that read a named entry are stored; settings
// objects, certificates and secrets the store computes per request are not.
func TestPlanObjectKeepsOnlyObjectsThatReadAnEntry(t *testing.T) {
	app := application{}
	app.Metadata.Name = "app"
	for name, c := range map[string]struct {
		yaml   string
		stored int
		reason string
	}{
		"static":          {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nspec: {type: kv-v1, mount: m, path: p}", 1, ""},
		"GET":             {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultDynamicSecret\nspec: {requestHTTPMethod: GET, mount: transit, path: export/k}", 1, ""},
		"POST":            {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultDynamicSecret\nspec: {requestHTTPMethod: POST, mount: db, path: creds/r}", 0, ""},
		"connection":      {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultConnection\nspec: {address: https://store}", 0, ""},
		"CSI":             {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: CSISecrets\nspec: {}", 0, "unknown operator kind CSISecrets"},
		"global auth":     {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultAuthGlobal\nspec: {}", 0, ""},
		"auth":            {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultAuth\nspec: {method: jwt}", 0, ""},
		"PKI":             {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultPKISecret\nspec: {mount: pki, role: r}", 0, ""},
		"other API":       {"apiVersion: example.com/v1\nkind: VaultStaticSecret\nspec: {type: kv-v2, mount: m, path: p}", 0, ""},
		"v1alpha1":        {"apiVersion: secrets.hashicorp.com/v1alpha1\nkind: VaultStaticSecret\nspec: {type: kv-v2, mount: m, path: p}", 0, "unsupported API version"},
		"PKI v1":          {"apiVersion: secrets.hashicorp.com/v1\nkind: VaultPKISecret\nspec: {mount: pki, role: r}", 0, "unsupported API version"},
		"engine":          {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nspec: {type: kv-v3, mount: m, path: p}", 0, "unsupported secret engine"},
		"no path":         {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nspec: {type: kv-v2, mount: m}", 0, reasonTemplatePath},
		"dynamic name":    {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nspec: {type: kv-v2, mount: m, path: p, destination: {transformation: {templates: {v: {text: '{{ get .Secrets \"a\" }}{{ index .Secrets (printf \"b\") }}'}}}}}", 0, "not a literal string"},
		"range":           {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nspec: {type: kv-v2, mount: m, path: p, destination: {transformation: {templates: {v: {text: '{{ range $k, $v := .Secrets }}{{ $v }}{{ end }}'}}}}}", 0, "cannot follow"},
		"define":          {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nspec: {type: kv-v2, mount: m, path: p, destination: {transformation: {templates: {v: {text: '{{ define \"extra\" }}{{ range .Secrets }}{{ end }}{{ end }}{{ .Secrets.user }}{{ template \"extra\" . }}'}}}}}", 0, "cannot follow"},
		"bad template":    {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nspec: {type: kv-v2, mount: m, path: p, destination: {transformation: {templates: {v: {text: '{{ get .Secrets \"password\" }'}}}}}", 0, "does not parse"},
		"shared template": {"apiVersion: secrets.hashicorp.com/v1beta1\nkind: VaultStaticSecret\nspec: {type: kv-v2, mount: m, path: p, destination: {transformation: {transformationRefs: [{name: t}]}}}", 0, "transformationRefs"},
	} {
		documents, err := decodeDocuments([]byte(c.yaml))
		if err != nil {
			t.Fatal(err)
		}
		var result sitePlan
		planObject(app, documents[0], &result)
		reason := ""
		if len(result.Unresolved) > 0 {
			reason = result.Unresolved[0].Reason
		}
		if len(result.Stored) != c.stored || !strings.Contains(reason, c.reason) || (c.reason == "") != (reason == "") {
			t.Errorf("%s: stored %d, unresolved %q", name, len(result.Stored), reason)
		}
	}
}

// An override may set the KV version only of an entry that no static secret's
// object names: it cannot change the version the render reads.
func TestSeedPlanFailsOnAnOverrideThatChangesAStaticEntrysType(t *testing.T) {
	overrides := seedOverrides(t, `
secrets:
  - {mount: kv/ngc, path: "*", fields: {key: ngc_api_key}}
  - {mount: kv/components, path: "*", fields: {v: random_password, token: random_password}}
  - {type: kv-v1, mount: kv/components, path: x, fields: {v: random_password}}
`)
	_, err := Client{host: renderedHost{}, helm: &fakeHelm{}}.SeedPlan(context.Background(), site1, overrides)
	if err == nil || !strings.Contains(err.Error(), "kv/components/x sets type kv-v1, but the render reads the entry as kv-v2") {
		t.Fatalf("err = %v", err)
	}
	// The dynamic transit export takes the override's type.
	dynamic := seedOverrides(t, `
secrets:
  - {mount: kv/ngc, path: "*", fields: {key: ngc_api_key}}
  - {mount: kv/components, path: "*", fields: {v: random_password, token: random_password}}
  - {type: kv-v2, mount: transit, path: export/signing-key/dsx-identity-keys, fields: {keys: random_password}}
`)
	plan, err := Client{host: renderedHost{}, helm: &fakeHelm{}}.SeedPlan(context.Background(), site1, dynamic)
	if err != nil {
		t.Fatal(err)
	}
	transit := 0
	for _, entry := range plan.Secrets {
		if entry.Mount == "transit" {
			transit++
			if entry.Type != "kv-v2" {
				t.Fatalf("transit entry = %+v", entry)
			}
		}
	}
	if transit != 1 {
		t.Fatalf("the plan has %d transit entries, want 1", transit)
	}
}

// A mount and a path can both hold slashes: kv + components/db and
// kv/components + db are two entries, and an override names one of them.
func TestSeedPlanKeepsEntriesWhoseMountAndPathJoinTheSame(t *testing.T) {
	h := &fakeHelm{out: `
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: a}
spec: {type: kv-v2, mount: kv, path: components/db, destination: {name: a, create: true, transformation: {templates: {v: {text: '{{ get .Secrets "a" }}'}}}}}
---
apiVersion: secrets.hashicorp.com/v1beta1
kind: VaultStaticSecret
metadata: {name: b}
spec: {type: kv-v1, mount: kv/components, path: db, destination: {name: b, create: true, transformation: {templates: {v: {text: '{{ get .Secrets "b" }}'}}}}}
`}
	overrides := seedOverrides(t, `
secrets:
  - {mount: kv/ngc, path: "*", fields: {key: ngc_api_key}}
  - {mount: kv/components, path: db, fields: {b: random_hex32}}
`)
	plan, err := Client{host: renderedHost{}, helm: h}.SeedPlan(context.Background(), site1, overrides)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, entry := range plan.Secrets {
		got[entry.Mount+"|"+entry.Path] = entry.Type + " " + strings.Join(sortedFieldKinds(entry.Fields), ",")
	}
	if got["kv|components/db"] != "kv-v2 a=random_password" || got["kv/components|db"] != "kv-v1 b=random_hex32" {
		t.Fatalf("plan = %v", got)
	}
}

func sortedFieldKinds(fields map[string]string) []string {
	var out []string
	for name, kind := range fields {
		out = append(out, name+"="+kind)
	}
	sort.Strings(out)
	return out
}

// With ignoreMissingValueFiles only a value file that is not there is
// skipped: a failed check or a folder fails the chart's render.
func TestIgnoreMissingValueFilesSkipsOnlyAMissingFile(t *testing.T) {
	h := &fakeHelm{}
	for name, c := range map[string]struct {
		host host
		want string
	}{
		"check fails": {kindHost{renderedHost{}, "", errors.New("ssh: connection lost")}, "check value file optional.yaml"},
		"a folder":    {kindHost{renderedHost{}, "dir", nil}, "is a dir, not a file"},
	} {
		_, err := Client{host: c.host, helm: h}.SeedPlan(context.Background(), site1, seedOverrides(t, "secrets: []\n"))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// kindHost answers kind (or err) for the optional value file.
type kindHost struct {
	renderedHost
	kind string
	err  error
}

func (h kindHost) Kind(ctx context.Context, target string) (string, error) {
	if strings.HasSuffix(target, "/optional.yaml") {
		return h.kind, h.err
	}
	return h.renderedHost.Kind(ctx, target)
}

// A source without path, chart or ref names nothing to read: the plan fails
// rather than miss its objects.
func TestSeedPlanFailsOnASourceWithoutPathChartOrRef(t *testing.T) {
	_, err := Client{host: sourcelessHost{}, helm: &fakeHelm{}}.SeedPlan(context.Background(), site1, seedOverrides(t, "secrets: []\n"))
	if err == nil || !strings.Contains(err.Error(), "names no path, chart or ref") {
		t.Fatalf("err = %v", err)
	}
}

type sourcelessHost struct{ renderedHost }

func (h sourcelessHost) ReadYAML(ctx context.Context, dir string, recurse bool) ([]byte, error) {
	if strings.HasSuffix(dir, "/apps") {
		return []byte("apiVersion: argoproj.io/v1alpha1\nkind: Application\nmetadata: {name: odd}\nspec:\n  source: {repoURL: https://git.example.com/site.git, pth: typo}\n"), nil
	}
	return h.renderedHost.ReadYAML(ctx, dir, recurse)
}

// A field read inside a {{ define }} block counts like any other.
func TestTemplateFieldsReadDefinedTemplates(t *testing.T) {
	fields, err := templateFields(map[string]any{"templates": map[string]any{"v": map[string]any{
		"text": `{{ define "extra" }}{{ .Secrets.token }}{{ end }}{{ .Secrets.user }}{{ template "extra" . }}{{ $.Secrets.password }}{{ get $.Secrets "key" }}`}}})
	sort.Strings(fields)
	if err != nil || strings.Join(fields, ",") != "key,password,token,user" {
		t.Fatalf("fields = %v, err = %v", fields, err)
	}
}

// An Application without a source names nothing to read: the plan fails.
func TestSeedPlanFailsOnAnApplicationWithoutASource(t *testing.T) {
	host := appsHost{renderedHost{}, "apiVersion: argoproj.io/v1alpha1\nkind: Application\nmetadata: {name: odd}\nspec: {destination: {namespace: x}, sorce: {path: typo}}\n"}
	_, err := Client{host: host, helm: &fakeHelm{}}.SeedPlan(context.Background(), site1, seedOverrides(t, "secrets: []\n"))
	if err == nil || !strings.Contains(err.Error(), "names no source") {
		t.Fatalf("err = %v", err)
	}
}

type appsHost struct {
	renderedHost
	apps string
}

func (h appsHost) ReadYAML(ctx context.Context, dir string, recurse bool) ([]byte, error) {
	if strings.HasSuffix(dir, "/apps") {
		return []byte(h.apps), nil
	}
	return h.renderedHost.ReadYAML(ctx, dir, recurse)
}
