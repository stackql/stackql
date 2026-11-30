"""StackQL CLI federation checks with local identity and cloud endpoints."""
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import subprocess
import threading
from datetime import datetime, timedelta, timezone
from urllib.parse import parse_qs, urlencode, urlsplit
from urllib.request import Request, urlopen
from base64 import b64encode

from ProviderSessionLibrary import ProviderSessionLibrary


class FederationLibrary(ProviderSessionLibrary):
    def prepare_session_provider(self, binary, execution_platform="native", backend="{}"):
        super().prepare_session_provider(binary, execution_platform, backend)
        version = self.root / "registry/src/widgets/v00.00.00000"
        self.federation_provider_path = version / "provider.yaml"
        self.federation_document_path = version / "services/things.yaml"
        self.federation_document = self.federation_document_path.read_text()

    @contextmanager
    def federation_endpoint(self, target, reject, check_assertion):
        calls, failures = [], []

        class Cloud(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def reply(self, value, content_type="application/json", status=200):
                body = (value if isinstance(value, str) else json.dumps(value)).encode()
                self.send_response(status)
                self.send_header("Content-Type", content_type)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def do_GET(self):
                path = urlsplit(self.path)
                if path.path == "/oidc":
                    calls.append("runner")
                    if (self.headers.get("Authorization") != "Bearer runner-credential"
                            or parse_qs(path.query).get("audience") != ["fixture-audience"]):
                        failures.append("incorrect GitHub runner request")
                    self.reply({"value": "fixture-assertion"})
                    return
                calls.append("api")
                bearer = self.headers.get("Authorization", "")
                if target == "aws":
                    valid = ("Credential=TEMPKEY/" in bearer
                             and self.headers.get("X-Amz-Security-Token") == "sts-session")
                else:
                    valid = bearer == "Bearer cloud-access-token"
                if not valid:
                    failures.append("incorrect credentials on the dependent request")
                    self.reply({}, status=401)
                    return
                self.reply([{"id": "federated-row"}])

            def do_POST(self):
                calls.append("exchange")
                fields = parse_qs(self.rfile.read(int(self.headers.get("Content-Length", "0"))).decode())
                expected, assertion_field = {
                    "aws": ({"Action": "AssumeRoleWithWebIdentity",
                             "RoleArn": "arn:aws:iam::123456789012:role/stackql-fixture"}, "WebIdentityToken"),
                    "gcp": ({"grant_type": "urn:ietf:params:oauth:grant-type:token-exchange",
                             "audience": "//iam.googleapis.com/fixture-provider"}, "subject_token"),
                    "entra": ({"grant_type": "client_credentials", "client_id": "entra-client",
                               "scope": "https://management.azure.com/.default"}, "client_assertion"),
                }[target]
                if any(fields.get(key) != [value] for key, value in expected.items()):
                    failures.append("incorrect cloud token exchange parameters")
                if self.headers.get("Authorization"):
                    failures.append("unexpected authorization header on cloud token exchange")
                assertion = fields.get(assertion_field, [""])[0]
                if not check_assertion(assertion):
                    failures.append("incorrect assertion on cloud token exchange")
                if reject or failures:
                    if target == "aws":
                        self.reply("<ErrorResponse><Error><Code>InvalidIdentityToken</Code></Error></ErrorResponse>",
                                   "application/xml", 403)
                    else:
                        self.reply({"error": "invalid_grant"}, status=403)
                    return
                if target == "aws":
                    expiry = (datetime.now(timezone.utc) + timedelta(hours=1)).isoformat()
                    self.reply(
                        "<AssumeRoleWithWebIdentityResponse><AssumeRoleWithWebIdentityResult><Credentials>"
                        "<AccessKeyId>TEMPKEY</AccessKeyId><SecretAccessKey>TEMPSECRET</SecretAccessKey>"
                        f"<SessionToken>sts-session</SessionToken><Expiration>{expiry}</Expiration>"
                        "</Credentials></AssumeRoleWithWebIdentityResult></AssumeRoleWithWebIdentityResponse>",
                        "application/xml",
                    )
                else:
                    self.reply({"access_token": "cloud-access-token", "expires_in": 3600})

        server = ThreadingHTTPServer(("127.0.0.1", 0), Cloud)
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            yield f"http://127.0.0.1:{server.server_port}", calls, failures
        finally:
            server.shutdown()
            server.server_close()
            worker.join(timeout=5)

    def check_mocked_federation(self, source, target, reject=False, missing=False):
        self.check_federation(source, target, reject, missing=missing)

    def check_federation(self, source, target, reject, token_endpoint=None, missing=False):
        env = dict(self.env)
        settings = {"source": source, "target": target}
        check_assertion = lambda token: token == "fixture-assertion"
        if source == "github":
            settings["audience"] = "fixture-audience"
            env.pop("ACTIONS_ID_TOKEN_REQUEST_TOKEN", None)
            if not missing:
                env["ACTIONS_ID_TOKEN_REQUEST_TOKEN"] = "runner-credential"
        elif source == "gitlab":
            settings["token_env_var"] = "GITLAB_FEDERATION_TOKEN"
            env["GITLAB_FEDERATION_TOKEN"] = "fixture-assertion"
        elif source == "kubernetes":
            path = self.root / "kubernetes.jwt"
            path.unlink(missing_ok=True)
            if not missing:
                path.write_text("fixture-assertion\n")
            settings["token_file"] = str(path)
        elif source == "bitbucket":
            env["BITBUCKET_STEP_OIDC_TOKEN"] = "fixture-assertion"
        elif source == "keycloak":
            settings.update(issuer_token_url=token_endpoint, issuer_client_id_env_var="KEYCLOAK_CLIENT_ID",
                            issuer_client_secret_env_var="KEYCLOAK_CLIENT_SECRET")
            env.update(KEYCLOAK_CLIENT_ID="stackql-workload", KEYCLOAK_CLIENT_SECRET="fixture-secret")
            check_assertion = lambda token: self.keycloak_issued_assertion(token_endpoint, token)
        else:
            raise ValueError(f"unexpected source {source}")
        if target == "aws":
            settings.update(role_arn_env_var="STACKQL_FIXTURE_ROLE", region="us-east-1")
            env["STACKQL_FIXTURE_ROLE"] = "arn:aws:iam::123456789012:role/stackql-fixture"
        elif target == "gcp":
            settings["google_audience"] = "//iam.googleapis.com/fixture-provider"

        provider_path, doc_path = self.federation_provider_path, self.federation_document_path
        original_provider, original_doc = provider_path.read_text(), doc_path.read_text()
        try:
            with self.federation_endpoint(target, reject, check_assertion) as (endpoint, calls, failures):
                provider = json.loads(original_provider)
                provider["config"]["auth"] = {"type": "aws_signing_v4" if target == "aws" else "bearer"}
                provider_path.write_text(json.dumps(provider))
                doc = json.loads(self.federation_document)
                doc["servers"] = [{"url": endpoint}]
                doc_path.write_text(json.dumps(doc))
                settings["exchange_url"] = endpoint + "/exchange"
                env["ACTIONS_ID_TOKEN_REQUEST_URL"] = endpoint + "/oidc?runner=1"
                auth = {"widgets": {"federation": settings, "client_id": "entra-client"},
                        "unused": {"federation": {"source": "must-not-run", "target": target}}}
                flags = list(self.flags)
                flags[flags.index("--preview") + 1] = json.dumps({"unstable": True})
                result = subprocess.run(
                    self.prefix + ["exec", "SELECT id FROM widgets.things.widgets WHERE region = 'us-east-1';"]
                    + flags + ["--auth", json.dumps(auth)],
                    text=True, capture_output=True, env=env, timeout=30,
                )
                assert not failures, failures
                if missing:
                    expected_error = {"github": "OIDC request credential is missing",
                                      "kubernetes": "cannot open workload assertion file"}[source]
                    assert expected_error in result.stderr and not calls, (calls, result.stderr)
                    assert "federated-row" not in result.stdout
                    return
                assert "exchange" in calls, (calls, result.stderr)
                assert ("runner" in calls) == (source == "github"), calls
                assert "fixture-assertion" not in result.stdout + result.stderr
                if reject:
                    assert "403" in result.stderr and "api" not in calls, (calls, result.stderr)
                    assert "federated-row" not in result.stdout
                else:
                    assert result.returncode == 0 and "federated-row" in result.stdout, (result.stdout, result.stderr)
                    expected = ["runner", "exchange", "api"] if source == "github" else ["exchange", "api"]
                    assert calls == expected, calls
        finally:
            provider_path.write_text(original_provider)
            doc_path.write_text(original_doc)

    @staticmethod
    def keycloak_issued_assertion(endpoint, token):
        credentials = b64encode(b"stackql-workload:fixture-secret").decode()
        request = Request(endpoint + "/introspect", data=urlencode({"token": token}).encode(),
                          headers={"Authorization": "Basic " + credentials})
        with urlopen(request, timeout=5) as response:
            return json.load(response).get("active") is True
