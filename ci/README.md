<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Dante build checks

[`Dante Build`](../.github/workflows/dante-build.yml) runs on every pull request
targeting `main`, including new commits and reopened pull requests. It can also
be started from **Actions → Dante Build → Run workflow**, selecting the branch
to check. There are no path filters: every pull request produces the required
status, including documentation-only changes.

The pipeline uses the existing Just recipes and `Dockerfile.dante`:

| Check | What runs |
| --- | --- |
| Workflow lint | Actionlint, including ShellCheck on workflow shell commands |
| Frontend checks | NICo UI syntax checks and unit tests; ESLint for the report visualizer and stream client |
| Frontend build | NICo UI, report visualizer, stream client, and strict MkDocs build; these assets are passed to the Go job |
| Go checks | `dante-check-fmt`, `dante-build`, generated-code drift, `go mod verify`, `dante-vet`, `dante-check-deadcode` (Staticcheck), and `dante-test` |
| Action snapshots | `dante-check-snapshots` compares planned actions with committed baselines |
| Image build | Full `Dockerfile.dante` runtime image for `linux/amd64`, followed by an entrypoint `--help` smoke test |
| Workspace validation | Every committed workspace workflow and generated NICo workflow runs in dry-run mode; the NICo graph snapshot is checked too |

The image is built only after lint and tests pass. Workspace validation waits
for the image build and smoke test. The final **Dante quality gate** passes only
when every preceding job succeeds; failures, cancellations, and skipped
dependencies cannot produce a successful gate. Superseded PR runs are cancelled.

All build checks use GitHub-hosted Ubuntu runners with read-only repository
permissions. No repository secrets or registry login are required, and the image
is not published. The runner needs outbound access to the existing image's
package sources, including Docker Hub, NGC, NVIDIA's npm registry, Go modules,
and the CLI/provider download hosts. Buildx caches layers in GitHub Actions.
The image check compiles the bundled helper tools too; Go unit tests currently
cover the `src/dante` module. Arm64 runtime image validation and live deployment
tests are outside this gate.

## Require the check before merging

After this workflow has run, configure the `main` branch ruleset or branch
protection to require **Dante quality gate** from GitHub Actions. Enable
**Require branches to be up to date before merging** if checks must include
the latest `main`. Workflow YAML alone does not enable merge protection; see
[GitHub's required status check documentation](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-status-checks-before-merging).

The existing **Dante Run** and **Dante DSX NICo** manual workflows remain
independent and do not rebuild the image before execution. **Dante Validate
Workspaces** retains its independent push-to-main and manual triggers. Its PR
checks are called by **Dante Build**, avoiding a second parallel validation run.

## Run checks locally

Install the Go version from `src/dante/go.mod`, Node 22, Python 3.12, Docker,
and Terraform 1.14.3. The commands below install Helm at the version pinned in
`Justfile`. Both Terraform and Helm must be on `PATH` for their Go tests to run.
The pinned Just installer is `./install_just.sh`; add `~/.local/bin` and
`$(go env GOPATH)/bin` to `PATH`. Then run:

```bash
just install-staticcheck install-mkdocs install-helm
python3 -m pip install PyYAML==6.0.3
just nico-ui-check nico-ui-test
just nico-ui-embed dante-enable-report-visualizer dante-enable-stream-client
npm --prefix src/report-visualizer run lint
npm --prefix src/web-client/web run lint
just dante-check-fmt
just dante-build
git diff --exit-code
(cd src/dante && go mod verify)
just dante-vet dante-check-deadcode dante-test dante-check-snapshots
just dante-build-image
```

Run these in a clean checkout: formatting and generation checks intentionally
fail on tracked changes. The frontend build must precede the Go checks because
Dante embeds the generated assets at compile time. Staticcheck's version is
pinned in `Justfile` and installed through `.build/Justfiles/JustInstallers`.
Workspace-specific validation and fixtures are documented in
[`ci/workspaces/README.md`](workspaces/README.md).
