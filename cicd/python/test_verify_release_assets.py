import base64
import contextlib
import hashlib
import io
import os
import re
import struct
import tempfile
import unittest
import zipfile
import zlib
from unittest import mock

import attach_build_artifacts as attach
import verify_release_assets as verify

# Synthetic, not a real release: the version only has to be well formed.
VERSION = '9.8.765'
TAG = f'v{VERSION}'
COMMIT = 'f7b4116' + '0' * 33
RUN = {'databaseId': 111, 'number': 765, 'headSha': COMMIT, 'headBranch': 'main', 'conclusion': 'success'}


def hex_for(name: str) -> str:
    return hashlib.sha256(name.encode('utf-8')).hexdigest()


def make_pe(machine: int, signature: bytes = None, pe32plus: bool = True, payload: bytes = b'') -> bytes:
    pe = 0x40
    optional = pe + 24
    directories = optional + (112 if pe32plus else 96)
    image = bytearray(directories + 16 * 8)
    image[:2] = b'MZ'
    struct.pack_into('<I', image, 0x3C, pe)
    image[pe:pe + 4] = b'PE\0\0'
    struct.pack_into('<H', image, pe + 4, machine)
    struct.pack_into('<H', image, optional, 0x20B if pe32plus else 0x10B)
    struct.pack_into('<I', image, directories - 4, 16)
    image += payload
    if signature is not None:
        cert = struct.pack('<IHH', 8 + len(signature), 0x0200, 0x0002) + signature
        struct.pack_into('<II', image, directories + 8 * verify.PE_SECURITY_DIRECTORY, len(image), len(cert))
        image += cert
    return bytes(image)


def make_pkg_head(toc: str) -> bytes:
    compressed = zlib.compress(toc.encode('utf-8'))
    return verify.XAR_HEADER.pack(b'xar!', verify.XAR_HEADER.size, 1, len(compressed), len(toc), 1) \
        + compressed + b'\0' * 64


def signed_toc(identity: bytes) -> str:
    leaf = base64.b64encode(b'0\x82\x05\xb9...1)0\'\x06\x03U\x04\x03\x0c ' + identity + b'1\x130\x11').decode()
    return ('<?xml version="1.0"?><xar><toc><signature style="RSA"><offset>20</offset>'
            f'<KeyInfo><X509Data><X509Certificate>{leaf[:40]}\n{leaf[40:]}</X509Certificate>'
            '<X509Certificate>QUJD</X509Certificate></X509Data></KeyInfo></signature></toc></xar>')


class SidecarTests(unittest.TestCase):
    def test_parses_a_sha256sum_line(self):
        digest = hex_for('a')
        self.assertEqual(verify.parse_sidecar(f'{digest}  stackql.zip\n', 'stackql.zip'), digest)

    def test_accepts_crlf_binary_mode_and_uppercase(self):
        digest = hex_for('b')
        self.assertEqual(verify.parse_sidecar(f'{digest.upper()} *stackql.zip\r\n', 'stackql.zip'), digest)

    def test_rejects_another_asset_name(self):
        with self.assertRaisesRegex(attach.ReleaseError, 'names other.zip'):
            verify.parse_sidecar(f'{hex_for("c")}  other.zip\n', 'stackql.zip')

    def test_rejects_more_than_one_line(self):
        line = f'{hex_for("d")}  stackql.zip\n'
        with self.assertRaisesRegex(attach.ReleaseError, '2 lines'):
            verify.parse_sidecar(line + line, 'stackql.zip')

    def test_rejects_a_bare_digest(self):
        with self.assertRaisesRegex(attach.ReleaseError, 'not a sha256sum line'):
            verify.parse_sidecar(hex_for('e') + '\n', 'stackql.zip')


class AssetProblemTests(unittest.TestCase):
    ASSET = 'stackql_linux_amd64.zip'

    def sidecar(self, digest: str) -> str:
        return f'{digest}  {self.ASSET}\n'

    def test_passes_when_sidecar_matches_recorded_digest(self):
        digest = hex_for('ok')
        self.assertEqual(verify.asset_problem(self.ASSET, f'sha256:{digest}', self.sidecar(digest)), '')

    def test_not_attached(self):
        self.assertEqual(verify.asset_problem(self.ASSET, None, None), 'not attached')

    def test_no_recorded_digest(self):
        self.assertIn('no sha256 digest', verify.asset_problem(self.ASSET, '', None))

    def test_sidecar_missing(self):
        self.assertEqual(verify.asset_problem(self.ASSET, f'sha256:{hex_for("x")}', None),
                         f'{self.ASSET}.sha256 is not attached')

    def test_sidecar_disagrees_with_recorded_digest(self):
        problem = verify.asset_problem(self.ASSET, f'sha256:{hex_for("x")}', self.sidecar(hex_for('y')))
        self.assertIn(f'records {hex_for("y")}', problem)

    def test_malformed_sidecar(self):
        problem = verify.asset_problem(self.ASSET, f'sha256:{hex_for("x")}', 'garbage\n')
        self.assertTrue(problem.startswith(f'{self.ASSET}.sha256 is not a sha256sum line'))


class PeSignatureTests(unittest.TestCase):
    def test_signed_pe32plus(self):
        machine, signature = verify.pe_signature(make_pe(0xAA64, b'pkcs7 StackQL'))
        self.assertEqual(machine, 0xAA64)
        self.assertEqual(signature, b'pkcs7 StackQL')

    def test_signed_pe32(self):
        machine, signature = verify.pe_signature(make_pe(0x8664, b'pkcs7', pe32plus=False))
        self.assertEqual((machine, signature), (0x8664, b'pkcs7'))

    def test_unsigned(self):
        self.assertEqual(verify.pe_signature(make_pe(0x8664)), (0x8664, b''))

    def test_not_a_pe(self):
        with self.assertRaisesRegex(attach.ReleaseError, 'no MZ header'):
            verify.pe_signature(b'\x7fELF' + b'\0' * 100)

    def test_certificate_table_that_is_not_authenticode(self):
        image = bytearray(make_pe(0x8664, b'pkcs7'))
        image[-(8 + 5) + 6:-(8 + 5) + 8] = struct.pack('<H', 0x0001)  # WIN_CERT_TYPE_X509
        with self.assertRaisesRegex(attach.ReleaseError, 'not an Authenticode signature'):
            verify.pe_signature(bytes(image))


class PkgSignerTests(unittest.TestCase):
    IDENTITY = b'Developer ID Installer: Example Pty Ltd (ABCDE12345)'

    def test_reads_the_leaf_certificate_identity(self):
        toc = verify.xar_toc(make_pkg_head(signed_toc(self.IDENTITY)))
        self.assertEqual(verify.pkg_signer(toc), self.IDENTITY.decode())

    def test_unsigned_pkg(self):
        toc = verify.xar_toc(make_pkg_head('<xar><toc><file><name>Distribution</name></file></toc></xar>'))
        self.assertEqual(verify.pkg_signer(toc), '')

    def test_toc_end_from_header(self):
        head = make_pkg_head('<xar/>')
        self.assertEqual(verify.xar_toc_end(head), len(head) - 64)

    def test_not_a_xar_archive(self):
        with self.assertRaisesRegex(attach.ReleaseError, 'no xar header'):
            verify.xar_toc_end(b'PK\x03\x04' + b'\0' * 40)

    def test_truncated_toc(self):
        head = make_pkg_head(signed_toc(self.IDENTITY))
        with self.assertRaisesRegex(attach.ReleaseError, 'only 40 bytes read'):
            verify.xar_toc(head[:40])


class AssetListTests(unittest.TestCase):
    def test_covers_every_asset_step_5_packages(self):
        makefile = os.path.join(attach.repo_root(), 'packaging', 'mcpb', 'Makefile')
        with open(makefile, encoding='utf-8') as handle:
            text = handle.read()
        match = re.search(r'^ASSETS :=((?:.*\\\n)*.*)$', text, re.M)
        self.assertIsNotNone(match, 'ASSETS := not found in packaging/mcpb/Makefile')
        packaged = match.group(1).replace('\\', ' ').split()
        self.assertTrue(packaged)
        self.assertEqual(sorted(set(packaged) - set(verify.REQUIRED_ASSETS)), [])
        windows_zips = [name for name in packaged if name.startswith('stackql_windows_')]
        self.assertEqual(sorted(windows_zips), sorted(verify.WINDOWS_ZIP_MACHINES))
        self.assertIn(verify.DARWIN_PKG, packaged)


def full_release(draft: bool = False):
    assets = []
    for name in verify.REQUIRED_ASSETS:
        assets.append({'name': name, 'digest': f'sha256:{hex_for(name)}'})
        assets.append({'name': f'{name}.sha256', 'digest': f'sha256:{hex_for(name + "s")}'})
    assets.append({'name': 'stackql-mcp-linux-x64.mcpb', 'digest': 'sha256:' + hex_for('mcpb')})
    return {'tagName': TAG, 'isDraft': draft, 'isPrerelease': False, 'assets': assets}


def sidecars(overrides=None):
    overrides = overrides or {}

    def read(repo, tag, name):
        asset = name[:-len('.sha256')]
        return overrides.get(name, f'{hex_for(asset)}  {asset}\n')
    return read


class VerifyTests(unittest.TestCase):
    def run_verify(self, release, read_sidecar, argv=(), commit=COMMIT):
        artifacts = {name[:-len('.zip')]: {'digest': f'sha256:{hex_for(name)}'} for name in verify.LINUX_ASSETS}
        out = io.StringIO()
        with mock.patch.object(verify, 'read_release', return_value=release), \
                mock.patch.object(verify, 'read_sidecar', side_effect=read_sidecar), \
                mock.patch.object(verify, 'http_get', side_effect=AssertionError('no downloads expected')), \
                mock.patch.object(attach, 'find_run', return_value=dict(RUN)), \
                mock.patch.object(attach, 'tag_commit', return_value=commit), \
                mock.patch.object(attach, 'run_artifacts', return_value=artifacts), \
                contextlib.redirect_stdout(out):
            code = verify.main([VERSION, *argv])
        return code, out.getvalue()

    def test_complete_release_passes(self):
        code, out = self.run_verify(full_release(), sidecars(), ['--skip-download'])
        self.assertEqual(code, 0, out)
        self.assertIn(f'all 17 checks passed: {TAG} is ready for step 5', out)
        self.assertIn('not checked here: stackql-mcp-linux-x64.mcpb', out)

    def test_every_problem_is_reported(self):
        release = full_release()
        release['assets'] = [a for a in release['assets'] if a['name'] != 'stackql_windows_arm64.msi']
        bad = {'stackql_linux_arm64.zip.sha256': f'{hex_for("wrong")}  stackql_linux_arm64.zip\n'}
        code, out = self.run_verify(release, sidecars(bad), ['--skip-download'], commit='0' * 40)
        self.assertEqual(code, 1)
        self.assertIn(f'FAIL  tag {TAG} points at', out)
        self.assertIn('FAIL  stackql_windows_arm64.msi: not attached', out)
        self.assertIn(f'stackql_linux_arm64.zip.sha256 records {hex_for("wrong")}', out)
        self.assertIn('3 of 17 checks failed', out)

    def test_draft_release_fails_without_downloading(self):
        code, out = self.run_verify(full_release(draft=True), sidecars())
        self.assertEqual(code, 1)
        self.assertIn('FAIL  published, not a draft', out)
        self.assertIn('nothing was downloaded', out)

    def test_step_2_asset_that_is_not_the_build_artifact(self):
        release = full_release()
        for asset in release['assets']:
            if asset['name'] == 'amd64-artifact-deb.zip':
                asset['digest'] = f'sha256:{hex_for("rebuilt")}'
        overrides = {'amd64-artifact-deb.zip.sha256': f'{hex_for("rebuilt")}  amd64-artifact-deb.zip\n'}
        code, out = self.run_verify(release, sidecars(overrides), ['--skip-download'])
        self.assertEqual(code, 1)
        self.assertIn('FAIL  amd64-artifact-deb.zip == artifact amd64-artifact-deb', out)


class WindowsZipTests(unittest.TestCase):
    ASSET = 'stackql_windows_arm64.zip'

    def check(self, image: bytes):
        with tempfile.TemporaryDirectory() as workdir:
            buffer = io.BytesIO()
            with zipfile.ZipFile(buffer, 'w', zipfile.ZIP_DEFLATED) as archive:
                archive.writestr(verify.WINDOWS_EXE, image)
            data = buffer.getvalue()
            path = os.path.join(workdir, self.ASSET)
            with open(path, 'wb') as handle:
                handle.write(data)
            recorded = f'sha256:{attach.sha256_file(path)}'
            os.remove(path)

            def download(url, dest=None, limit=None):
                self.assertEqual(url, f'https://github.com/stackql/stackql/releases/download/{TAG}/{self.ASSET}')
                with open(dest, 'wb') as handle:
                    handle.write(data)
                return b''

            report = verify.Report()
            out = io.StringIO()
            with mock.patch.object(verify, 'http_get', side_effect=download), contextlib.redirect_stdout(out):
                verify.check_windows_zip(report, 'stackql/stackql', TAG, self.ASSET, recorded, COMMIT, workdir)
        return report, out.getvalue()

    def test_signed_arm64_exe_from_the_commit(self):
        image = make_pe(0xAA64, b'cert ' + verify.PUBLISHER.encode(), payload=COMMIT.encode())
        report, out = self.check(image)
        self.assertEqual((report.passed, report.failed), (4, 0), out)

    def test_unsigned_x64_exe_from_another_commit(self):
        report, out = self.check(make_pe(0x8664, payload=b'0' * 40))
        self.assertEqual((report.passed, report.failed), (1, 3), out)
        self.assertIn('FAIL  stackql_windows_arm64.zip: stackql.exe is ARM64', out)
        self.assertIn('it carries no signature', out)

    def test_signed_by_someone_else(self):
        report, out = self.check(make_pe(0xAA64, b'cert Other Pty Ltd', payload=COMMIT.encode()))
        self.assertEqual(report.failed, 1, out)
        self.assertIn(f'no certificate in the signature names {verify.PUBLISHER}', out)


if __name__ == '__main__':
    unittest.main()
