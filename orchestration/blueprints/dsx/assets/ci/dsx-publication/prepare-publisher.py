#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Overlay selected publishers with cache-first groups and bounded script execution."""

import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import subprocess
import sys


SOURCE_FILE = Path("src/dante/pkg/dsx/nico_lab/client.go")
CATALOG_FILE = Path("src/dante/pkg/dsx/imagecatalog/client.go")
CACHE_FILE = Path("src/dante/pkg/dsx/imagecache/local.go")
BMC_IDENTITY_FILE = Path("src/dante/pkg/dsx/nico_vm/bmc_image_identity.go")
CATALOG_CONFIG_FILE = Path("src/dante/pkg/dsx/imagecatalog/types/config.go")
BATCH_FILE = Path("src/dante/scripts/publish_dsx_images/main.go")
PXE_FILE = Path("src/dante/pkg/dsx/nico_lab/pxe_build.go")
PXE_HELPER = Path("src/dante/pkg/dsx/nico_lab/assets/pxe/prepare-builder.py")
VM_CONFIGURE_FILE = Path("src/dante/pkg/dsx/nico_vm/assets/adapter/configure.py")
VM_CONFIGURE_SHA256 = "66c1a586b65357664ce5723f4e30f5e222dc0f19307286bd419e1e313961523c"
# Reviewed PXE renderer used by source_ref=3eb2fc9411906dfa68b9651f3d8cb3e16d137ce5.
PXE_SOURCE_SHA256 = "383773f35e63cc7951b98f74c81fc5036d6de086e6e1e14b72eb15225bfa9fdb"
ADAPTER = "cache-first-publisher-v3"
# The reviewed executor first used by 5a2c377e already uses files. Preserve that
# exact function in sources that also support the BMC identity contract below;
# its nested wrappers still need the adapter. Other implementations need review.
FILE_EXECUTOR_SHA256 = "b6bc51c6eb2300eddc845e08c2591c6550cbc8fefdd5dee792985568bd0cf858"

# Keep the dry-run command and action-recording path unchanged. Real commands
# read a private file, rather than consuming stdin or exceeding Linux argv limits.
LOCAL_COMMAND = '''\tcommand := dante_exec.Command("bash", "-c", remoteShellPrefix()+script)
\tif dante_exec.DefaultExecMode != "dry-run" && dante_exec.DefaultExecMode != "record" {
\t\tscriptFile, err := os.CreateTemp("", "dante-nico-script-*.sh")
\t\tif err != nil {
\t\t\treturn "", fmt.Errorf("create NICo script: %w", err)
\t\t}
\t\tdefer os.Remove(scriptFile.Name())
\t\tif _, err := scriptFile.WriteString(remoteShellPrefix() + script); err != nil {
\t\t\tscriptFile.Close()
\t\t\treturn "", fmt.Errorf("write NICo script: %w", err)
\t\t}
\t\tif err := scriptFile.Close(); err != nil {
\t\t\treturn "", fmt.Errorf("close NICo script: %w", err)
\t\t}
\t\tcommand = dante_exec.Command("bash", "--", scriptFile.Name())
\t}'''

# printf is a shell builtin, so the encoded script never becomes an executable
# argument. Each wrapper owns its file and trap without replacing caller traps.
SCRIPT_HELPER = '''
// renderPublicationScriptFile avoids oversized argv at nested timeout/auth boundaries.
func renderPublicationScriptFile(command, script string) string {
\treturn fmt.Sprintf(`(
set -euo pipefail
dante_script_file=$(mktemp)
trap 'rm -f -- "${dante_script_file}"' EXIT
printf '%%s' %s | base64 -d >"${dante_script_file}"
%s -- "${dante_script_file}"
)
`, shellQuote(base64.StdEncoding.EncodeToString([]byte(script))), command)
}
'''

REPLACEMENTS = (
    ('\tcommand := dante_exec.Command("bash", "-c", remoteShellPrefix()+script)', LOCAL_COMMAND),
    ('\treturn fmt.Sprintf("timeout %ds bash -c %s\\n", timeout, shellQuote(buildCommands))',
     '\treturn renderPublicationScriptFile(fmt.Sprintf("timeout %ds bash", timeout), buildCommands)'),
    ('dante_nico_with_public_nvcr_auth "${registry_endpoint}" bash -c %s\n', '%s\n'),
    ('publicNVCRBuildAuth, shellQuote(sourceBuild))',
     'publicNVCRBuildAuth, renderPublicationScriptFile("dante_nico_with_public_nvcr_auth \\"${registry_endpoint}\\" bash", sourceBuild))'),
)

CATALOG_ANCHOR = '''func publishGroup(ctx context.Context, c types.Config, group string, result *types.Result) error {
\tsource := c.Sources[group]'''
CATALOG_REPLACEMENT = '''func publishGroup(ctx context.Context, c types.Config, group string, result *types.Result) error {
\tcached, err := cachedPublicationGroup(ctx, c, group, result, imagecache.InspectContext)
\tif err != nil || cached {
\t\treturn err
\t}
\tsource := c.Sources[group]'''
CATALOG_HELPER = '''
// cachedPublicationGroup avoids source work when every required image is available.
func cachedPublicationGroup(ctx context.Context, c types.Config, group string, result *types.Result, inspect func(context.Context, string, string, map[string]string) (bool, error)) (bool, error) {
\tmatched, complete := false, true
\t// Optional DPF PXE builds also need NICo's cached artifact extraction on disk.
\tif group == "nico" && c.IncludeDPFPXE != nil && *c.IncludeDPFPXE {
\t\tcomplete = false
\t}
\tfor _, image := range result.Images {
\t\tif image.Group != group {
\t\t\tcontinue
\t\t}
\t\tmatched = true
\t\tif err := ctx.Err(); err != nil {
\t\t\treturn false, err
\t\t}
\t\tif image.Reference == "" {
\t\t\tif !image.InputDerived {
\t\t\t\treturn false, fmt.Errorf("image %s has no cache reference", image.Key)
\t\t\t}
\t\t\tcomplete = false
\t\t\tcontinue
\t\t}
\t\tplatforms := []string{image.Platform}
\t\tif image.Platform == "" {
\t\t\tplatforms = []string{c.Platform}
\t\t\tif group == "nico" && c.NicoTarget == "images-all" {
\t\t\t\tplatforms = []string{"linux/amd64", "linux/arm64"}
\t\t\t}
\t\t}
\t\tfor _, platform := range platforms {
\t\t\tif platform != "linux/amd64" && platform != "linux/arm64" {
\t\t\t\treturn false, fmt.Errorf("image %s has unsupported cache platform %q", image.Key, platform)
\t\t\t}
\t\t\tif err := ctx.Err(); err != nil {
\t\t\t\treturn false, err
\t\t\t}
\t\t\tvar expected map[string]string
\t\t\tvar err error
\t\t\tswitch image.Key {
\t\t\tcase "nico-dpf-bmc-mock":
\t\t\t\texpected, err = nico_vm.DPFBMCExpectedLabels()
\t\t\tcase "nico-vm-bmc-mock":
\t\t\t\texpected, err = nico_vm.BMCExpectedLabels(image.Source.Revision)
\t\t\t}
\t\t\tif err != nil {
\t\t\t\treturn false, fmt.Errorf("expected published image %s provenance: %w", image.Key, err)
\t\t\t}
\t\t\tfound, err := inspect(ctx, image.Reference, platform, expected)
\t\t\tif err != nil {
\t\t\t\treturn false, fmt.Errorf("reuse published image %s: %w", image.Key, err)
\t\t\t}
\t\t\tcomplete = complete && found
\t\t}
\t}
\treturn matched && complete, ctx.Err()
}
'''

CACHE_ANCHOR = '''func Pull(reference, platform, localReference string) (bool, error) {
\tif danteexec.DefaultExecMode == "dry-run" {'''
CACHE_REPLACEMENT = '''func Pull(reference, platform, localReference string) (bool, error) {
\treturn PullContext(context.Background(), reference, platform, localReference)
}

// PullContext preserves registry miss handling while honoring publication deadlines.
func PullContext(ctx context.Context, reference, platform, localReference string) (bool, error) {
\tif err := ctx.Err(); err != nil {
\t\treturn false, err
\t}
\tif danteexec.DefaultExecMode == "dry-run" {'''


CACHE_INSPECT = r'''
// InspectContext verifies remote platform/provenance without downloading layers.
func InspectContext(ctx context.Context, reference, platform string, labels map[string]string) (bool, error) {
    if err := ctx.Err(); err != nil { return false, err }
    if danteexec.DefaultExecMode == "dry-run" || danteexec.DefaultExecMode == "record" {
        return false, danteexec.RecordActionEvent("inspect DSX registry image metadata", map[string]any{
            "reference": reference, "platform": platform, "labels": labels,
        })
    }
    config := os.Getenv("DOCKER_CONFIG")
    if config == "" { return false, fmt.Errorf("scoped DOCKER_CONFIG is required for publication metadata") }
    expected, err := json.Marshal(labels)
    if err != nil { return false, err }
    // Kill the inspector and any registry subprocess together on cancellation.
    // This adapter is compiled only for Linux publication (and local Unix tests).
    command := exec.CommandContext(ctx, "python3", __INSPECTOR__, "--inspect-image", reference, platform,
        string(expected), filepath.Join(config, "config.json"))
    command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
    command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
    command.WaitDelay = time.Second
    command.Stdout, command.Stderr = os.Stdout, os.Stderr
    err = command.Run()
    if contextErr := ctx.Err(); contextErr != nil { return false, contextErr }
    var exit *exec.ExitError
    if errors.As(err, &exit) && exit.ExitCode() == 3 { return false, nil }
    if err != nil { return false, fmt.Errorf("inspect registry image %s metadata: %w", reference, err) }
    return true, nil
}
'''


def inspect_image(reference, platform, expected, authfile, registry=None):
    """Check a pinned platform config; a tag miss alone may request a build."""
    if platform not in ("linux/amd64", "linux/arm64"):
        raise ValueError(f"Unsupported image metadata platform: {platform}")
    if expected is None:
        expected = {}
    if not isinstance(expected, dict) or any(not isinstance(key, str) or not isinstance(value, str)
                                             for key, value in expected.items()):
        raise ValueError("Expected image labels must be a string mapping")
    if registry is None:
        spec = importlib.util.spec_from_file_location("publication_metadata_registry", Path(__file__).with_name("docker-native-cache.py"))
        cache = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(cache)
        registry = cache.Registry(authfile)
    raw = registry._inspect(reference)
    if raw is None:
        return False
    manifest = json.loads(raw)
    digest = "sha256:" + hashlib.sha256(raw).hexdigest()
    if "@" in reference and reference.rsplit("@", 1)[1] != digest:
        raise RuntimeError(f"Registry manifest digest mismatch: {reference}")
    if manifest.get("schemaVersion") != 2:
        raise ValueError(f"Invalid image manifest: {reference}")
    if "manifests" in manifest:
        candidates = [item for item in manifest["manifests"] if
                      item.get("platform", {}).get("os") == "linux" and
                      item.get("platform", {}).get("architecture") == platform.split("/")[1]]
        if len(candidates) != 1:
            raise ValueError(f"Image must contain exactly one {platform} leaf: {reference}")
        digest = candidates[0].get("digest", "")
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", digest):
        raise ValueError(f"Invalid image manifest digest: {reference}")
    repository = reference.split("@", 1)[0] if "@" in reference else reference.rsplit(":", 1)[0]
    pinned = repository + "@" + digest
    config = json.loads(registry._inspect(pinned, config=True))
    if config.get("os", "") + "/" + config.get("architecture", "") != platform:
        raise ValueError(f"Image config does not match {platform}: {reference}")
    labels = config.get("config", {}).get("Labels") or {}
    for key, value in expected.items():
        if labels.get(key) != value:
            raise ValueError(f"Image {reference} has {key}={labels.get(key)!r}; expected {value!r}")
    return True


def replace_exact(content, original, replacement, subject):
    if content.count(original) != 1:
        raise ValueError(f"Unsupported {subject}; review the selected source revision")
    return content.replace(original, replacement, 1)


def format_go(content):
    return subprocess.run(["gofmt"], input=content.encode(), capture_output=True, check=True).stdout


def transform_pxe(content):
    """Carry the reviewed recipe fix into old publishers without new embed files."""
    repository = Path(__file__).resolve().parents[2]
    renderer = (repository / PXE_FILE).read_text()
    if content != renderer and hashlib.sha256(content.encode()).hexdigest() != PXE_SOURCE_SHA256:
        raise ValueError("Unsupported PXE publisher renderer; review the selected source revision")
    # Go's selected historical checkout does not contain the new embedded file.
    # Put its exact reviewed bytes in the overlay instead of editing the checkout.
    return format_go(replace_exact(renderer, "//go:embed assets/pxe/prepare-builder.py\nvar pxeBuilderAdapter string",
                                   "var pxeBuilderAdapter = " + json.dumps((repository / PXE_HELPER).read_text()),
                                   "PXE builder adapter"))


def transform_vm_configure(content):
    """Correct the embedded BMC host selection in reviewed pinned publishers."""
    current = (Path(__file__).resolve().parents[2] / VM_CONFIGURE_FILE).read_bytes()
    if content.encode() != current and hashlib.sha256(content.encode()).hexdigest() != VM_CONFIGURE_SHA256:
        raise ValueError("Unsupported VM host adapter; review the selected source revision")
    return current


def transform_catalog(content):
    if "func cachedPublicationGroup(" in content:
        raise ValueError("Publisher source already defines the cache-first adapter; review this source revision")
    return format_go(replace_exact(content, CATALOG_ANCHOR, CATALOG_REPLACEMENT,
                                   "image group publisher") + CATALOG_HELPER)


def transform_cache(content):
    if "func PullContext(" in content:
        raise ValueError("Publisher source already defines PullContext; review this source revision")
    for original, replacement in (
        ('\t"errors"', '\t"context"\n\t"encoding/json"\n\t"errors"\n\t"path/filepath"\n\t"syscall"\n\t"time"'),
        (CACHE_ANCHOR, CACHE_REPLACEMENT),
        ('command := danteexec.Command("bash", "-c", ShellHelpers()+"\\ndante_pull_cached_image ',
         'command := danteexec.CommandContext(ctx, "bash", "-c", ShellHelpers()+"\\ndante_pull_cached_image '),
        ('\terr := command.Run()\n\tvar exit *exec.ExitError',
         '\terr := command.Run()\n\tif contextErr := ctx.Err(); contextErr != nil {\n\t\treturn false, contextErr\n\t}\n\tvar exit *exec.ExitError'),
    ):
        content = replace_exact(content, original, replacement, "image cache pull")
    return format_go(content + CACHE_INSPECT.replace("__INSPECTOR__", json.dumps(str(Path(__file__).resolve()))))


def transform(content):
    """Refuse unknown execution shapes instead of silently leaving an argv limit."""
    if "func renderPublicationScriptFile(" in content:
        raise ValueError("Publisher source already defines the NICo script adapter; review this source revision")
    replacements = REPLACEMENTS
    if REPLACEMENTS[0][0] not in content:
        marker = "func runLocalScript("
        if content.count(marker) != 1 or hashlib.sha256(content[content.index(marker):].strip().encode()).hexdigest() != FILE_EXECUTOR_SHA256:
            raise ValueError("Unsupported NICo publisher script execution; review the selected source revision")
        replacements = REPLACEMENTS[1:]
    for original, replacement in replacements:
        if content.count(original) != 1:
            raise ValueError("Unsupported NICo publisher script execution; review the selected source revision")
        content = content.replace(original, replacement, 1)
    return format_go(content + SCRIPT_HELPER)


def transform_fail_fast(content, kind):
    """Apply only failure-control changes to older pinned publisher sources."""
    supported = {
        "config": ('yaml:"fail_fast"', ('*bool', 'default:"false"')),
        "catalog": ("stopAfterGroup :=", ('stopAfterGroup := err != nil && enabled(c.FailFast, false)',
                                          'result.Images[index].Status = "skipped"', 'if stopAfterGroup {\n\t\t\tbreak\n\t\t}')),
        "batch": ('flags.Bool("fail-fast"', ('settings[index].FailFast = failFast',
                                            'profileFailed := publicationErr != nil', 'profileFailed = true',
                                            'if profileFailed && selection.FailFast != nil && *selection.FailFast {\n\t\t\tbreak\n\t\t}')),
    }
    if kind not in supported:
        raise ValueError("Unknown fail-fast adapter target")
    marker, required = supported[kind]
    if marker in content:
        if any(fragment not in content for fragment in required):
            raise ValueError(f"Unsupported existing fail-fast {kind}; review the selected source revision")
        return format_go(content)
    if kind == "config":
        if 'yaml:"fail_fast"' not in content:
            content = replace_exact(content, "type Config struct {", 'type Config struct {\n'
                                    '\tFailFast *bool `yaml:"fail_fast" default:"false" helptext:"Stop after the first failed image group or profile"`',
                                    "image catalog config")
    elif kind == "catalog":
        if "stopAfterGroup :=" not in content:
            content = replace_exact(content, "\tfor _, group := range c.Groups {\n\t\tif err := ctx.Err();",
                                    "\tfor groupIndex, group := range c.Groups {\n\t\tif err := ctx.Err();", "image publication group loop")
            anchor = '\t\t\tfmt.Fprintf(os.Stderr, "DSX group %s failed: %v\\n", group, err)\n\t\t}'
            content = replace_exact(content, anchor, anchor + '''
\t\tstopAfterGroup := err != nil && enabled(c.FailFast, false)
\t\tif stopAfterGroup {
\t\t\tfor _, skipped := range c.Groups[groupIndex+1:] {
\t\t\t\tfor index := range result.Images {
\t\t\t\t\tif result.Images[index].Group == skipped { result.Images[index].Status = "skipped" }
\t\t\t\t}
\t\t\t}
\t\t}''', "image publication failure reporting")
            anchor = '\t}\n\tresult.Complete = len(failures) == 0'
            content = replace_exact(content, anchor, '\t\tif stopAfterGroup { break }\n' + anchor,
                                    "image publication completion")
    elif kind == "batch":
        if 'flags.Bool("fail-fast"' not in content:
            content = replace_exact(content, '\tif err := flags.Parse(args); err != nil {',
                                    '\tfailFast := flags.Bool("fail-fast", false, "Stop after the first failed image group or publication profile")\n'
                                    '\tif err := flags.Parse(args); err != nil {', "batch flags")
            anchor = '\t\tsettings[index] = invocation.Tasks.PublishDsxImages'
            content = replace_exact(content, anchor, anchor + '\n\t\tif *failFast { settings[index].FailFast = failFast }', "batch settings")
            anchor = '\t\tmergeResult(&result, profile, index+1, len(settings) > 1)'
            content = replace_exact(content, anchor, '\t\tprofileFailed := publicationErr != nil\n' + anchor, "batch result")
            anchor = '\t\t\tif err := writeReport(profileReportPath(reportPath, index+1), profile); err != nil {'
            content = replace_exact(content, anchor, anchor + '\n\t\t\t\tprofileFailed = true', "batch profile report")
            anchor = '\t\tif err := writeAggregate(progress); err != nil {\n\t\t\treturn errors.Join(append(failures, err)...)\n\t\t}'
            content = replace_exact(content, anchor, anchor + '\n\t\tif profileFailed && selection.FailFast != nil && *selection.FailFast { break }',
                                    "batch progress report")
    else:
        raise ValueError("Unknown fail-fast adapter target")
    return format_go(content)


def prepare(source, run_dir, fail_fast=False, require_private_images=False, vm_images=False):
    source, run_dir = Path(source).resolve(), Path(run_dir).resolve()
    if run_dir.is_relative_to(source):
        raise ValueError("Publisher adapter output must be outside the selected source checkout")
    catalog_transform = (lambda content: transform_catalog(transform_fail_fast(content, "catalog").decode())) if fail_fast else transform_catalog
    transforms = [(SOURCE_FILE, transform), (CATALOG_FILE, catalog_transform), (CACHE_FILE, transform_cache),
                  (PXE_FILE, transform_pxe)]
    if vm_images:
        transforms.append((VM_CONFIGURE_FILE, transform_vm_configure))
    if fail_fast:
        transforms.extend(((CATALOG_CONFIG_FILE, lambda content: transform_fail_fast(content, "config")),
                           (BATCH_FILE, lambda content: transform_fail_fast(content, "batch"))))
    if require_private_images:
        spec = importlib.util.spec_from_file_location("require_private_images", Path(__file__).with_name("require-private-images.py"))
        private = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(private)
        transforms.append((Path(private.SHELL_FILE), lambda content: private.transform(content).encode()))
    for relative, _ in transforms:
        target = source / relative
        if target.is_symlink() or not target.is_file() or not target.resolve().is_relative_to(source):
            raise ValueError(f"Selected publisher source is missing a regular file: {relative}")
    identity = source / BMC_IDENTITY_FILE
    if (identity.is_symlink() or not identity.is_file() or not identity.resolve().is_relative_to(source)
            or not re.search(r"(?m)^const BMCImageCacheIdentityVersion = 1$", identity.read_text())):
        raise ValueError("Unsupported publisher BMC cache identity; select source_ref=main or a source revision "
                         "with BMCImageCacheIdentityVersion = 1 instead of reusing unqualified BMC tags")
    source_report = json.loads((run_dir / "reports/source.json").read_text())
    commit = source_report.get("publisher_commit", "")
    if not isinstance(commit, str) or not re.fullmatch(r"[0-9a-f]{40}", commit):
        raise ValueError("Publisher adapter requires an immutable publisher_commit in reports/source.json")
    prepared = []
    # Validate every transformation before writing any build inputs or report.
    for relative, transform_file in transforms:
        original = (source / relative).read_bytes()
        prepared.append((relative, original, transform_file(original.decode())))
    replacements, files = {}, []
    for relative, original, replacement in prepared:
        output = run_dir / "publisher-adapter" / relative
        output.parent.mkdir(parents=True, exist_ok=True)
        output.write_bytes(replacement)
        replacements[str(source / relative)] = str(output)
        files.append({"path": relative.as_posix(), "source_sha256": hashlib.sha256(original).hexdigest(),
                      "compiled_sha256": hashlib.sha256(replacement).hexdigest()})
    overlay = run_dir / "publisher-overlay.json"
    overlay.write_text(json.dumps({"Replace": replacements}, indent=2) + "\n")
    report = {"schema_version": 1, "complete": True, "publisher_commit": commit,
              "adapter": ADAPTER, "adapter_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
              "fail_fast": fail_fast, "require_private_images": require_private_images,
              "vm_images": vm_images, "files": files}
    (run_dir / "reports/publisher-adapter.json").write_text(json.dumps(report, indent=2) + "\n")
    return overlay


if __name__ == "__main__":
    if sys.argv[1:2] == ["--inspect-image"]:
        if len(sys.argv) != 6:
            raise SystemExit("Expected reference, platform, labels, and scoped auth file")
        try:
            found = inspect_image(sys.argv[2], sys.argv[3], json.loads(sys.argv[4]), sys.argv[5])
        except (ValueError, RuntimeError, OSError) as error:
            print(error, file=sys.stderr)
            raise SystemExit(1)
        raise SystemExit(0 if found else 3)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source")
    parser.add_argument("run_dir")
    parser.add_argument("--fail-fast", action="store_true", help="Add failure control to older pinned bundle publishers")
    parser.add_argument("--require-private-images", action="store_true", help="Disable private source builds in bundle workers")
    parser.add_argument("--vm-images", action="store_true", help="Apply the native BMC host fix to the embedded VM adapter")
    arguments = parser.parse_args()
    print(prepare(arguments.source, arguments.run_dir, arguments.fail_fast, arguments.require_private_images, arguments.vm_images))
