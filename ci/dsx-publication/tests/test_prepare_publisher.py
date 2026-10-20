# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify the selected publisher overlay and execute oversized nested scripts."""

import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock


ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("prepare_publisher", ROOT / "prepare-publisher.py")
publisher = importlib.util.module_from_spec(spec)
spec.loader.exec_module(publisher)
SUPPORTED_SOURCE = r'''package nico_lab
import (
 "bytes"
 "encoding/base64"
 "fmt"
 "io"
 "os"
 "strings"
)
func renderBuildImagesScript(req BuildImagesRequest, root, builderName, registryEndpoint string, timeout int, architecture string, makeArgs []string) string {
 buildCommands := renderBuildImagesCommands(req, root, builderName, registryEndpoint, architecture, makeArgs)
	return fmt.Sprintf("timeout %ds bash -c %s\n", timeout, shellQuote(buildCommands))
}
func renderBuildImagesCommands(req BuildImagesRequest, root, builderName, registryEndpoint, architecture string, makeArgs []string) string {
 sourceBuild := root
 return fmt.Sprintf(`%s
dante_nico_with_public_nvcr_auth "${registry_endpoint}" bash -c %s
`, publicNVCRBuildAuth, shellQuote(sourceBuild))
}
func runLocalScript(script string, env map[string]string, stream bool) (string, error) {
	command := dante_exec.Command("bash", "-c", remoteShellPrefix()+script)
 if len(env) > 0 && dante_exec.DefaultExecMode != "dry-run" {
  command.Env = os.Environ()
  for key, value := range env { command.Env = append(command.Env, key+"="+value) }
 }
 var output bytes.Buffer
 command.Stdout = &output
 command.Stderr = &output
 if stream {
  combined := io.MultiWriter(&output, os.Stdout)
  command.Stdout = combined
  command.Stderr = combined
 }
 err := command.Run()
 return output.String(), err
}
'''

# Exact runLocalScript implementation introduced by the historical 5a2c377e
# source. It fixes the outer execution but not the nested wrappers.
FILE_EXECUTOR = r'''func runLocalScript(script string, env map[string]string, stream bool) (string, error) {
	script = remoteShellPrefix() + script
	command := dante_exec.Command("bash", "-c", script)
	dryRun := dante_exec.DefaultExecMode == "dry-run" || dante_exec.DefaultExecMode == "record"
	if !dryRun {
		// Large generated scripts exceed the OS argument limit. A private file
		// also keeps stdin at EOF for child commands, unlike passing Bash the
		// script on stdin. Dry-run keeps the full script in the action log.
		scriptFile, err := os.CreateTemp("", "dante-nico-script-*.sh")
		if err != nil {
			return "", fmt.Errorf("create local NICo script: %w", err)
		}
		defer os.Remove(scriptFile.Name())
		if _, err := io.WriteString(scriptFile, script); err != nil {
			scriptFile.Close()
			return "", fmt.Errorf("write local NICo script: %w", err)
		}
		if err := scriptFile.Close(); err != nil {
			return "", fmt.Errorf("close local NICo script: %w", err)
		}
		command = dante_exec.Command("bash", "--", scriptFile.Name())
	}
	if len(env) > 0 && !dryRun {
		command.Env = os.Environ()
		for key, value := range env {
			command.Env = append(command.Env, key+"="+value)
		}
	}
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if stream {
		combined := io.MultiWriter(&output, os.Stdout)
		command.Stdout = combined
		command.Stderr = combined
	}
	err := command.Run()
	return output.String(), err
}'''

CATALOG_SOURCE = '''package imagecatalog
import ("context"; "fmt")
func publishGroup(ctx context.Context, c types.Config, group string, result *types.Result) error {
\tsource := c.Sources[group]
\t_ = source
\treturn fallback()
}
'''

CACHE_SOURCE = r'''package imagecache
import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)
func Pull(reference, platform, localReference string) (bool, error) {
	if danteexec.DefaultExecMode == "dry-run" {
        return false, nil
    }
    command := danteexec.Command("bash", "-c", ShellHelpers()+"\ndante_pull_cached_image "+Quote(reference)+" "+Quote(platform)+" "+Quote(localReference))
    command.Stdout = os.Stdout
    command.Stderr = os.Stderr
	err := command.Run()
	var exit *exec.ExitError
    if errors.As(err, &exit) && exit.ExitCode() == 3 { return false, nil }
    if err != nil { return false, fmt.Errorf("pull registry image %s: %w", reference, err) }
    return true, nil
}
'''


@unittest.skipUnless(shutil.which("gofmt"), "Go toolchain is required for publisher overlays")
class PublisherPreparationTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="dante-publisher-adapter-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        self.source, self.run = self.root / "source", self.root / "run"
        self.client = self.source / publisher.SOURCE_FILE
        self.client.parent.mkdir(parents=True)
        self.client.write_text(SUPPORTED_SOURCE)
        for relative, text in ((publisher.CATALOG_FILE, CATALOG_SOURCE), (publisher.CACHE_FILE, CACHE_SOURCE),
                               (publisher.PXE_FILE, (ROOT.parents[1] / publisher.PXE_FILE).read_text()),
                               (publisher.BMC_IDENTITY_FILE, "package nico_vm\nconst BMCImageCacheIdentityVersion = 1\n")):
            path = self.source / relative
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text)
        (self.run / "reports").mkdir(parents=True)
        (self.run / "reports/source.json").write_text(json.dumps({"publisher_commit": "a" * 40}))

    def test_overlay_is_repeatable_and_records_both_sources_without_mutating_checkout(self):
        original = self.client.read_bytes()
        path = publisher.prepare(self.source, self.run)
        overlay = json.loads(path.read_text())
        replacement = Path(overlay["Replace"][str(self.client)]).read_bytes()
        report = (self.run / "reports/publisher-adapter.json").read_bytes()
        data = json.loads(report)
        self.assertTrue(data["complete"])
        self.assertEqual(data["publisher_commit"], "a" * 40)
        self.assertEqual(data["files"][0]["source_sha256"], hashlib.sha256(original).hexdigest())
        self.assertEqual(data["files"][0]["compiled_sha256"], hashlib.sha256(replacement).hexdigest())
        self.assertEqual(len(data["files"]), 4)
        self.assertEqual(len(overlay["Replace"]), 4)
        self.assertEqual(self.client.read_bytes(), original)
        self.assertNotEqual(replacement, original)
        self.assertEqual(subprocess.run(["gofmt"], input=replacement, capture_output=True, check=True).stdout,
                         replacement)
        publisher.prepare(self.source, self.run)
        self.assertEqual((self.run / "reports/publisher-adapter.json").read_bytes(), report)
        self.assertIn(b'renderPublicationScriptFile(fmt.Sprintf("timeout %ds bash", timeout), buildCommands)', replacement)
        self.assertIn(b'renderPublicationScriptFile("dante_nico_with_public_nvcr_auth \\"${registry_endpoint}\\" bash", sourceBuild)', replacement)

    def test_repository_publisher_sources_remain_compatible_with_the_ci_overlay(self):
        # The repository carries the publisher itself. Test its real execution
        # boundaries as well as fixtures, so refactors cannot strand publication CI.
        repository = ROOT.parents[1]
        paths = (publisher.SOURCE_FILE, publisher.CATALOG_FILE, publisher.CACHE_FILE, publisher.PXE_FILE)
        if not all((repository / relative).is_file() for relative in paths):
            self.skipTest("This workflow checkout does not contain the DSX publisher sources")
        originals = {relative: (repository / relative).read_bytes() for relative in paths}
        overlay = json.loads(publisher.prepare(repository, self.run).read_text())
        self.assertEqual(set(overlay["Replace"]), {str(repository / relative) for relative in paths})
        for relative, original in originals.items():
            with self.subTest(source=str(relative)):
                self.assertEqual((repository / relative).read_bytes(), original)
                compiled = Path(overlay["Replace"][str(repository / relative)]).read_bytes()
                self.assertNotEqual(compiled, original)
        report = json.loads((self.run / "reports/publisher-adapter.json").read_text())
        self.assertEqual({item["path"]: item["source_sha256"] for item in report["files"]},
                         {path.as_posix(): hashlib.sha256(value).hexdigest() for path, value in originals.items()})

    def test_fail_fast_overlay_accepts_current_publisher_without_changing_recipes(self):
        repository = ROOT.parents[1]
        overlay = json.loads(publisher.prepare(repository, self.run, fail_fast=True).read_text())["Replace"]
        report = json.loads((self.run / "reports/publisher-adapter.json").read_text())
        self.assertTrue(report["fail_fast"])
        self.assertEqual(len(overlay), 6)
        for relative in (publisher.BATCH_FILE, publisher.CATALOG_CONFIG_FILE):
            self.assertEqual((repository / relative).read_bytes(), Path(overlay[str(repository / relative)]).read_bytes())

    def test_historical_pxe_renderer_gets_recipe_fix_without_new_embed_files(self):
        original = (ROOT / "tests/fixtures/pxe-build-3eb.go").read_bytes()
        self.assertEqual(hashlib.sha256(original).hexdigest(),
                         "383773f35e63cc7951b98f74c81fc5036d6de086e6e1e14b72eb15225bfa9fdb")
        source = self.source / publisher.PXE_FILE
        source.write_bytes(original)
        self.assertFalse((self.source / publisher.PXE_HELPER).exists())
        overlay = json.loads(publisher.prepare(self.source, self.run).read_text())["Replace"]
        compiled = Path(overlay[str(source)]).read_text()
        self.assertIn('var pxeBuilderAdapter = "', compiled)
        self.assertNotIn("//go:embed assets/pxe/prepare-builder.py", compiled)
        self.assertIn("mkdir -p /usr/x86_64-linux-gnu/bin", compiled)
        self.assertIn('--file "${root}/target/dante-pxe/Dockerfile.pxe-build-container"', compiled)
        self.assertEqual(source.read_bytes(), original)
        self.assertFalse((self.source / publisher.PXE_HELPER).exists())
        with self.assertRaisesRegex(ValueError, "Unsupported PXE publisher renderer"):
            publisher.transform_pxe(original.decode().replace("docker buildx build", "other-builder build"))

    def test_bundle_only_overlay_blocks_private_builds_without_changing_checkout(self):
        repository = ROOT.parents[1]
        relative = Path("src/dante/pkg/dsx/imagecache/shell.go")
        original = (repository / relative).read_bytes()
        overlay = json.loads(publisher.prepare(repository, self.run, fail_fast=True,
                                               require_private_images=True).read_text())["Replace"]
        self.assertEqual(len(overlay), 7)
        transformed = Path(overlay[str(repository / relative)]).read_bytes()
        self.assertIn(b"private source builds are disabled for bundle workers", transformed)
        self.assertEqual((repository / relative).read_bytes(), original)
        subprocess.run(["gofmt"], input=transformed, capture_output=True, check=True)
        self.assertTrue(json.loads((self.run / "reports/publisher-adapter.json").read_text())["require_private_images"])
        manual = json.loads(publisher.prepare(repository, self.run, fail_fast=True).read_text())["Replace"]
        self.assertNotIn(str(repository / relative), manual)

    def test_vm_overlay_embeds_host_fix_without_mutating_pinned_source(self):
        current = (ROOT.parents[1] / publisher.VM_CONFIGURE_FILE).read_text()
        host_selection = ('    # Both BMC roles run on the host CPU; only the DPU OS remains ARM64.\n'
                          '    # macOS names the same ARM64 architecture arm64; Linux artifacts use aarch64.\n'
                          '    arch = {"x86_64":"x86_64", "aarch64":"aarch64", "arm64":"aarch64"}[platform.machine()]\n')
        original = current.replace(host_selection, "", 1).replace(
            '            bmc_arch = arch\n',
            '            bmc_arch = vm["image"]["build"]["args"]["nico_bmc_arch"]\n', 1).replace(
            '    registry, repository = config["registry"].split("/", 1)\n',
            '\n'.join(host_selection.splitlines()[1:]) + '\n    registry, repository = config["registry"].split("/", 1)\n', 1)
        self.assertEqual(hashlib.sha256(original.encode()).hexdigest(), publisher.VM_CONFIGURE_SHA256)
        source = self.source / publisher.VM_CONFIGURE_FILE
        source.parent.mkdir(parents=True, exist_ok=True)
        source.write_text(original)
        ordinary = json.loads(publisher.prepare(self.source, self.run).read_text())["Replace"]
        self.assertNotIn(str(source), ordinary)
        overlay_path = publisher.prepare(self.source, self.run, vm_images=True)
        overlay = json.loads(overlay_path.read_text())["Replace"]
        self.assertEqual(Path(overlay[str(source)]).read_text(), current)
        self.assertEqual(source.read_text(), original)
        self.assertTrue(json.loads((self.run / "reports/publisher-adapter.json").read_text())["vm_images"])
        # Exercise Go's actual embed path, not just the overlay JSON mapping.
        (self.source / "main.go").write_text('package main\nimport (_ "embed"; "fmt")\n'
            '//go:embed ' + publisher.VM_CONFIGURE_FILE.as_posix() + '\nvar adapter string\n'
            'func main() { fmt.Print(adapter) }\n')
        result = subprocess.run(["go", "run", "-overlay", str(overlay_path), "main.go"], cwd=self.source,
                                capture_output=True, text=True, timeout=90)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, current)
        with self.assertRaisesRegex(ValueError, "Unsupported VM host adapter"):
            publisher.transform_vm_configure(original + "\n# unreviewed source change\n")

    def test_older_batch_gets_failure_control_and_keeps_report_before_stop(self):
        original = '''package main
func run() {
\tif err := flags.Parse(args); err != nil { return err }
\tfor index, selection := range settings {
\t\tsettings[index] = invocation.Tasks.PublishDsxImages
\t\tmergeResult(&result, profile, index+1, len(settings) > 1)
\t\tif len(settings) > 1 {
\t\t\tif err := writeReport(profileReportPath(reportPath, index+1), profile); err != nil {
\t\t\t\tfailures = append(failures, err)
\t\t\t}
\t\t}
\t\tif err := writeAggregate(progress); err != nil {
\t\t\treturn errors.Join(append(failures, err)...)
\t\t}
\t}
}
'''
        adapted = publisher.transform_fail_fast(original, "batch").decode()
        self.assertIn('flags.Bool("fail-fast", false,', adapted)
        self.assertIn('settings[index].FailFast = failFast', adapted)
        self.assertLess(adapted.index('writeAggregate(progress)'), adapted.index('if profileFailed &&'))
        self.assertEqual(adapted.encode(), publisher.transform_fail_fast(adapted, "batch"))
        with self.assertRaisesRegex(ValueError, "Unsupported batch progress report"):
            publisher.transform_fail_fast(original.replace('writeAggregate(progress)', 'writeAggregate(other)'), "batch")
        with self.assertRaisesRegex(ValueError, "Unsupported existing fail-fast"):
            publisher.transform_fail_fast(adapted.replace('settings[index].FailFast = failFast', '// missing propagation'), "batch")

    def test_older_catalog_stops_after_recording_the_failed_group(self):
        original = '''package imagecatalog
func Publish() {
\tfor _, group := range c.Groups {
\t\tif err := ctx.Err(); err != nil { break }
\t\terr := publishGroup(group)
\t\tif err != nil {
\t\t\tfmt.Fprintf(os.Stderr, "DSX group %s failed: %v\\n", group, err)
\t\t}
\t\twritePublicationResult(c.WorkDir, result)
\t}
\tresult.Complete = len(failures) == 0
}
'''
        adapted = publisher.transform_fail_fast(original, "catalog").decode()
        self.assertIn('enabled(c.FailFast, false)', adapted)
        self.assertIn('result.Images[index].Status = "skipped"', adapted)
        self.assertLess(adapted.index('writePublicationResult'), adapted.index('if stopAfterGroup {\n\t\t\tbreak'))
        self.assertEqual(adapted.encode(), publisher.transform_fail_fast(adapted, "catalog"))
        config = publisher.transform_fail_fast('package types\ntype Config struct {\n}\n', "config").decode()
        self.assertIn('yaml:"fail_fast" default:"false"', config)

    def test_unknown_or_ambiguous_source_shapes_fail_before_producing_build_inputs(self):
        original = self.client.read_text()
        for old, _ in publisher.REPLACEMENTS:
            for modified in (original.replace(old, "/* unsupported upstream change */"), original + "\n" + old):
                with self.subTest(anchor=old):
                    self.client.write_text(modified)
                    with self.assertRaisesRegex(ValueError, "Unsupported NICo"):
                        publisher.prepare(self.source, self.run)
                    self.assertFalse((self.run / "publisher-overlay.json").exists())
                    self.assertFalse((self.run / "reports/publisher-adapter.json").exists())

    def test_rejects_missing_source_symlinks_invalid_provenance_and_source_output(self):
        with self.assertRaisesRegex(ValueError, "outside"):
            publisher.prepare(self.source, self.source / "output")
        (self.run / "reports/source.json").write_text('{"publisher_commit":"dev"}')
        with self.assertRaisesRegex(ValueError, "immutable publisher_commit"):
            publisher.prepare(self.source, self.run)
        self.client.unlink()
        with self.assertRaisesRegex(ValueError, "regular file"):
            publisher.prepare(self.source, self.run)
        self.client.symlink_to(ROOT / "prepare-publisher.py")
        with self.assertRaisesRegex(ValueError, "regular file"):
            publisher.prepare(self.source, self.run)

    def test_already_adapted_source_requires_review(self):
        patched = publisher.transform(self.client.read_text())
        with self.assertRaisesRegex(ValueError, "already defines"):
            publisher.transform(patched.decode())

    def test_unqualified_bmc_sources_fail_before_producing_build_inputs(self):
        path = self.source / publisher.BMC_IDENTITY_FILE
        for content in (None, "package nico_vm\n", "package nico_vm\nconst BMCImageCacheIdentityVersion = 2\n"):
            with self.subTest(content=content):
                if content is None:
                    path.unlink()
                else:
                    path.write_text(content)
                with self.assertRaisesRegex(ValueError, "Unsupported publisher BMC cache identity.*source_ref=main"):
                    publisher.prepare(self.source, self.run)
                self.assertFalse((self.run / "publisher-overlay.json").exists())
                self.assertFalse((self.run / "publisher-adapter").exists())

    def test_reviewed_file_executor_is_preserved_while_nested_wrappers_are_fixed(self):
        source = SUPPORTED_SOURCE[:SUPPORTED_SOURCE.index("func runLocalScript(")] + FILE_EXECUTOR + "\n"
        patched = publisher.transform(source).decode()
        self.assertIn(FILE_EXECUTOR, patched)
        self.assertNotIn("timeout %ds bash -c", patched)
        self.assertNotIn('dante_nico_with_public_nvcr_auth "${registry_endpoint}" bash -c', patched)
        with self.assertRaisesRegex(ValueError, "Unsupported NICo"):
            publisher.transform(source.replace('"bash", "--", scriptFile.Name()', '"bash", "-c", scriptFile.Name()'))

    def test_unsupported_catalog_or_cache_fails_before_any_overlay_is_written(self):
        for relative, text in ((publisher.CATALOG_FILE, CATALOG_SOURCE), (publisher.CACHE_FILE, CACHE_SOURCE)):
            path = self.source / relative
            path.write_text("package unsupported\n")
            with self.subTest(file=str(relative)), self.assertRaisesRegex(ValueError, "Unsupported"):
                publisher.prepare(self.source, self.run)
            self.assertFalse((self.run / "publisher-overlay.json").exists())
            self.assertFalse((self.run / "publisher-adapter").exists())
            path.write_text(text)

    def test_group_cache_checks_skip_source_work_and_preserve_errors_and_platforms(self):
        adapted = publisher.transform_catalog(CATALOG_SOURCE).decode()
        functions = adapted[adapted.index("func publishGroup("):].replace("types.Config", "Config").replace("types.Result", "Result")
        harness = r'''package main
import ("context"; "errors"; "fmt"; "reflect"; "testing")
type Config struct { Sources map[string]string; Platform, NicoTarget string; IncludeDPFPXE *bool }
type Image struct { Key, Group, Reference, Platform string; InputDerived bool; Source struct{Revision string} }
type Result struct { Images []Image }
var imagecache struct { InspectContext func(context.Context, string, string, map[string]string) (bool, error) }
var nico_vm struct {
 DPFBMCExpectedLabels func()(map[string]string,error)
 BMCExpectedLabels func(string)(map[string]string,error)
}
var fallbacks int
func fallback() error { fallbacks++; return nil }
func TestGroupCache(t *testing.T) {
 denied := errors.New("registry access denied")
 c := Config{Platform:"linux/arm64", NicoTarget:"images-all"}
 cases := []struct {
  name, group string; images []Image; missing, bad string; wantError error; wantCalls []string; fallback int
 }{
  {"all-hit-no-source", "vm-support", []Image{{Key:"shim",Group:"vm-support",Reference:"shim:1",Platform:"linux/arm64"}}, "", "", nil, []string{"shim:1|linux/arm64"}, 0},
  {"multiarch-and-explicit", "nico", []Image{{Key:"nico",Group:"nico",Reference:"nico:1"},{Key:"agent",Group:"nico",Reference:"agent:1",Platform:"linux/arm64"}}, "", "", nil, []string{"nico:1|linux/amd64","nico:1|linux/arm64","agent:1|linux/arm64"}, 0},
  {"miss-still-pulls-other-images", "nico", []Image{{Key:"a",Group:"nico",Reference:"a:1",Platform:"linux/arm64"},{Key:"b",Group:"nico",Reference:"b:1",Platform:"linux/arm64"}}, "a:1", "", nil, []string{"a:1|linux/arm64","b:1|linux/arm64"}, 1},
  {"registry-error-no-build", "nico", []Image{{Key:"a",Group:"nico",Reference:"a:1",Platform:"linux/arm64"}}, "", "a:1", denied, []string{"a:1|linux/arm64"}, 0},
  {"unresolved-input-fallback", "vm-support", []Image{{Key:"generated",Group:"vm-support",InputDerived:true},{Key:"known",Group:"vm-support",Reference:"known:1"}}, "", "", nil, []string{"known:1|linux/arm64"}, 1},
  {"resolved-input-hit", "vm-support", []Image{{Key:"generated",Group:"vm-support",Reference:"generated:inputs",InputDerived:true}}, "", "", nil, []string{"generated:inputs|linux/arm64"}, 0},
  {"other-group-not-pulled", "vm-support", []Image{{Key:"other",Group:"nico",Reference:"other:1"}}, "", "", nil, nil, 1},
 }
 for _, tc := range cases { t.Run(tc.name,func(t *testing.T){
  fallbacks=0; var calls []string
  ctx:=context.WithValue(context.Background(),"test","value")
  imagecache.InspectContext=func(got context.Context,ref,platform string,labels map[string]string)(bool,error){
   if got!=ctx || len(labels)!=0 {t.Fatal("context or local reference changed")}
   calls=append(calls,ref+"|"+platform)
   if ref==tc.bad{return false,denied};return ref!=tc.missing,nil
  }
  err:=publishGroup(ctx,c,tc.group,&Result{tc.images})
  if !errors.Is(err,tc.wantError)||fallbacks!=tc.fallback||!reflect.DeepEqual(calls,tc.wantCalls){t.Fatalf("error=%v fallbacks=%d calls=%v",err,fallbacks,calls)}
 }) }
 enabled:=true; pxeConfig:=c; pxeConfig.IncludeDPFPXE=&enabled; fallbacks=0; pulls:=0
 imagecache.InspectContext=func(context.Context,string,string,map[string]string)(bool,error){pulls++;return true,nil}
 err:=publishGroup(context.Background(),pxeConfig,"nico",&Result{[]Image{{Key:"artifact",Group:"nico",Reference:"artifact:1",Platform:"linux/arm64"}}})
 if err!=nil||fallbacks!=1||pulls!=1{t.Fatalf("PXE artifact extraction must remain enabled: %v %d %d",err,fallbacks,pulls)}
 for _, image := range []Image{{Key:"missing",Group:"nico"},{Key:"wrong-platform",Group:"nico",Reference:"a:1",Platform:"windows/amd64"}} {
  fallbacks=0
  imagecache.InspectContext=func(context.Context,string,string,map[string]string)(bool,error){t.Fatal("invalid inventory was pulled");return false,nil}
  if publishGroup(context.Background(),c,"nico",&Result{[]Image{image}})==nil||fallbacks!=0{t.Fatal("invalid inventory built")}
 }
 for _, during := range []bool{false,true} {
  ctx,cancel:=context.WithCancel(context.Background());defer cancel();fallbacks=0;calls:=0
  if !during{cancel()}
  imagecache.InspectContext=func(context.Context,string,string,map[string]string)(bool,error){calls++;cancel();return true,nil}
  err:=publishGroup(ctx,c,"nico",&Result{[]Image{{Key:"a",Group:"nico",Reference:"a:1",Platform:"linux/arm64"}}})
  if !errors.Is(err,context.Canceled)||fallbacks!=0||(!during&&calls!=0){t.Fatalf("cancelled publication: %v %d %d",err,fallbacks,calls)}
 }
}
func TestBMCProvenanceBeforeGroupReuse(t *testing.T) {
 denied:=errors.New("registry access denied")
 mismatch:=errors.New("missing or incorrect source/patch labels")
 for _,key:=range []string{"nico-dpf-bmc-mock","nico-vm-bmc-mock"} {
  for _,tc:=range []struct{name string;found bool;inspectError,identityError error;wantBuild int}{
   {"valid-hit",true,nil,nil,0},
   {"wrong-or-missing-labels",false,mismatch,nil,0},
   {"qualified-reference-missing",false,nil,nil,1},
   {"auth-error",false,denied,nil,0},
   {"invalid-source-identity",false,nil,mismatch,0},
  } {t.Run(key+"/"+tc.name,func(t *testing.T){
   ctx:=context.WithValue(context.Background(),"identity","selected-source")
   image:=Image{Key:key,Group:"vm-support",Reference:"bmc:source-inputs-new-recipe",Platform:"linux/arm64"}
   image.Source.Revision="selected-amd-source"
   fallbacks=0;inspections:=0;identities:=0
   expected:=map[string]string{"revision":"source", "patch":"sha256"}
   imagecache.InspectContext=func(got context.Context,ref,platform string,labels map[string]string)(bool,error){
    inspections++
    if got!=ctx||ref!=image.Reference||platform!=image.Platform||!reflect.DeepEqual(labels,expected){t.Fatal("metadata/provenance inputs changed")}
    return tc.found,tc.inspectError
   }
   nico_vm.DPFBMCExpectedLabels=func()(map[string]string,error){
    identities++;if key!="nico-dpf-bmc-mock"{t.Fatal("used DPF identity for selected AMD source")};return expected,tc.identityError
   }
   nico_vm.BMCExpectedLabels=func(revision string)(map[string]string,error){
    identities++;if key!="nico-vm-bmc-mock"||revision!=image.Source.Revision{t.Fatal("lost selected AMD source identity")};return expected,tc.identityError
   }
   err:=publishGroup(ctx,Config{Platform:image.Platform},"vm-support",&Result{[]Image{image}})
   want:=tc.identityError;if want==nil{want=tc.inspectError}
   wantInspections:=1;if tc.identityError!=nil{wantInspections=0}
   if !errors.Is(err,want)||fallbacks!=tc.wantBuild||identities!=1||inspections!=wantInspections{
    t.Fatalf("error=%v builds=%d identities=%d inspections=%d",err,fallbacks,identities,inspections)
   }
  })}
 }
}
'''
        self.run_go_test(harness + functions)

    def test_cache_pull_context_retains_missing_error_and_cancellation_semantics(self):
        adapted = publisher.transform_cache(CACHE_SOURCE).decode()
        functions = adapted[adapted.index("func Pull("):adapted.index("// InspectContext")]
        harness = r'''package main
import("context";"errors";"fmt";"os";"os/exec";"strings";"testing";"time")
var danteexec=struct{DefaultExecMode string;CommandContext func(context.Context,string,...string)*exec.Cmd}{CommandContext:exec.CommandContext}
func Quote(s string)string{return "'"+strings.ReplaceAll(s,"'","'\"'\"'")+"'"}
func ShellHelpers()string{return `dante_pull_cached_image(){ case "$1" in hit) return 0;; missing) return 3;; denied) return 5;; wait) exec sleep 30;; esac; }`}
func TestPullContext(t *testing.T){
 for _,tc:=range []struct{ref string;found,fail bool}{{"hit",true,false},{"missing",false,false},{"denied",false,true}}{
  found,err:=PullContext(context.Background(),tc.ref,"linux/arm64","")
  if found!=tc.found||(err!=nil)!=tc.fail{t.Fatalf("%s: %v %v",tc.ref,found,err)}
 }
 if found,err:=Pull("hit","linux/arm64","");!found||err!=nil{t.Fatalf("legacy Pull: %v %v",found,err)}
 ctx,cancel:=context.WithTimeout(context.Background(),50*time.Millisecond);defer cancel()
 if found,err:=PullContext(ctx,"wait","linux/arm64","");found||!errors.Is(err,context.DeadlineExceeded){t.Fatalf("deadline: %v %v",found,err)}
}
'''
        self.run_go_test(harness + functions)

    def test_metadata_inspector_cancellation_kills_children_and_dry_run_does_no_work(self):
        adapted = publisher.transform_cache(CACHE_SOURCE).decode()
        functions = adapted[adapted.index("// InspectContext"):]
        harness = r'''package main
import("context";"encoding/json";"errors";"fmt";"os";"os/exec";"path/filepath";"syscall";"testing";"time")
var danteexec=struct{DefaultExecMode string;RecordActionEvent func(string,map[string]any)error}{
 RecordActionEvent:func(string,map[string]any)error{return nil},
}
func TestInspect(t *testing.T){
 dir:=t.TempDir();t.Setenv("DOCKER_CONFIG",dir);t.Setenv("PATH",dir+string(os.PathListSeparator)+os.Getenv("PATH"))
 tool:=filepath.Join(dir,"python3")
 script:=`#!/bin/sh
case "$3" in
 hit) exit 0;;
 missing) exit 3;;
 denied) exit 5;;
 wait) (sleep 1; touch "$DOCKER_CONFIG/orphan-work") & wait;;
 *) exit 90;;
esac
`
 if err:=os.WriteFile(tool,[]byte(script),0700);err!=nil{t.Fatal(err)}
 for _,tc:=range []struct{ref string;found,fail bool}{{"hit",true,false},{"missing",false,false},{"denied",false,true}}{
  found,err:=InspectContext(context.Background(),tc.ref,"linux/arm64",nil)
  if found!=tc.found||(err!=nil)!=tc.fail{t.Fatalf("%s: %v %v",tc.ref,found,err)}
 }
 ctx,cancel:=context.WithTimeout(context.Background(),50*time.Millisecond);defer cancel()
 if found,err:=InspectContext(ctx,"wait","linux/arm64",nil);found||!errors.Is(err,context.DeadlineExceeded){t.Fatalf("deadline: %v %v",found,err)}
 time.Sleep(1200*time.Millisecond)
 if _,err:=os.Stat(filepath.Join(dir,"orphan-work"));!os.IsNotExist(err){t.Fatalf("inspector child survived cancellation: %v",err)}
 t.Setenv("DOCKER_CONFIG","")
 if _,err:=InspectContext(context.Background(),"hit","linux/arm64",nil);err==nil{t.Fatal("missing scoped auth accepted")}
 for _,mode:=range []string{"dry-run","record"}{
  danteexec.DefaultExecMode=mode
  if found,err:=InspectContext(context.Background(),"denied","linux/arm64",nil);found||err!=nil{t.Fatalf("%s performed work: %v %v",mode,found,err)}
 }
}
'''
        self.run_go_test(harness + functions)

    def run_go_test(self, content):
        path = self.root / "adapter_test.go"
        path.write_text(content)
        env = dict(os.environ, GOCACHE=str(self.root / "go-cache"), GOTOOLCHAIN="local")
        result = subprocess.run(["go", "test", "-v", str(path)], env=env, capture_output=True, text=True, timeout=120)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_large_scripts_preserve_stdin_env_output_failure_and_cleanup(self):
        """Compile the adapted Go executor/helper against a small os/exec seam."""
        patched = publisher.transform(self.client.read_text()).decode()
        functions = patched[patched.index("func runLocalScript("):]
        harness = r'''package main
import (
 "bytes"
 "encoding/base64"
 "fmt"
 "io"
 "os"
 "os/exec"
 "strings"
)
type testCommand struct { *exec.Cmd; dry bool }
func (c *testCommand) Run() error {
 if c.dry { return nil }
 info, err := os.Stat(c.Args[len(c.Args)-1])
 if err != nil { return err }
 if info.Mode().Perm() != 0600 { return fmt.Errorf("script mode is %o", info.Mode().Perm()) }
 return c.Cmd.Run()
}
var dante_exec = struct {
 DefaultExecMode string
 Command func(string, ...string) *testCommand
}{}
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func remoteShellPrefix() string { return "set -euo pipefail\n" }
func main() {
 dante_exec.Command = func(name string, args ...string) *testCommand {
  return &testCommand{exec.Command(name, args...), dante_exec.DefaultExecMode == "dry-run" || dante_exec.DefaultExecMode == "record"}
 }
 mode := os.Args[1]
 script := strings.Repeat("# oversized generated payload\n", 16000) + `
if IFS= read -r unexpected; then echo "child consumed script stdin"; exit 91; fi
printf 'stdout:%s:%s\n' "${DANTE_VALUE}" "${DANTE_AUTH:-none}"
printf 'stderr\n' >&2
`
 if mode == "nested" || mode == "failure" {
  if mode == "failure" { script += "exit 23\n" }
  script = `dante_nico_with_public_nvcr_auth() {
 [ "$1" = registry.example ] || return 92
 shift
 DANTE_AUTH=wrapped "$@"
}
` + renderPublicationScriptFile("dante_nico_with_public_nvcr_auth registry.example bash", script)
  script = renderPublicationScriptFile("timeout 30s bash", script)
 }
 if mode == "dry-run" || mode == "record" {
  dante_exec.DefaultExecMode = mode
  script += "touch " + shellQuote(os.Getenv("FORBIDDEN")) + "\n"
 }
 output, err := runLocalScript(script, map[string]string{"DANTE_VALUE":"value with spaces"}, mode == "stream")
 fmt.Print(output)
 if err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
}
'''
        harness_path = self.root / "harness.go"
        harness_path.write_text(harness + functions)
        binary = self.root / "executor"
        build_env = dict(os.environ, GOCACHE=str(self.root / "go-cache"), GOTOOLCHAIN="local")
        subprocess.run(["go", "build", "-o", str(binary), str(harness_path)], env=build_env,
                       capture_output=True, check=True, timeout=120)
        tools = self.root / "tools"
        tools.mkdir()
        # Exercise the nested timeout process boundary portably. The real Linux
        # timeout remains unchanged in the adapted renderer.
        (tools / "timeout").write_text('#!/bin/sh\n[ "$1" = 30s ] || exit 93\nshift\nexec "$@"\n')
        (tools / "timeout").chmod(0o755)
        for mode in ("normal", "nested", "stream", "failure", "dry-run", "record"):
            with self.subTest(mode=mode):
                temporary_scripts = self.root / ("scripts-" + mode)
                temporary_scripts.mkdir()
                forbidden = self.root / "should-not-exist"
                env = dict(os.environ, TMPDIR=str(temporary_scripts), FORBIDDEN=str(forbidden),
                           PATH=str(tools) + os.pathsep + os.environ["PATH"])
                result = subprocess.run([str(binary), mode], env=env, capture_output=True, text=True, timeout=30)
                self.assertEqual(result.returncode, 1 if mode == "failure" else 0, result.stderr)
                if mode not in ("dry-run", "record"):
                    self.assertIn("stdout:value with spaces:", result.stdout)
                    self.assertIn("stderr\n", result.stdout)
                if mode in ("nested", "failure"):
                    self.assertIn("stdout:value with spaces:wrapped", result.stdout)
                if mode == "failure":
                    self.assertIn("exit status 23", result.stderr)
                self.assertEqual(list(temporary_scripts.iterdir()), [])
                self.assertFalse(forbidden.exists())


class PublishedImageMetadataTests(unittest.TestCase):
    reference = "nvcr.io/example/team/image:canonical"

    def inspect(self, manifest, config=None, platform="linux/arm64", expected=None, reference=None):
        registry = mock.Mock()
        registry._inspect.side_effect = [None if manifest is None else json.dumps(manifest).encode(),
                                        json.dumps(config).encode()]
        result = publisher.inspect_image(reference or self.reference, platform, expected, "auth.json", registry)
        return result, registry

    def test_metadata_only_hit_uses_immutable_config_for_selected_platform(self):
        digest = "sha256:" + "a" * 64
        manifest = {"schemaVersion": 2, "manifests": [
            {"digest": "sha256:" + "b" * 64, "platform": {"os": "linux", "architecture": "amd64"}},
            {"digest": digest, "platform": {"os": "linux", "architecture": "arm64", "variant": "v8"}},
            {"digest": "sha256:" + "c" * 64, "platform": {"os": "unknown", "architecture": "unknown"}},
        ]}
        labels = {"org.opencontainers.image.revision": "source", "io.dante.bmc.runtime-patch.sha256": "patch"}
        config = {"os": "linux", "architecture": "arm64", "config": {"Labels": labels}}
        found, registry = self.inspect(manifest, config, expected=labels)
        self.assertTrue(found)
        self.assertEqual(registry._inspect.call_args_list, [mock.call(self.reference),
                         mock.call("nvcr.io/example/team/image@" + digest, config=True)])

    def test_single_platform_metadata_is_pinned_and_wrong_platform_or_labels_fail(self):
        manifest = {"schemaVersion": 2, "config": {"digest": "sha256:" + "c" * 64}, "layers": []}
        config = {"os": "linux", "architecture": "arm64", "config": {"Labels": {"revision": "source"}}}
        found, registry = self.inspect(manifest, config, expected={"revision": "source"})
        self.assertTrue(found)
        expected = "sha256:" + hashlib.sha256(json.dumps(manifest).encode()).hexdigest()
        self.assertEqual(registry._inspect.call_args_list[-1], mock.call("nvcr.io/example/team/image@" + expected, config=True))
        for invalid, labels in ((dict(config, architecture="amd64"), {}), (config, {"patch": "required"}),
                                (config, {"revision": "other"})):
            with self.subTest(config=invalid, expected=labels), self.assertRaises(ValueError):
                self.inspect(manifest, invalid, expected=labels)
        with self.assertRaisesRegex(RuntimeError, "digest mismatch"):
            self.inspect(manifest, config, reference="nvcr.io/example/team/image@sha256:" + "f" * 64)

    def test_inspector_cli_uses_skopeo_metadata_only_with_strict_missing_and_auth_handling(self):
        with tempfile.TemporaryDirectory(prefix="dante-metadata-cli-") as temporary:
            root = Path(temporary)
            auth = root / "auth.json"
            auth.write_text('{"auths":{}}')
            log = root / "calls.jsonl"
            tool = root / "skopeo"
            tool.write_text("#!" + sys.executable + "\n" + r'''import json,os,sys
from pathlib import Path
with open(os.environ["METADATA_CALLS"],"a") as calls: calls.write(json.dumps(sys.argv[1:])+"\n")
mode=os.environ["METADATA_MODE"]
if "--raw" in sys.argv:
 if mode in ("missing","denied"):
  print("manifest unknown" if mode=="missing" else "HTTP 403 forbidden: manifest unknown",file=sys.stderr);sys.exit(1)
 print(json.dumps({"schemaVersion":2,"config":{"digest":"sha256:"+"c"*64},"layers":[]}))
elif "--config" in sys.argv:
 if mode=="missing-config": print("manifest unknown",file=sys.stderr);sys.exit(1)
 print(json.dumps({"os":"linux","architecture":"amd64" if mode=="wrong-platform" else "arm64","config":{"Labels":{"revision":"selected"}}}))
else:
 raise SystemExit("forbidden layer operation")
''')
            tool.chmod(0o700)
            for mode, status, count in (("hit", 0, 2), ("missing", 3, 1), ("denied", 1, 1),
                                         ("wrong-platform", 1, 2), ("missing-config", 1, 2)):
                log.write_text("")
                env = dict(os.environ, PATH=str(root) + os.pathsep + os.environ["PATH"],
                           METADATA_CALLS=str(log), METADATA_MODE=mode, PYTHONDONTWRITEBYTECODE="1")
                result = subprocess.run([sys.executable, str(ROOT / "prepare-publisher.py"), "--inspect-image",
                                         self.reference, "linux/arm64", '{"revision":"selected"}', str(auth)],
                                        capture_output=True, text=True, env=env, timeout=15)
                with self.subTest(mode=mode):
                    self.assertEqual(result.returncode, status, result.stdout + result.stderr)
                    calls = [json.loads(line) for line in log.read_text().splitlines()]
                    self.assertEqual(len(calls), count)
                    self.assertTrue(all(call[0] == "inspect" for call in calls))
                    if count == 2:
                        self.assertIn("--config", calls[1])
                        self.assertRegex(calls[1][-1], r"^docker://nvcr\.io/example/team/image@sha256:[0-9a-f]{64}$")

    def test_missing_platform_duplicate_leaf_bad_metadata_and_registry_failures_are_not_misses(self):
        leaf = {"digest": "sha256:" + "a" * 64, "platform": {"os": "linux", "architecture": "amd64"}}
        for manifest in ({"schemaVersion": 1}, {"schemaVersion": 2, "manifests": [leaf]},
                         {"schemaVersion": 2, "manifests": [leaf, leaf]},
                         {"schemaVersion": 2, "manifests": [dict(leaf, digest="untrusted")]}):
            platform = "linux/arm64" if manifest.get("manifests") == [leaf] else "linux/amd64"
            with self.subTest(manifest=manifest), self.assertRaises(ValueError):
                self.inspect(manifest, {}, platform=platform)
        found, registry = self.inspect(None)
        self.assertFalse(found)
        self.assertEqual(registry._inspect.call_count, 1)
        for message in ("HTTP 403 forbidden", "HTTP 503 Service Unavailable", "certificate failure", "context canceled"):
            registry = mock.Mock()
            registry._inspect.side_effect = RuntimeError(message)
            with self.subTest(message=message), self.assertRaisesRegex(RuntimeError, message):
                publisher.inspect_image(self.reference, "linux/arm64", {}, "auth.json", registry)
        registry = mock.Mock()
        registry._inspect.side_effect = [b'{"schemaVersion":2}', RuntimeError("config manifest unknown")]
        with self.assertRaisesRegex(RuntimeError, "config manifest unknown"):
            publisher.inspect_image(self.reference, "linux/arm64", {}, "auth.json", registry)


if __name__ == "__main__":
    unittest.main()
