"""Exercise the StackQL OAuth host against a disposable Keycloak realm."""
from html.parser import HTMLParser
from http.client import HTTPException
from http.cookiejar import CookieJar, DefaultCookiePolicy
import json
import re
import socket
import subprocess
import time
from urllib.error import HTTPError, URLError
from urllib.parse import parse_qsl, urlencode, urljoin, urlsplit, urlunsplit
from urllib.request import HTTPCookieProcessor, build_opener, urlopen

from FederationLibrary import FederationLibrary


class LoginForm(HTMLParser):
    action = None

    def handle_starttag(self, tag, attrs):
        if tag == "form" and dict(attrs).get("id") == "kc-form-login":
            self.action = dict(attrs).get("action")


class KeycloakOAuthLibrary(FederationLibrary):
    def start_keycloak_oauth(self, binary):
        self.container = None
        self.prepare_session_provider(binary)
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            self.redirect = f"http://127.0.0.1:{sock.getsockname()[1]}/callback"
        realm = {
            "realm": "stackql-test", "enabled": True, "accessTokenLifespan": 12,
            "clients": [{
                "clientId": "stackql", "enabled": True, "protocol": "openid-connect",
                "publicClient": True, "standardFlowEnabled": True, "directAccessGrantsEnabled": False,
                "redirectUris": [self.redirect], "attributes": {"pkce.code.challenge.method": "S256"},
            }, {
                "clientId": "stackql-workload", "enabled": True, "protocol": "openid-connect",
                "secret": "fixture-secret", "publicClient": False, "standardFlowEnabled": False,
                "serviceAccountsEnabled": True,
                "protocolMappers": [{
                    "name": "workload audience", "protocol": "openid-connect",
                    "protocolMapper": "oidc-audience-mapper",
                    "config": {"included.client.audience": "stackql-workload", "access.token.claim": "true"},
                }],
            }],
            "users": [{
                "username": "stackql-test", "enabled": True, "firstName": "StackQL",
                "lastName": "Test", "email": "stackql-test@example.invalid",
                "credentials": [{"type": "password", "value": "test-password", "temporary": False}],
            }],
        }
        fixture = self.root / "stackql-test-realm.json"
        fixture.write_text(json.dumps(realm))
        self.container = subprocess.check_output([
            "docker", "run", "--detach", "--publish", "127.0.0.1::8080",
            "--mount", f"type=bind,src={fixture},dst=/opt/keycloak/data/import/stackql-test-realm.json,readonly",
            "quay.io/keycloak/keycloak:26.8.2", "start-dev", "--import-realm",
        ], text=True, timeout=180).strip()
        address = subprocess.check_output(["docker", "port", self.container, "8080/tcp"], text=True).strip()
        issuer = f"http://{address}/realms/stackql-test"
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            try:
                with urlopen(issuer + "/.well-known/openid-configuration", timeout=2) as response:
                    metadata = json.load(response)
                if metadata["issuer"] == issuer:
                    break
            except (URLError, OSError, HTTPException):
                pass
            time.sleep(1)
        else:
            logs = subprocess.run(["docker", "logs", self.container], capture_output=True, text=True, timeout=15)
            raise AssertionError("Keycloak realm did not become ready\n" + logs.stdout + logs.stderr)
        self.token_endpoint = metadata["token_endpoint"]
        self.auth = {"widgets": {
            "type": "interactive", "authorization_url_env_var": "STACKQL_TEST_AUTHORIZE",
            "token_url": metadata["token_endpoint"], "client_id_env_var": "STACKQL_TEST_CLIENT",
            "scopes": ["openid"], "redirect_uri": self.redirect,
        }}
        self.env.update(STACKQL_TEST_AUTHORIZE=metadata["authorization_endpoint"], STACKQL_TEST_CLIENT="stackql")
        doc_path = self.root / "registry/src/widgets/v00.00.00000/services/things.yaml"
        doc = json.loads(doc_path.read_text())
        doc["servers"] = [{"url": metadata["userinfo_endpoint"].removesuffix("/userinfo")}]
        operation = doc["paths"].pop("/widgets")
        doc["paths"]["/userinfo"] = operation
        operation["get"]["parameters"] = []
        operation["get"]["responses"]["200"]["content"]["application/json"]["schema"] = {
            "type": "object", "properties": {"preferred_username": {"type": "string"}},
        }
        resource = doc["components"]["x-stackQL-resources"]["widgets"]
        resource["methods"]["list"]["operation"]["$ref"] = "#/paths/~1userinfo/get"
        doc_path.write_text(json.dumps(doc))
        self.flags[self.flags.index("--preview") + 1] = json.dumps({"unstable": True})

    def run_oauth_sql(self, sql, corrupt_state=False):
        error_path = self.root / "oauth-stderr"
        with error_path.open("w") as stderr:
            with subprocess.Popen(self.prefix + ["exec", sql] + self.flags + ["--auth", json.dumps(self.auth)],
                                  stdout=subprocess.PIPE, stderr=stderr, text=True, env=self.env) as process:
                try:
                    deadline = time.monotonic() + 25
                    while time.monotonic() < deadline:
                        lines = error_path.read_text().splitlines()
                        address = next((line.removeprefix("Open this URL to sign in: ") for line in lines
                                        if line.startswith("Open this URL to sign in: ")), "")
                        if address:
                            break
                        if process.poll() is not None:
                            raise AssertionError("\n".join(lines))
                        time.sleep(0.1)
                    else:
                        raise AssertionError("StackQL did not announce a login URL")
                    if corrupt_state:
                        parts = urlsplit(address)
                        address = urlunsplit(parts._replace(query=urlencode([
                            (key, "wrong-state" if key == "state" else value)
                            for key, value in parse_qsl(parts.query)
                        ])))
                    # Keycloak uses secure session cookies even on the loopback dev server.
                    jar = CookieJar(policy=DefaultCookiePolicy(secure_protocols=("http", "https")))
                    browser = build_opener(HTTPCookieProcessor(jar))
                    with browser.open(address, timeout=10) as response:
                        form = LoginForm()
                        form.feed(response.read().decode())
                        assert form.action, "Keycloak did not return its login form"
                        target = urljoin(response.url, form.action)
                        assert urlsplit(target).netloc == urlsplit(address).netloc, "unexpected login destination"
                    with browser.open(target, urlencode({"username": "stackql-test", "password": "test-password"}).encode(),
                                      timeout=10) as response:
                        assert response.url.startswith(self.redirect + "?"), "browser did not reach StackQL"
                        response.read()
                    stdout, _ = process.communicate(timeout=30)
                except HTTPError as error:
                    body = error.read().decode(errors="replace")
                    message = re.search(r'id="input-error"[^>]*>\s*([^<]+)|class="instruction"[^>]*>\s*([^<]+)|<title>([^<]+)', body)
                    detail = next((group.strip() for group in message.groups() if group), "") if message else ""
                    raise AssertionError(f"OAuth browser HTTP {error.code} at {urlsplit(error.url).path}: {detail}") from None
                finally:
                    if process.poll() is None:
                        process.kill()
                        process.wait()
                return process.returncode, stdout, error_path.read_text()

    def login_and_query(self):
        code, output, errors = self.run_oauth_sql(
            "AUTH LOGIN widgets INTERACTIVE; SELECT preferred_username FROM widgets.things.widgets;")
        assert code == 0 and output.count("stackql-test") == 1, (code, output, errors)

    def query_after_access_token_expires(self):
        code, output, errors = self.run_oauth_sql(
            "AUTH LOGIN widgets INTERACTIVE; SELECT preferred_username FROM widgets.things.widgets; "
            "SLEEP 13000; SELECT preferred_username FROM widgets.things.widgets;")
        assert code == 0 and output.count("stackql-test") == 2, (code, output, errors)

    def reject_wrong_callback_state(self):
        _, output, errors = self.run_oauth_sql(
            "AUTH LOGIN widgets INTERACTIVE; SELECT preferred_username FROM widgets.things.widgets;", corrupt_state=True)
        assert "invalid or consumed OAuth login state" in errors and "stackql-test" not in output, (output, errors)

    def check_keycloak_federation(self, reject):
        self.check_federation("keycloak", "gcp", reject, token_endpoint=self.token_endpoint)

    def stop_keycloak_oauth(self):
        try:
            if self.container:
                subprocess.run(["docker", "rm", "-f", self.container], capture_output=True, check=True, timeout=30)
        finally:
            self.stop_session_provider()
