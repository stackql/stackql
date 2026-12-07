import contextlib
import io
import tempfile
import unittest
from unittest import mock

import attach_build_artifacts as attach

# Synthetic, not a real release: the version only has to be well formed.
VERSION = '9.8.765'
TAG = f'v{VERSION}'
BUILD_NUMBER = 765


class GhTests(unittest.TestCase):
    def test_gh_decodes_output_as_utf8(self):
        # Regression: on Windows the default cp1252 decoding of gh output crashed
        # the stdout reader thread on the first non-cp1252 byte.
        completed = mock.Mock(returncode=0, stdout='{"sha": "f7b4116"}', stderr='')
        with mock.patch.object(attach.subprocess, 'run', return_value=completed) as run:
            self.assertEqual(attach.gh('api', f'repos/stackql/stackql/commits/{TAG}'),
                             '{"sha": "f7b4116"}')
        self.assertEqual(run.call_args.kwargs.get('encoding'), 'utf-8')
        self.assertEqual(run.call_args.kwargs.get('errors'), 'replace')

    def test_tag_commit_requests_only_the_sha(self):
        with mock.patch.object(attach, 'gh', return_value='f7b41161\n') as gh:
            self.assertEqual(attach.tag_commit('stackql/stackql', TAG), 'f7b41161')
        gh.assert_called_once_with('api', f'repos/stackql/stackql/commits/{TAG}', '--jq', '.sha')


class VersionTests(unittest.TestCase):
    def test_accepts_with_and_without_v_prefix(self):
        self.assertEqual(attach.parse_version(VERSION), VERSION)
        self.assertEqual(attach.parse_version(TAG), VERSION)
        self.assertEqual(attach.build_number(VERSION), BUILD_NUMBER)

    def test_rejects_malformed_versions(self):
        for raw in ('9.8', f'{TAG}.1', 'latest', ''):
            with self.assertRaises(attach.ReleaseError):
                attach.parse_version(raw)


class SidecarTests(unittest.TestCase):
    def test_sha256sum_format(self):
        digest = 'ab' * 32
        self.assertEqual(attach.sidecar_line(digest, 'stackql_linux_amd64.zip'),
                         f'{digest}  stackql_linux_amd64.zip\n')


class PlanTests(unittest.TestCase):
    def test_absent_asset_is_uploaded(self):
        self.assertEqual(attach.plan_asset('ab' * 32, None), 'upload')

    def test_identical_attached_asset_is_skipped(self):
        self.assertEqual(attach.plan_asset('ab' * 32, 'sha256:' + 'ab' * 32), 'skip')

    def test_attached_asset_with_different_bytes_fails(self):
        with self.assertRaises(attach.ReleaseError):
            attach.plan_asset('ab' * 32, 'sha256:' + 'cd' * 32)

    def test_attached_asset_without_digest_fails(self):
        with self.assertRaises(attach.ReleaseError):
            attach.plan_asset('ab' * 32, '')


class AttachTests(unittest.TestCase):
    def test_windows_artifacts_are_not_downloaded(self):
        # The Windows installer build downloads the Windows artifacts itself.
        sha = 'f7b41161' * 5
        run = {'databaseId': 1, 'number': BUILD_NUMBER, 'headSha': sha, 'headBranch': 'main', 'conclusion': 'success'}
        linux = attach.BINARY_ARTIFACTS + attach.DEB_ARTIFACTS
        artifacts = {name: {'name': name} for name in linux + ['stackql_windows_amd64', 'stackql_windows_arm64']}
        with tempfile.TemporaryDirectory() as workdir, \
                mock.patch.object(attach, 'release_assets', return_value={}), \
                mock.patch.object(attach, 'find_run', return_value=run), \
                mock.patch.object(attach, 'tag_commit', return_value=sha), \
                mock.patch.object(attach, 'run_artifacts', return_value=artifacts), \
                mock.patch.object(attach, 'download_artifact') as download, \
                mock.patch.object(attach, 'sha256_file', return_value='ab' * 32), \
                contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(attach.main([VERSION, '--dry-run', '--workdir', workdir]), 0)
        self.assertEqual([call.args[1]['name'] for call in download.call_args_list], linux)


if __name__ == '__main__':
    unittest.main()
