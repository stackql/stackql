#!/usr/bin/env python3
"""Verify the build artefacts on a stackql GitHub release before it is packaged.

Step 4a of docs/stackql_release_process.md: run it after steps 2 to 4 have
attached the build artefacts and before step 5 (mcp-packaging) packages them.
It is read-only: nothing on the release is uploaded, changed or deleted. For
release vX.Y.Z it checks that:

  1. The release is published, not a draft (mcp-packaging downloads the assets
     from the public download URLs, which a draft does not serve), and its tag
     points at the commit built by build Z of the build workflow on main.
  2. All nine build artefacts are attached with a sha256 digest recorded by
     GitHub: the Linux zips and Debian package zips (step 2), the signed
     Windows MSIs and zips (step 3) and the notarized darwin pkg (step 4).
  3. Each has an <asset>.sha256 sidecar holding one sha256sum line for that
     asset, with the digest GitHub recorded for the attached bytes.
  4. The four step 2 assets are the build run's artifact zips, byte for byte
     (the digest GitHub recorded for each artifact).
  5. Unless --skip-download, for the assets step 5 packages: each signed
     Windows zip downloads from its public URL with the recorded digest and
     holds a stackql.exe for its architecture that embeds the built commit and
     carries an Authenticode signature naming the publisher; the darwin pkg's
     table of contents (read with a range request, not a full download)
     carries a Developer ID Installer signature naming the publisher.

The signature checks confirm a signature is present and names the publisher;
they do not validate the certificate chain or the notarization ticket. The
step 3 and step 4 scripts validate those before they upload. Every check runs
and is reported, and the exit status is 1 if any check failed.

Requires the gh CLI, authenticated (gh auth login).

Usage (from the repo root):
  python cicd/python/verify_release_assets.py 1.2.1028
  python cicd/python/verify_release_assets.py v1.2.1028 --skip-download
"""

import argparse
import base64
import os
import re
import shutil
import struct
import sys
import urllib.request
import zipfile
import zlib
from typing import Dict, List, Optional, Tuple

import attach_build_artifacts as attach
from attach_build_artifacts import ReleaseError

DOWNLOAD_BASE = 'https://github.com/{repo}/releases/download/{tag}/{asset}'
PUBLISHER = 'StackQL Studios Pty Ltd'

# Step 2 attaches each build artifact as <artifact>.zip, unaltered.
LINUX_ASSETS = [f'{name}.zip' for name in attach.BINARY_ARTIFACTS + attach.DEB_ARTIFACTS]
WINDOWS_ASSETS = ['stackql_windows_amd64.msi', 'stackql_windows_amd64.zip',
                  'stackql_windows_arm64.msi', 'stackql_windows_arm64.zip']
DARWIN_PKG = 'stackql_darwin_multiarch.pkg'
REQUIRED_ASSETS = LINUX_ASSETS + WINDOWS_ASSETS + [DARWIN_PKG]

# The signed Windows zips step 5 packages: PE machine type and display name.
WINDOWS_ZIP_MACHINES = {
    'stackql_windows_amd64.zip': (0x8664, 'x64'),
    'stackql_windows_arm64.zip': (0xAA64, 'ARM64'),
}
WINDOWS_EXE = 'stackql.exe'

PE_SECURITY_DIRECTORY = 4
WIN_CERT_REVISION_2_0 = 0x0200
WIN_CERT_TYPE_PKCS_SIGNED_DATA = 0x0002

# magic, header size, version, compressed and uncompressed TOC length, checksum algorithm
XAR_HEADER = struct.Struct('>4sHHQQI')
PKG_HEAD_BYTES = 64 * 1024


class Report:
    def __init__(self) -> None:
        self.passed = 0
        self.failed = 0

    def check(self, ok: bool, label: str, problem: str = '') -> bool:
        if ok:
            self.passed += 1
            print(f'  OK    {label}')
        else:
            self.failed += 1
            print(f'  FAIL  {label}: {problem}')
        return ok


def parse_sidecar(content: str, asset: str) -> str:
    """Return the lowercase hex digest of a sha256sum sidecar written for asset."""
    lines = content.splitlines()
    if len(lines) != 1:
        raise ReleaseError(f'holds {len(lines)} lines, expected one sha256sum line')
    match = re.fullmatch(r'([0-9a-fA-F]{64}) [ *](\S+)', lines[0])
    if not match:
        raise ReleaseError(f'is not a sha256sum line: {lines[0]!r}')
    if match.group(2) != asset:
        raise ReleaseError(f'names {match.group(2)}, not {asset}')
    return match.group(1).lower()


def asset_problem(asset: str, recorded: Optional[str], sidecar: Optional[str]) -> str:
    """Return why an asset fails, or '' if it passes. recorded is the digest
    GitHub recorded (None when the asset is not attached, '' when GitHub
    recorded none); sidecar is the content of <asset>.sha256 (None when it is
    not attached)."""
    if recorded is None:
        return 'not attached'
    if not recorded.startswith('sha256:'):
        return 'attached, but GitHub recorded no sha256 digest for it'
    if sidecar is None:
        return f'{asset}.sha256 is not attached'
    try:
        hex_digest = parse_sidecar(sidecar, asset)
    except ReleaseError as err:
        return f'{asset}.sha256 {err}'
    if f'sha256:{hex_digest}' != recorded:
        return f'{asset}.sha256 records {hex_digest}, GitHub recorded {recorded} for the attached bytes'
    return ''


def pe_signature(image: bytes) -> Tuple[int, bytes]:
    """Return the PE machine type of an executable and the PKCS#7 blob of its
    Authenticode signature (b'' when it is unsigned)."""
    if len(image) < 0x40 or image[:2] != b'MZ':
        raise ReleaseError('not a PE executable (no MZ header)')
    pe = struct.unpack_from('<I', image, 0x3C)[0]
    if image[pe:pe + 4] != b'PE\0\0':
        raise ReleaseError('not a PE executable (no PE signature)')
    machine = struct.unpack_from('<H', image, pe + 4)[0]
    optional = pe + 24
    magic = struct.unpack_from('<H', image, optional)[0]
    if magic == 0x20B:
        directories = optional + 112
    elif magic == 0x10B:
        directories = optional + 96
    else:
        raise ReleaseError(f'unknown PE optional header magic {magic:#x}')
    if struct.unpack_from('<I', image, directories - 4)[0] <= PE_SECURITY_DIRECTORY:
        return machine, b''
    # The certificate table entry holds a file offset, not an RVA.
    offset, size = struct.unpack_from('<II', image, directories + 8 * PE_SECURITY_DIRECTORY)
    if size == 0:
        return machine, b''
    if size < 8 or offset + size > len(image):
        raise ReleaseError('the certificate table lies outside the executable')
    length, revision, cert_type = struct.unpack_from('<IHH', image, offset)
    if (revision, cert_type) != (WIN_CERT_REVISION_2_0, WIN_CERT_TYPE_PKCS_SIGNED_DATA) \
            or length < 8 or offset + length > len(image):
        raise ReleaseError(f'the certificate table is not an Authenticode signature '
                           f'(revision {revision:#x}, type {cert_type:#x})')
    return machine, image[offset + 8:offset + length]


def xar_toc_end(head: bytes) -> int:
    """Return how many bytes from the start of a flat pkg (a xar archive) hold
    its header and compressed table of contents."""
    if len(head) < XAR_HEADER.size:
        raise ReleaseError(f'only {len(head)} bytes read, too short for a xar header')
    magic, header_size, _, compressed, _, _ = XAR_HEADER.unpack_from(head)
    if magic != b'xar!':
        raise ReleaseError('not a flat pkg (no xar header)')
    return header_size + compressed


def xar_toc(head: bytes) -> str:
    end = xar_toc_end(head)
    if len(head) < end:
        raise ReleaseError(f'the table of contents ends at byte {end}, only {len(head)} bytes read')
    header_size = XAR_HEADER.unpack_from(head)[1]
    return zlib.decompress(head[header_size:end]).decode('utf-8')


def pkg_signer(toc: str) -> str:
    """Return the Developer ID Installer identity in the leaf certificate of a
    flat pkg's signature, or '' when the pkg is unsigned."""
    signature = re.search(r'<signature style="RSA">(.*?)</signature>', toc, re.S)
    if not signature:
        return ''
    leaf = re.search(r'<X509Certificate>(.*?)</X509Certificate>', signature.group(1), re.S)
    if not leaf:
        return ''
    der = base64.b64decode(''.join(leaf.group(1).split()))
    identity = re.search(rb'Developer ID Installer: [ -~]+?\([A-Z0-9]{10}\)', der)
    return identity.group(0).decode('ascii') if identity else ''


def http_get(url: str, dest: Optional[str] = None, limit: Optional[int] = None) -> bytes:
    """GET a public release URL, as mcp-packaging does. With dest, stream the
    body to that file; with limit, request and read at most that many bytes."""
    headers = {'User-Agent': 'stackql-release-verify'}
    if limit is not None:
        headers['Range'] = f'bytes=0-{limit - 1}'
    try:
        with urllib.request.urlopen(urllib.request.Request(url, headers=headers), timeout=120) as response:
            if dest is None:
                # read(limit) caps the read even if the server ignores the range.
                return response.read(limit) if limit is not None else response.read()
            with open(dest, 'wb') as handle:
                shutil.copyfileobj(response, handle, 1 << 20)
            return b''
    except OSError as err:
        raise ReleaseError(f'GET {url} failed: {err}')


def read_release(repo: str, tag: str) -> dict:
    # gh release view also finds a draft, which the releases/tags API does not.
    try:
        return attach.gh_json('release', 'view', tag, '-R', repo,
                              '--json', 'tagName,isDraft,isPrerelease,assets')
    except ReleaseError as err:
        raise ReleaseError(f'release {tag} could not be read from {repo} (create it in step 1): {err}')


def read_sidecar(repo: str, tag: str, name: str) -> str:
    return attach.gh('release', 'download', tag, '-R', repo, '-p', name, '-O', '-')


def check_windows_zip(report: Report, repo: str, tag: str, asset: str, recorded: str,
                      commit: str, workdir: str) -> None:
    path = os.path.join(workdir, asset)
    url = DOWNLOAD_BASE.format(repo=repo, tag=tag, asset=asset)
    try:
        http_get(url, dest=path)
    except ReleaseError as err:
        report.check(False, f'{asset} downloads from {url}', str(err))
        return
    local = f'sha256:{attach.sha256_file(path)}'
    if not report.check(local == recorded, f'{asset} downloads with the recorded digest',
                        f'downloaded {local}, GitHub recorded {recorded}'):
        return
    try:
        with zipfile.ZipFile(path) as archive:
            corrupt = archive.testzip()
            if corrupt is not None:
                raise ReleaseError(f'failed the zip integrity test at {corrupt}')
            if WINDOWS_EXE not in archive.namelist():
                raise ReleaseError(f'holds {", ".join(archive.namelist())}, no {WINDOWS_EXE}')
            image = archive.read(WINDOWS_EXE)
        machine, signature = pe_signature(image)
    except (ReleaseError, zipfile.BadZipFile) as err:
        report.check(False, f'{asset} holds a {WINDOWS_EXE}', str(err))
        return
    expected_machine, arch = WINDOWS_ZIP_MACHINES[asset]
    report.check(machine == expected_machine, f'{asset}: {WINDOWS_EXE} is {arch}',
                 f'PE machine type is {machine:#06x}, expected {expected_machine:#06x}')
    report.check(commit.encode('ascii') in image, f'{asset}: {WINDOWS_EXE} embeds commit {commit[:7]}',
                 f'the commit {commit} is not linked into it, so it was not built from {tag}')
    if not signature:
        report.check(False, f'{asset}: {WINDOWS_EXE} is Authenticode signed', 'it carries no signature')
    else:
        report.check(PUBLISHER.encode('ascii') in signature,
                     f'{asset}: {WINDOWS_EXE} is Authenticode signed by {PUBLISHER}',
                     f'it is signed, but no certificate in the signature names {PUBLISHER}')


def check_darwin_pkg(report: Report, repo: str, tag: str) -> None:
    url = DOWNLOAD_BASE.format(repo=repo, tag=tag, asset=DARWIN_PKG)
    try:
        head = http_get(url, limit=PKG_HEAD_BYTES)
        end = xar_toc_end(head)
        if end > len(head):
            head = http_get(url, limit=end)
        signer = pkg_signer(xar_toc(head))
    except (ReleaseError, zlib.error, ValueError) as err:
        report.check(False, f'{DARWIN_PKG} table of contents reads from {url}', str(err))
        return
    if not signer:
        report.check(False, f'{DARWIN_PKG} is signed with a Developer ID Installer certificate',
                     'its table of contents carries no Developer ID Installer signature')
    else:
        report.check(PUBLISHER in signer, f'{DARWIN_PKG} is signed by {signer}',
                     f'the signer does not name {PUBLISHER}')


def verify(args: argparse.Namespace) -> int:
    version = attach.parse_version(args.version)
    tag = f'v{version}'
    number = attach.build_number(version)
    repo = args.repo

    release = read_release(repo, tag)
    run = attach.get_run(repo, args.run_id) if args.run_id else \
        attach.find_run(repo, args.workflow, args.branch, number)
    print(f'release   : {repo} {tag}')
    print(f"build {run['number']:<4}: run {run['databaseId']} (branch {run['headBranch']}, "
          f"commit {run['headSha'][:7]}, conclusion {run['conclusion']})")
    report = Report()

    print()
    print('release')
    report.check(not release['isDraft'], 'published, not a draft',
                 'it is a draft; publish it, mcp-packaging downloads from the public URLs')
    report.check(run['number'] == number, f'run {run["databaseId"]} is build {number}',
                 f"it is build {run['number']}")
    report.check(run['conclusion'] == 'success', f"build {run['number']} succeeded",
                 f"it concluded '{run['conclusion']}'")
    commit = attach.tag_commit(repo, tag)
    report.check(commit == run['headSha'], f"tag {tag} points at {run['headSha'][:7]}, the commit build {run['number']} built",
                 f"it points at {commit[:7]}")

    attached: Dict[str, str] = {a['name']: (a.get('digest') or '') for a in release['assets']}
    print()
    print('build artefacts and their .sha256 sidecars')
    for asset in REQUIRED_ASSETS:
        recorded = attached.get(asset)
        sidecar_name = f'{asset}.sha256'
        sidecar = read_sidecar(repo, tag, sidecar_name) if recorded and sidecar_name in attached else None
        problem = asset_problem(asset, recorded, sidecar)
        report.check(not problem, f'{asset} {recorded}' if recorded else asset, problem)

    print()
    print(f"step 2 assets are the artifacts of build {run['number']}")
    artifacts = attach.run_artifacts(repo, run['databaseId'])
    for asset in LINUX_ASSETS:
        name = asset[:-len('.zip')]
        artifact = artifacts.get(name)
        if artifact is None:
            report.check(False, f'{asset} == artifact {name}', f"run {run['databaseId']} has no artifact {name}")
            continue
        report.check(attached.get(asset) == artifact.get('digest'), f'{asset} == artifact {name}',
                     f"the release holds {attached.get(asset) or 'nothing'}, "
                     f"the artifact is {artifact.get('digest') or 'not digested'}")

    if args.skip_download:
        print()
        print('--skip-download: the signed Windows zips and the darwin pkg signature were not inspected')
    elif release['isDraft']:
        print()
        print('draft release: the public download URLs do not serve it, so nothing was downloaded')
    else:
        workdir = args.workdir or os.path.join(attach.repo_root(), 'dist', 'release-assets', tag, 'verify')
        os.makedirs(workdir, exist_ok=True)
        print()
        print(f'signed Windows zips step 5 packages (downloaded to {workdir})')
        for asset in WINDOWS_ZIP_MACHINES:
            if attached.get(asset, '').startswith('sha256:'):
                check_windows_zip(report, repo, tag, asset, attached[asset], run['headSha'], workdir)
            else:
                report.check(False, f'{asset} inspected', 'not attached with a recorded digest, see above')
        print()
        print('darwin pkg step 5 packages (table of contents only)')
        check_darwin_pkg(report, repo, tag)

    others = sorted(name for name in attached
                    if name not in REQUIRED_ASSETS and name[:-len('.sha256')] not in REQUIRED_ASSETS)
    if others:
        print()
        print(f'not checked here: {", ".join(others)}')

    print()
    if report.failed:
        print(f'{report.failed} of {report.passed + report.failed} checks failed: fix the release before step 5')
        return 1
    print(f'all {report.passed} checks passed: {tag} is ready for step 5 (mcp-packaging)')
    return 0


def main(argv: Optional[List[str]] = None) -> int:
    parser = argparse.ArgumentParser(
        description='Verify the build artefacts on a stackql release before step 5 packages them (read-only).')
    parser.add_argument('version', help='release version, for example 1.2.1028 or v1.2.1028')
    parser.add_argument('--skip-download', action='store_true',
                        help='check the release metadata and sidecars only; do not download the signed '
                             'Windows zips or read the darwin pkg signature')
    parser.add_argument('--run-id', type=int,
                        help='build workflow run id to use instead of resolving it from the build number')
    parser.add_argument('--workdir',
                        help='download directory (default: dist/release-assets/v<version>/verify under the repo root)')
    parser.add_argument('--repo', default=attach.DEFAULT_REPO, help=f'GitHub repository (default: {attach.DEFAULT_REPO})')
    parser.add_argument('--workflow', default=attach.DEFAULT_WORKFLOW,
                        help=f'build workflow file (default: {attach.DEFAULT_WORKFLOW})')
    parser.add_argument('--branch', default=attach.DEFAULT_BRANCH,
                        help=f'branch the build ran on (default: {attach.DEFAULT_BRANCH})')
    args = parser.parse_args(argv)
    try:
        return verify(args)
    except ReleaseError as err:
        print(f'error: {err}', file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())
