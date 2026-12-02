"""Drive the StackQL AUTH LOGIN and query entry points against local AWS mocks."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import threading
from types import SimpleNamespace

from robot.api import SkipExecution
from werkzeug.serving import WSGIRequestHandler, make_server

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "python/stackql_test_tooling/flask"))
from identity_center import create_app


class IdentityCenterRequestHandler(WSGIRequestHandler):
    def make_environ(self):
        environ = super().make_environ()
        # Werkzeug drops headers with underscores. The AWS portal protocol uses one.
        environ["identity_center.bearer"] = self.headers.get("x-amz-sso_bearer_token")
        return environ


class IdentityCenterLibrary:
    def prepare_identity_center(self, binary, execution_platform):
        if execution_platform != "native":
            raise SkipExecution("Identity Center suite uses native loopback endpoints")
        self.root = Path(tempfile.mkdtemp(prefix="stackql-identity-center-"))
        self.state = SimpleNamespace(calls=[], issued={}, mode="")
        self.server = make_server("127.0.0.1", 0, create_app(self.state), request_handler=IdentityCenterRequestHandler)
        self.worker = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.worker.start()
        self.endpoint = f"http://127.0.0.1:{self.server.server_port}"
        self.binary = str(Path(shutil.which(binary) or binary).resolve())
        registry = self.root / "registry"
        version = registry / "src/awsfixture/v00.00.00000"
        (version / "services").mkdir(parents=True)
        provider = {
            "name": "awsfixture", "id": "awsfixture", "version": "v00.00.00000",
            "config": {"auth": {"type": "aws_signing_v4"}},
            "providerServices": {"ec2": {
                "id": "ec2:v00.00.00000", "name": "ec2", "preferred": True,
                "service": {"$ref": "awsfixture/v00.00.00000/services/ec2.yaml"},
            }},
        }
        operation = {"operationId": "DescribeInstances", "responses": {"200": {"content": {
            "application/json": {"schema": {"type": "array", "items": {
                "type": "object", "properties": {"id": {"type": "string"}},
            }}},
        }}}}
        resource = {
            "id": "awsfixture.ec2.instances", "name": "instances",
            "methods": {"list": {"operation": {"$ref": "#/paths/~1instances/get"},
                                 "response": {"mediaType": "application/json", "openAPIDocKey": "200"}}},
            "sqlVerbs": {"select": [{"$ref": "#/components/x-stackQL-resources/instances/methods/list"}]},
        }
        doc = {
            "openapi": "3.0.0", "info": {"title": "EC2 fixture", "version": "1", "x-serviceName": "ec2"},
            "servers": [{"url": "https://ec2.{region}.example", "variables": {"region": {"default": "us-west-2"}}}],
            "paths": {"/instances": {"get": operation}},
            "components": {"x-stackQL-resources": {"instances": resource}},
        }
        (version / "provider.yaml").write_text(json.dumps(provider))
        (version / "services/ec2.yaml").write_text(json.dumps(doc))
        config = self.root / "aws-config"
        config.write_text("""[profile viewer]
sso_session = staff
sso_account_id = 123456789012
sso_role_name = Viewer
[profile operator]
sso_session = staff
sso_account_id = 210987654321
sso_role_name = Operator
[sso-session staff]
sso_region = us-east-1
sso_start_url = https://example.awsapps.com/start
""")
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("AWS_")}
        self.env.update(AWS_CONFIG_FILE=str(config), AWS_PROFILE="viewer",
                        AWS_SHARED_CREDENTIALS_FILE=str(self.root / "no-credentials"),
                        PATH=str(self.root))
        self.auth = {"type": "aws_identity_center", "aws_identity_center": {
            "oidc_endpoint": self.endpoint, "portal_endpoint": self.endpoint,
        }}
        self.flags = [
            "--approot", str(self.root / "app"),
            "--registry", json.dumps({"localDocRoot": str(registry), "verifyConfig": {"nopVerify": True}}),
            "--preview", json.dumps({"unstable": True, "endpoint": self.endpoint}),
            "--output", "json", "--sqlBackend", json.dumps({"dsn": str(self.root / "session.db")}),
        ]

    def identity_center_mode(self, mode):
        self.state.mode = mode

    def identity_center_sql(self, sql, error="", profile="", query=True):
        auth = dict(self.auth)
        if profile:
            auth["aws_profile"] = profile
        result = subprocess.run(
            [self.binary, "exec", sql, *self.flags, "--auth", json.dumps({"awsfixture": auth})],
            env=self.env, capture_output=True, text=True, timeout=30,
        )
        output = result.stderr + result.stdout
        for marker in ("FIXTURE_CLIENT_SECRET", "FIXTURE_DEVICE", "FIXTURE_ACCESS", "FIXTURE_REFRESH", "FIXTURE_SECRET", "FIXTURE_SESSION"):
            assert marker not in output, "a credential leaked to StackQL output"
        if error:
            assert error in output, output
        else:
            assert result.returncode == 0 and (not query or "i-fixture" in result.stdout), output
            assert not any("error" in line.lower() for line in result.stderr.splitlines()), output
        return output

    def identity_center_calls(self, *expected):
        calls = [":".join(call) if isinstance(call, tuple) else call for call in self.state.calls]
        assert calls == list(expected), calls

    def identity_center_portal_denied(self):
        assert self.state.calls[:3] == ["register", "authorize", "poll"], self.state.calls
        portal_calls = self.state.calls[3:]
        assert portal_calls, "no portal request"
        assert set(portal_calls) == {("portal", "123456789012", "Viewer", "FIXTURE_ACCESS")}, portal_calls

    def identity_center_cache_is_private(self):
        if os.name != "nt":
            cache = self.root / "app" / "aws-sso"
            assert cache.stat().st_mode & 0o777 == 0o700
            files = list(cache.glob("*.json"))
            assert len(files) == 1 and files[0].stat().st_mode & 0o777 == 0o600
            data = files[0].read_text()
            assert "FIXTURE_SECRET" not in data and "FIXTURE_SESSION" not in data

    def enable_mock_default_browser(self):
        launcher = {"darwin": "open", "linux": "xdg-open"}.get(sys.platform)
        if launcher is None:
            raise SkipExecution("Mock browser launcher requires macOS or Linux")
        self.browser_log = self.root / "browser-url"
        command = self.root / launcher
        command.write_text('#!/bin/sh\nprintf "%s\\n" "$1" > "$STACKQL_TEST_BROWSER_LOG"\n')
        command.chmod(0o700)
        self.env["STACKQL_TEST_BROWSER_LOG"] = str(self.browser_log)
        self.auth["open_browser"] = True

    def default_browser_received_verification_url(self):
        assert self.browser_log.read_text().strip() == "https://example.awsapps.com/verify"

    def stop_identity_center(self):
        if hasattr(self, "server"):
            self.server.shutdown()
            self.worker.join(5)
            shutil.rmtree(self.root)
