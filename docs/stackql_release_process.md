## StackQL release process

This is the source of truth for publishing a StackQL release across every surface. Hardware tokens, 2FA and vendor review portals are involved, so end to end automation is not possible: each step below says whether it is manual, semi-automatic (a script or `make` target you run) or automatic (CI does it once dispatched). Run the steps in order; several later steps pin the artefacts of earlier ones.

Throughout, `X.Y.Z` is the release version without the leading `v` (for example `1.2.1028`) and `{build_number}` is the `Z` component.

### Surfaces at a glance

| Surface | Artefact | How it is published | Step |
| --- | --- | --- | --- |
| GitHub release `vX.Y.Z` | tag, Linux zips and `.deb`, Windows MSI and zips, darwin `.pkg`, `.sha256` sidecars | manual tag + scripts on three machines | 1 to 4 |
| MCP bundles | six `.mcpb` + `.sha256` on the release | `mcp-packaging` dispatch | 5 |
| Docker Hub `stackql/stackql-mcp` | multi-arch OCI image | `mcp-packaging` dispatch | 5 |
| crates.io, NuGet, Go mirror | SDK wrappers | `mcp-packaging` dispatch | 5 |
| npm `@stackql/mcp-server` | launcher package | `mcp-packaging` dispatch (trusted publishing) | 5 |
| releases.stackql.io | download proxy for the release assets | manual tag push | 6 |
| Chocolatey `stackql` | package pinned to the signed MSIs via the proxy | `publish-prep.ps1` + push in `stackql-windows-installer` | 6a |
| PyPI `stackql-mcp-server` | launcher package | manual (API token) | 7 |
| Official MCP Registry | `server.json` | `mcp-registry-publish` dispatch | 8 |
| Version pins in git | npm, PyPI, both plugin packages | `make npm-manifest` + `make pypi-manifest`, PR | 9 |
| Codex repo marketplace | `.agents/plugins/marketplace.json` | automatic once the pin PR merges | 9 |
| ChatGPT plugin directory | ZIP from `make openai-plugin-zip` | manual upload at platform.openai.com/plugins | 10 |
| Anthropic directory (Claude plugin) | `stackql/stackql-claude-plugin` mirror | `make claude-plugin-mirror`, then the directory scans and publishes | 11 |
| Claude Desktop manual `.mcpb` install | release assets from step 5 | automatic | 5 |
| Assurance | `verify_release_assets.py` before packaging, `make check-published` after publishing | manual, read-only | 4a, 12 |

Other listings (aggregators, IDE directories, awesome lists) ingest from the Official MCP Registry or are one-shot submissions tracked in `packaging/mcpb/listings.md`; nothing per release.

### Pre-flight

Before step 1, confirm:

- `X.Y` comes from `cicd/version.txt` (`MajorVersion`, `MinorVersion`) and `Z` is the run number of the `Build` workflow run on `main` for the commit being released. The run must be green (rerun a flaky job first; every later step pins that run) and its `Linux Build` job must log an empty `BUILDPRERELEASESUFFIX`; `main` is the live branch unless the `LIVE_BRANCH` repository variable says otherwise, and a suffixed build would release as `X.Y.Z-rc`. The run's artifacts must not have expired.
- `gh auth status` succeeds, the trusted publisher configuration for `@stackql/mcp-server` exists on npmjs.com (step 7a), and the Windows signing token and the MacInCloud session are available for steps 3 and 4.
- Release notes are drafted from `git log vPREV..<commit> --oneline` and the merged PR descriptions; step 1 attaches them.

### 1. Push a tag and create a release

Manual. Push a tag using the semver, `v{major}.{minor}.{build_number}`, for example `v1.2.1028`.

The `build_number` is the latest successful GitHub Actions build number for the `build` job on a merge to `main`.

```bash
git tag v1.2.1028
git push origin v1.2.1028
```

Create a release from the tag (set to latest):

```bash
gh release create v1.2.1028 --verify-tag --latest --title "v1.2.1028" --notes-file release-notes.md
```

Pushing a `v*` tag does not start a build; `build.yml` only reacts to `build*` tags, so nothing is rebuilt by this step.

### 2. Attach the Linux build artifacts to the release

Semi-automatic. From this repo's root, with the `gh` CLI authenticated, run:

```bash
python cicd/python/attach_build_artifacts.py 1.2.1028
```

The script finds build `1028` of the `Build` workflow on `main` and checks that the tag points at the commit it built. It then downloads the `stackql_linux_amd64`, `stackql_linux_arm64`, `amd64-artifact-deb` and `arm64-artifact-deb` artifact zips exactly as GitHub stores them, writes a `<asset>.sha256` sidecar for each (sha256sum format, the same as the `.mcpb.sha256` sidecars), uploads the assets and sidecars that are not already on the release, and verifies the digest GitHub recorded for every attached asset against the local bytes. Attached assets are never overwritten: if one is already there with different bytes the script fails and names it. Pass `--dry-run` to see the plan without uploading, and `--skip-deb` to leave the Debian packages out. The Windows artifacts are not downloaded here: the installer build in step 3 downloads them.

> **Manual fallback for step 2:** Download the following artifacts from build `{build_number}` of the `Build` workflow on `main`:
>
> - `amd64-artifact-deb`
> - `arm64-artifact-deb`
> - `stackql_linux_amd64`
> - `stackql_linux_arm64`
>
> Add them to the release as `amd64-artifact-deb.zip`, `arm64-artifact-deb.zip`, `stackql_linux_amd64.zip` and `stackql_linux_arm64.zip`, each with a `<asset>.sha256` sidecar computed from the file as uploaded, for example `sha256sum stackql_linux_amd64.zip > stackql_linux_amd64.zip.sha256`.

### 3. Package, sign and upload the Windows x64 and ARM64 versions

Manual (hardware token). Using the [stackql/stackql-windows-installer](https://github.com/stackql/stackql-windows-installer) project and a Microsoft Authenticode code signing hardware token, create all four Windows release assets:

- `stackql_windows_amd64.msi`
- `stackql_windows_amd64.zip`
- `stackql_windows_arm64.msi`
- `stackql_windows_arm64.zip`

Native Windows ARM64 MSI and ZIP assets are available from `v0.12.778`. Each MSI also installs the [StackQL Workbench](https://github.com/stackql/stackql-workbench) desktop app; the ZIPs contain `stackql.exe` only. From the installer repo's root, with the `gh` CLI authenticated, run `build.ps1` with the release tag, the StackQL Workbench release tag to bundle, and `true` to sign:

```powershell
.\build.ps1 v1.2.1028 v0.2.0 true
```

The script checks that release `v1.2.1028` exists and that its tag points at the commit built by the successful build `1028` of the `Build` workflow on `main`, then downloads the unsigned `stackql_windows_amd64` and `stackql_windows_arm64` artifact zips from that run and verifies them against the digests GitHub recorded. It downloads both StackQL Workbench executables from the `stackql/stackql-workbench` release `v0.2.0` and verifies their published `.sha256` checksums and file versions. It then builds both architectures, signs both `stackql.exe` and both `stackql-workbench.exe` executables and both MSIs, and creates ZIPs containing the signed `stackql.exe`. Nothing is signed if a check fails or if `stackql.exe` does not report the release version. Publish all four assets to the existing release:

```powershell
.\release.ps1
```

The upload script checks that all package versions match and the MSI and EXE signatures are valid, writes a `<asset>.sha256` sidecar for each signed package, uploads the assets and sidecars, and verifies the digest GitHub recorded for each attached asset against the local package. Existing assets are skipped, and a sidecar is only uploaded when the attached asset is byte-identical to the local one. The Windows MCPB packages in step 5 consume these signed ZIPs. The `get-stackql.io` PowerShell installer downloads `stackql_windows_arm64.zip` on ARM64 machines, so every release needs it.

### 4. Package, sign, notarize and upload the multi-arch darwin version

Manual (Apple certificate chain). Using a Mac with the correct certificate chain configured (MacInCloud), create the release asset `stackql_darwin_multiarch.pkg`. The package installs the universal `stackql` binary to `/usr/local/bin` and the [StackQL Workbench](https://github.com/stackql/stackql-workbench) desktop app to `/Applications`; the app is only installed on the macOS version it needs or later (13 for `v0.2.0`), so on an older macOS only `stackql` is installed. From the [stackql/stackql-mac-installer](https://github.com/stackql/stackql-mac-installer) repo's root, with the `gh` CLI authenticated, run `create-installer.sh` with the build number and the StackQL Workbench release tag to bundle (the same release as step 3):

```bash
bash create-installer.sh {build_number} {workbench_release}
# for instance
bash create-installer.sh 1028 v0.2.0
```

The script checks that the `stackql/stackql-workbench` release `v0.2.0` holds `stackql-workbench_darwin_multiarch.app.tar.gz` and its `.sha256`, then downloads the `stackql_darwin_amd64` and `stackql_darwin_arm64` artifacts from build `1028` of the `Build` workflow and combines them into a universal binary. It stops if the binary does not report a version ending in `.1028` or if the release for that version (`v1.2.1028`) does not exist. It downloads `https://github.com/stackql/stackql-workbench/releases/download/v0.2.0/stackql-workbench_darwin_multiarch.app.tar.gz`, verifies its published `.sha256` checksum, and stops if the app is not universal or is not version `0.2.0`. Nothing is signed if one of these checks fails. It then signs the binary and the app, notarizes and staples the app, builds the signed package holding both, notarizes and staples it, computes its `stackql_darwin_multiarch.pkg.sha256` sidecar from the stapled package, adds both to the release assets, and verifies the digest GitHub recorded for the attached package. If the package already exists on the release it is skipped, and the sidecar is only uploaded when the attached package is byte-identical to the local one.

### 4a. Verify the release assets before packaging

Semi-automatic, read-only. Steps 2 to 4 run on three machines and step 5 packages whatever they attached, so confirm the release is complete before dispatching it. From this repo's root, with the `gh` CLI authenticated, run:

```bash
python cicd/python/verify_release_assets.py 1.2.1028
```

The script uploads and changes nothing. It checks that:

- release `v1.2.1028` is published, not a draft, and its tag points at the commit built by build `1028`
- the nine build artefacts are attached: the four Linux zips from step 2, the two MSIs and two ZIPs from step 3, and the PKG from step 4
- each artefact has a `.sha256` sidecar that matches the digest GitHub recorded
- the four step 2 assets are byte-identical to the build run's artifacts
- each signed Windows ZIP, downloaded from its public URL as step 5 does, holds a `stackql.exe` for its architecture that embeds the built commit and carries an Authenticode signature naming StackQL Studios Pty Ltd
- the darwin PKG carries a Developer ID Installer signature naming StackQL Studios Pty Ltd (only its table of contents, a few KB, is read)

The signature checks confirm a signature is present and names the publisher; they do not validate the certificate chain or the notarization ticket, which the step 3 and step 4 scripts do before uploading. Every check is reported, and the script exits non-zero if any failed: fix the named asset with the step that attaches it, then run the script again. The run takes about a minute and a half, mostly the two ZIP downloads, which are kept in `dist/release-assets/vX.Y.Z/verify/`. Pass `--skip-download` to check only the release metadata and sidecars.

### 5. Build and push the MCP packaging (bundles, OCI, SDKs, npm)

Semi-automatic: one dispatch, then CI. Run the [mcp-packaging workflow](https://github.com/stackql/stackql/actions/workflows/mcp-packaging.yml) from `main`, with `version` set to `X.Y.Z`. Start it only after step 4a passes.

The workflow builds these five platform bundles from the release assets:

| Release asset | MCPB package |
| --- | --- |
| `stackql_linux_amd64.zip` | `stackql-mcp-linux-x64.mcpb` |
| `stackql_linux_arm64.zip` | `stackql-mcp-linux-arm64.mcpb` |
| `stackql_windows_amd64.zip` | `stackql-mcp-windows-x64.mcpb` |
| `stackql_windows_arm64.zip` | `stackql-mcp-windows-arm64.mcpb` |
| `stackql_darwin_multiarch.pkg` | `stackql-mcp-darwin-universal.mcpb` |

It also creates `stackql-mcp-multiplatform.mcpb`, containing all five platform binaries and selecting the native Windows x64 or ARM64 executable at launch. The workflow:

- smoke-tests the bundles and wrappers, including native Windows ARM64 on `windows-11-arm`
- attaches all six `.mcpb` bundles and their `.mcpb.sha256` files to the release (these are what Claude Desktop users install manually, and what every wrapper and plugin pins)
- pushes the multi-arch OCI image to Docker Hub
- publishes packages to crates.io (rust), NuGet (dotnet), the Go mirror, and npm (`@stackql/mcp-server`)

Required repository secrets: `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN`, `CARGO_REGISTRY_TOKEN`, and `SDK_MIRROR_TOKEN`. NuGet uses Trusted Publishing (OIDC); the manual fallback below uses `NUGET_API_KEY`. npm (`@stackql/mcp-server`) uses npm Trusted Publishing (OIDC) from `mcp-packaging.yml`; no secret.

The version stamps the workflow renders (`package.json`, `pyproject.toml`, `Cargo.toml`, `Directory.Build.props`) live only on the runners and are discarded; step 9 commits the ones that matter.

If a job fails, read its log before anything else. The Windows ARM64 launcher smoke tests have failed transiently (the dotnet launcher exited before answering the first request) and passed on a rerun. **Re-run failed jobs** is safe at any point: successful jobs are not repeated, and every publish target skips a version that already exists (npm, crates.io, NuGet with `--skip-duplicate`, the Go mirror tag). The four publish jobs run only after every sdk check passes, so one failed check holds back all of them until the rerun.

> **Manual fallback:** Run these commands from `packaging/mcpb`:
>
> ```bash
> cd packaging/mcpb
> make cargo-publish  VERSION=X.Y.Z   # CARGO_REGISTRY_TOKEN
> make go-publish     VERSION=X.Y.Z   # SDK_MIRROR_TOKEN, or an already-authorised git
> make dotnet-publish VERSION=X.Y.Z   # NUGET_API_KEY
> ```

### 6. Make the release available via releases.stackql.io

Manual. Push a tag to [releases.stackql.io](https://github.com/stackql/releases.stackql.io); the tag must match the release tag:

```bash
git tag v1.2.1028 && git push origin v1.2.1028
```

The npm, PyPI, SDK and plugin launchers download the `.mcpb` bundles through `https://releases.stackql.io/stackql/X.Y.Z/`. Explicit versions are proxied as soon as the assets are on the GitHub release; the tag push runs that repo's `promote-latest` workflow, which checks that the GitHub release exists and then moves the Cloudflare KV `latest` pointer, which the installers and `make check-published` rely on. Verify:

```bash
curl -s https://releases.stackql.io/stackql/latest/stackql-mcp-windows-arm64.mcpb.sha256
curl -s https://releases.stackql.io/stackql/X.Y.Z/stackql-mcp-windows-arm64.mcpb.sha256
```

Both must print the same digest. The `latest` pointer is a Cloudflare KV value, which takes up to about a minute to reach every location: right after the tag push, `latest` can still print the previous release's digest, and `promote-latest` can fail at its read-back step although the write succeeded. Wait a minute, curl again, and re-run the failed job.

#### 6a. Chocolatey package (`choco install stackql`)

Semi-automatic, after step 6, from the [stackql/stackql-windows-installer](https://github.com/stackql/stackql-windows-installer) repo (its README steps 3 and 4). From that repo's root:

```powershell
.\publish-prep.ps1 X.Y.Z
git add chocolatey
git commit -m "vX.Y.Z"
git push origin main
```

`publish-prep.ps1` downloads both MSIs from `https://releases.stackql.io/stackql/X.Y.Z/`, checks their `ProductVersion` (nothing is installed) and rewrites `chocolatey\tools\chocolateyinstall.ps1` (URLs and SHA256 checksums) and `chocolatey\stackql.nuspec` (version, release notes). The push to `main` runs that repo's `chocolatey-publish` workflow, which packs, test-installs and pushes the package to chocolatey.org with the `CHOCOLATEY_API_KEY` secret; a push without a version bump is a no-op. Verify with `choco info stackql` or that repo's `chocolatey-smoke` workflow. `stackql` is a trusted Chocolatey package: moderation emails "Submitted for Moderation Review" on the push, the automated checks typically finish within 1 to 2 hours, and the version is listed without human moderation once they pass.

### 7. Publish the PyPI wrapper (manual last mile)

The npm wrapper is published by `mcp-packaging` (see 7a); only the PyPI wrapper remains a manual step. Export the environment variables from `packaging/mcpb/.env` first. Run these steps after all five platform bundles and their checksums are published. The manifests pin the published checksums, including `windows-arm64`; npm and PyPI select the matching bundle for the runtime architecture.

#### 7a. npm (`@stackql/mcp-server`) - published by `mcp-packaging`

The `npm-publish` job publishes `@stackql/mcp-server@X.Y.Z` with npm trusted publishing (GitHub Actions OIDC) after the sdk slices pass; no `npm login`, OTP or token is involved, and npm attaches a provenance attestation. The credential is the trusted publisher configuration on npmjs.com, validated by the `1.0.888` publish on 2026-11-05 and permanent from then on. If it is ever deleted or has to be recreated: on npmjs.com open the package's Settings, Trusted Publisher, GitHub Actions, with organization `stackql`, repository `stackql`, workflow filename `mcp-packaging.yml`, environment blank, `Allow npm publish` ticked (the job runs `npm publish` directly, not `npm stage publish`) and `Allow npm dist-tag` left unticked. Create it immediately before the dispatch: npm discards a new configuration that has not completed a successful publish within 2 days, and its fields cannot be edited afterwards. A missing or lapsed configuration fails the job with `npm error 404 Not Found - PUT https://registry.npmjs.org/@stackql%2fmcp-server` right after the dry run succeeds; recreate the configuration and rerun the failed job (the target skips the publish when the version is already on npm).

Verify:

```bash
npm view @stackql/mcp-server@X.Y.Z version dist.attestations.url
```

The job publishes at the end of the run and the local npm cache can hold the previous packument for a few minutes, so wait for the run to complete and add `--prefer-online` if the version is reported missing.

> **Manual fallback** (publish rights on the `@stackql` scope; prompts for an OTP):
>
> ```bash
> cd packaging/mcpb
> make npm-pack VERSION=X.Y.Z
> cd npm
> npm publish stackql-mcp-server-X.Y.Z.tgz --access public
> ```

#### 7b. PyPI (`stackql-mcp-server`)

Requires a PyPI API token with upload rights on the project; twine username is `__token__`, password is the token. On Debian/Ubuntu (including WSL) `pip install` outside a venv is blocked by PEP 668, hence the venv.

```bash
cd packaging/mcpb
python3 -m venv ~/.venvs/pypi-pub && source ~/.venvs/pypi-pub/bin/activate
pip install --upgrade build twine
make pypi-build VERSION=X.Y.Z
python -m twine check pypi/dist/*
python -m twine upload pypi/dist/*
```

`make pypi-build` stamps `pypi/pyproject.toml` with `X.Y.Z` in the working tree. Leave that change in place and commit it on the pin branch in step 9.

### 8. Official MCP Registry (`io.github.stackql/stackql-mcp`) - dispatch last

Semi-automatic. Run [mcp-registry-publish](https://github.com/stackql/stackql/actions/workflows/mcp-registry-publish.yml) from `main` with the same version without `v`. The five platform MCPB packages (including `windows-arm64`), OCI image, npm package (published by `mcp-packaging`), and PyPI package must already be published at that version. The registry entry pins each platform bundle's published checksum. The template also pins `repository.id` (the GitHub repository ID), which keeps the GitHub MCP Registry star count, and therefore the listing position, live. Aggregators that ingest from the registry (GitHub MCP Registry, PulseMCP, mcp.directory, mcpservers.org) update on their own within hours.

> **Manual fallback** (if the workflow fails or an out-of-band publish is needed):
>
> Requires the latest `mcp-publisher` CLI and a classic GitHub PAT (scope `read:org` only, no repo scopes) created by a `stackql` org Owner at https://github.com/settings/tokens/new. The server.json renderer reads the five `.sha256` files from the local `dist/` directory, so download the published checksum files from the release first.
>
> Install/upgrade the CLI (linux amd64 shown; assets exist per platform):
>
> ```bash
> curl -fsSL "https://github.com/modelcontextprotocol/registry/releases/latest/download/mcp-publisher_linux_amd64.tar.gz" | tar xz mcp-publisher
> sudo install -m 0755 mcp-publisher /usr/local/bin/mcp-publisher
> ```
>
> Publish:
>
> ```bash
> cd packaging/mcpb
> mkdir -p dist
> for t in linux-x64 linux-arm64 windows-x64 windows-arm64 darwin-universal; do
>   curl -fsSL -o dist/stackql-mcp-$t.mcpb.sha256 \
>     "https://github.com/stackql/stackql/releases/download/vX.Y.Z/stackql-mcp-$t.mcpb.sha256"
> done
> export MCP_GITHUB_TOKEN=<classic PAT with read:org scope>
> mcp-publisher login github
> make registry-publish VERSION=X.Y.Z
> ```

### 9. Commit the version pins (npm, PyPI, both plugins) and open the pin PR

Semi-automatic. The `npm-publish` job's version stamp lives only on the runner, so git still carries the previous release in `packaging/mcpb/npm/package.json`, `packaging/mcpb/pypi/pyproject.toml` and the two plugin packages. After 7a confirms `@stackql/mcp-server@X.Y.Z` is live, cut the pin branch from an up-to-date `main`, render and validate. From the repo root:

```bash
git switch main
git pull --ff-only origin main
git switch -c chore/pins-X.Y.Z     # the uncommitted pyproject.toml stamp from step 7b comes along
cd packaging/mcpb
make npm-manifest VERSION=X.Y.Z    # npm/package.json + both plugin packages (openai-plugin-manifest, claude-plugin-manifest)
make pypi-manifest VERSION=X.Y.Z   # pypi/pyproject.toml
cd ../..
npm view @stackql/mcp-server@X.Y.Z version
python3 packaging/openai-plugin/scripts/validate.py
python3 packaging/mcpb/scripts/validate-claude-plugin.py
python3 packaging/openai-plugin/scripts/smoke-test.py
python3 packaging/openai-plugin/scripts/smoke-test.py --launcher packaging/claude-plugin/server/bin/stackql-mcp.js
```

What the render changes, all of which is committed:

- `packaging/mcpb/npm/package.json`, `packaging/mcpb/npm/package-lock.json` (both `version` fields) and `packaging/mcpb/pypi/pyproject.toml`: `version` (their `platforms.json` renders are gitignored and re-rendered by CI).
- `packaging/openai-plugin/plugins/stackql/`: `plugin.json` version, the derived `.codex-plugin/plugin.json`, and the vendored payload `server/bin/stackql-mcp.js` (the npm launcher, verbatim), `server/platforms.json` (the pins for `X.Y.Z`), `LICENSE`, `assets/icon.png`, `skills/stackql-setup/SKILL.md`.
- `packaging/claude-plugin/`: `.claude-plugin/plugin.json` version and the same vendored payload.

Both plugins read the plugin from git, so their `platforms.json` is committed, unlike the wrappers'. The validators fail when any vendored file or version disagrees with `packaging/mcpb/npm`. Once they pass, commit, push and open the PR:

```bash
git add packaging/mcpb/npm packaging/mcpb/pypi/pyproject.toml packaging/openai-plugin/plugins packaging/claude-plugin
git status --short                 # only the files listed above, all staged
git commit -m "pins-X.Y.Z" -m "Summary:" -m "- Pin the npm and PyPI wrappers and both local stdio plugins to vX.Y.Z (release step 9); the committed plugin platforms.json pins match the release .mcpb.sha256 assets."
git push -u origin chore/pins-X.Y.Z
gh pr create --base main --title "pins-X.Y.Z" --body "Release step 9 for vX.Y.Z: pin the npm and PyPI wrappers and both local stdio plugins to X.Y.Z and the published bundle checksums."
```

The `stdio-plugins` workflow repeats validation and the smoke tests on four platforms, re-renders both plugins from the published checksums and fails if the committed payload differs, runs `claude plugin validate --strict`, and builds the ChatGPT directory ZIP as a run artifact. Merge it. The Codex repo marketplace (`codex plugin marketplace add stackql/stackql --sparse .agents/plugins --sparse packaging/openai-plugin`) serves the new pin as soon as the merge lands; nothing else to do for it.

Branch from `main`, not from a fix branch used during the release. `packaging/**` is in the Build workflow's `paths-ignore`, so the PR runs `stdio-plugins`, the `mcp-packaging` validation, Lint and CodeQL only (about 25 minutes); the full Build matrix does not run.

Steps 10 and 11 build from the local tree, so return to the merged `main` before them:

```bash
git switch main
git pull --ff-only origin main
```

This step does not change the MCPB, PyPI, OCI or MCP Registry artefacts.

### 10. ChatGPT plugin directory (OpenAI)

Manual, from the merged pin PR. The listing is a Skills-only upload of the plugin ZIP that carries the local MCP configuration (desktop only: the listing shows a Desktop only badge, installs from the ChatGPT desktop app, and works in threads that run locally). Source: developers.openai.com/plugins/deploy/desktop-only and deploy/submission.

One-time setup (tracked in stackql#893 and stackql.io#305):

- The submitting organization is allowlisted for local MCP submissions by the OpenAI representative: send them the platform organization ID (platform.openai.com > Settings > Organization > General, the `org-` value; sent 2026-11-05). Business verification is completed by an owner on the same page (Verify organization); submitters other than owners hold **Apps Management Write** (Settings > Organization > Members).
- Upload the first ZIP as soon as the allowlist lands, before the recording exists, to read the validator: `mcp_configuration_excluded` on the MCPs tab means the organization is not allowlisted yet (wait, do not strip the MCP configuration); the demo recording warning is expected until it is set.
- `https://stackql.io/terms` and `https://stackql.io/support` are live alongside `/privacy` and `/docs`; the manifest points at all four.
- `review.demo_recording_url` in `packaging/openai-plugin/plugins/stackql/plugin.json` points at a reviewer-accessible recording of the eight test cases (`validate.py` warns while it is unset); the five positive and three negative cases are already in the manifest.
- If the portal asks for domain verification, host the exact token at `https://stackql.io/.well-known/openai-apps-challenge` as plain text.

Per release:

```bash
cd packaging/mcpb
make openai-plugin-zip VERSION=X.Y.Z   # validates, then writes ../openai-plugin/dist/stackql-plugin-X.Y.Z.zip
```

or download the `stackql-chatgpt-plugin-X.Y.Z` artifact from the `stdio-plugins` run on the pin PR; the bytes are the same. Then at https://platform.openai.com/plugins open the existing StackQL plugin (first time: **Create plugin** > **Skills only**), **Upload plugin** with the ZIP, fix anything the Metadata & Skills and MCPs tabs flag (**Copy issues**, fix in `plugin.json`, re-render, re-upload), **Submit for review** with the policy attestations, and after approval **Publish plugin**. Only one review can be active per plugin; reviewer feedback arrives by email.

### 11. Anthropic directory (Claude plugin bundle)

Semi-automatic, from the merged pin PR. Anthropic's directory no longer accepts desktop extension (`.mcpb`) listings; the local server is listed inside the Claude plugin bundle under `packaging/claude-plugin`, which the directory reads from the root of the mirror repository `stackql/stackql-claude-plugin` (a subfolder plugin would be held for a reviewer on every version). The listing loads the server in Claude Code and in Cowork sessions on the user's computer; Claude Desktop chat keeps using the manually installed `.mcpb` from step 5. First-time setup (mirror repository, portal submission, migration of the June 2026 Desktop Extension listing) is in `packaging/mcpb/docs/anthropic-submission.md`.

Per release, after the pin PR merges, with `git` authorised for `stackql/stackql-claude-plugin` (or `SDK_MIRROR_TOKEN` exported):

```bash
cd packaging/mcpb
make claude-plugin-mirror VERSION=X.Y.Z   # validates, then pushes packaging/claude-plugin to the mirror's main and tags vX.Y.Z
```

The push is idempotent and immutable: an existing `vX.Y.Z` tag with a different tree fails (cut the next release instead). The directory picks up the commit through the GitHub push webhook (or its scheduled check), validates and scans it, and the version goes live per the plugin's auto-publish setting; if a reviewer publishes each version, select **Publish** on the plugin's page at https://claude.ai/directory/manage. A version held for a reviewer is not a rejection; the expected holds (the node launcher the validator cannot follow, and credentials read from the user's machine) and the warnings that are by design are documented in the submission checklist, together with the answers given on 2026-11-05 (listed on Claude Code and Cowork only, data handling, compliance contact). Auto-publish is on and the push webhook is configured on the mirror, so after the first version is published by us or the reviewer, each `make claude-plugin-mirror` push is scanned within minutes and goes live on its own (the directory also polls `main` about every 6 hours).

### 12. Assurance

Manual, read-only, after step 11. One command checks every surface in the table at the top of this document:

```bash
# from within a python venv created previously
# in the `packaging/mcpb` directory, run...
make check-published VERSION=1.2.1028
```

Use the version being released; omit `VERSION` to check the latest release. The output prints boxed tables, sized to the terminal: the passing rows first, then the rows to confirm in a vendor portal, then the failing rows at the end. The rows:

| Row | Passes when | Step |
| --- | --- | --- |
| `release` | `vX.Y.Z` is GitHub's latest release and carries the 9 build assets, the 6 `.mcpb` bundles and a `.sha256` sidecar for each | 1 to 5 |
| `proxy` | releases.stackql.io serves the 5 platform bundles for `X.Y.Z`, and `latest` serves `X.Y.Z` | 6 |
| `oci`, `cargo`, `go`, `dotnet` | `X.Y.Z` is published and is the registry's latest | 5 |
| `npm`, `pypi` | `X.Y.Z` is published and is the registry's latest | 7a, 7b |
| `choco` | `stackql` `X.Y.Z` passed moderation and is the latest version | 6a |
| `mcp-registry` | `X.Y.Z` is active and latest, and its packages and bundle checksums match the release | 8 |
| `github-mcp` | the GitHub MCP Registry lists `X.Y.Z`, carries the pinned `repository.id`, and its star count is within a small tolerance of the live count | 8 |
| `pins` | `main` carries `X.Y.Z` in the six manifests the pin PR stamps | 9 |
| `codex` | `.agents/plugins/marketplace.json` on `main` lists the plugin, whose `server/platforms.json` on `main` pins `X.Y.Z` and the release checksums | 9 |
| `chatgpt-dir` | portal row: confirm `stackql-plugin-X.Y.Z.zip` is approved and published at platform.openai.com/plugins | 10 |
| `claude-mirror` | `stackql/stackql-claude-plugin` has tag `vX.Y.Z`, its `main` is at that tag, its files equal `packaging/claude-plugin` on `main`, and it carries plugin version `X.Y.Z` and the release checksums | 11 |
| `claude-dir` | portal row: confirm `X.Y.Z` shows as published on the plugin's page at claude.ai/directory/manage | 11 |

Neither vendor directory has a public read API for a listing's version, so the two portal rows name what to confirm in the portal and do not change the exit status. The release is fully published when every other row passes and both portals show `X.Y.Z` published. Two rows can trail their step: `github-mcp` by up to two hours after the registry publish, and `choco` stays at `Submitted` until the automated moderation checks pass, typically 1 to 2 hours after the step 6a push. Set `GH_TOKEN` (for example `GH_TOKEN=$(gh auth token)`) if a run hits the anonymous GitHub API limit of 60 calls an hour; a run makes 8.

### Credentials and access, by step

| Step | Needs | Where it lives |
| --- | --- | --- |
| 1 to 2 | push rights on `stackql/stackql`, `gh auth login` | local |
| 3 | Authenticode hardware token, `stackql-windows-installer`, `gh auth login` | Windows workstation |
| 4 | Apple Developer ID chain, `stackql-mac-installer`, `gh auth login` | MacInCloud |
| 4a | `gh auth login` (read access is enough) | local |
| 5 | repo secrets `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN`, `CARGO_REGISTRY_TOKEN`, `SDK_MIRROR_TOKEN`; OIDC for npm and NuGet | GitHub Actions |
| 6 | push rights on `stackql/releases.stackql.io` | local |
| 6a | push rights on `stackql/stackql-windows-installer`; `CHOCOLATEY_API_KEY` secret in that repo | local, GitHub Actions |
| 7a | trusted publisher configuration for `@stackql/mcp-server` (package owner) | npmjs.com |
| 7b | PyPI API token (`__token__`) | `packaging/mcpb/.env`, gitignored |
| 8 | OIDC (workflow) or `mcp-publisher login github` with a `read:org` PAT | GitHub Actions or local |
| 9 | push rights on `stackql/stackql` | local |
| 10 | OpenAI platform organization owner or Apps Management Write; local MCP allowlist | platform.openai.com |
| 11 | push rights on `stackql/stackql-claude-plugin` (or `SDK_MIRROR_TOKEN`); a paid claude.ai plan with the GitHub account connected | local, claude.ai/directory/manage |
