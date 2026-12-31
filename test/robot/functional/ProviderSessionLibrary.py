"""Session configuration through the CLI and a loopback-only provider."""
import json
import os
import shutil
import shlex
import subprocess
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlparse, urlsplit, urlunsplit, parse_qsl, urlencode


class ProviderSessionLibrary:
    ROBOT_LIBRARY_SCOPE = "SUITE"

    def prepare_session_provider(self, binary, execution_platform="native", backend="{}"):
        self.prefix = [shutil.which(binary) or str(Path(binary).resolve())]
        self.root = Path(tempfile.mkdtemp(prefix="stackql-session-"))
        self.calls = []
        self.page_sizes = []
        self.aws_calls = []
        self.view_calls = []
        self.iac_calls = []
        self.recursive_calls = []
        self.recursive_gate = threading.Barrier(2)
        self.recursive_output_gate = None
        self.iac_widgets = {}
        self.concurrent_gate = None
        self.union_output_gate = None
        self.env = os.environ.copy()
        if os.name != "nt":
            self.prepare_os_secret_mock()
        owner = self

        class API(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                if urlparse(self.path).path == "/recursive-tree":
                    parent = parse_qs(urlparse(self.path).query)["parent"][0]
                    owner.recursive_calls.append(parent)
                    if parent.startswith(("profile-", "chain-")):
                        prefix, pages, index = parent.split("-")
                        rows = [] if index == pages else [{
                            "id": f"{prefix}-{pages}-{int(index) + 1}",
                            **({"payload": "x" * (512 << 10)} if prefix == "profile" else {}),
                        }]
                        self.iac_response(rows)
                        return
                    if parent in ("a", "b"):
                        try:
                            owner.recursive_gate.wait(timeout=5)
                        except threading.BrokenBarrierError:
                            self.send_error(500, "recursive requests did not run concurrently")
                            return
                    if parent in ("a", "b") and owner.recursive_output_gate is not None:
                        if not owner.recursive_output_gate.wait(timeout=8):
                            self.send_error(500, "dependent rows did not reach stdout during recursion")
                            return
                    children = {"root": ["a", "b"], "a": ["c"], "b": ["c"], "c": ["a"]}
                    self.iac_response([{"id": child} for child in children[parent]])
                    return
                if urlparse(self.path).path == "/abilities":
                    self.iac_response({"abilities": ["teams", "sso", "advanced_permissions"]})
                    return
                if urlparse(self.path).path == "/iac-widget":
                    owner.iac_calls.append("read")
                    identity = parse_qs(urlparse(self.path).query).get("id", [""])[0]
                    widget = owner.iac_widgets.get(identity)
                    self.iac_response([widget] if widget else [])
                    return
                token = self.headers.get("Authorization", "")
                if urlparse(self.path).path == "/buckets":
                    import re
                    match = re.search(r"Credential=([^/]+)/", token)
                    key = match.group(1) if match else ""
                    owner.aws_calls.append((key, parse_qs(urlparse(self.path).query).get("region", [""])[0], token))
                    account = {"TEST_RYUK_KEY": "ryuk", "TEST_STACKQL_KEY": "stackql"}.get(key)
                    if account is None or not token.startswith("AWS4-HMAC-SHA256 ") or "Signature=" not in token:
                        self.send_error(403)
                        return
                    import hashlib
                    import hmac
                    scope = re.search(r"Credential=[^/]+/([^, ]+)", token).group(1)
                    signed_headers = re.search(r"SignedHeaders=([^, ]+)", token).group(1)
                    headers = "".join(name + ":" + " ".join(self.headers[name].split()) + "\n" for name in signed_headers.split(";"))
                    url = urlsplit(self.path)
                    payload_hash = self.headers.get("X-Amz-Content-Sha256", hashlib.sha256(b"").hexdigest())
                    canonical = "\n".join(["GET", url.path, url.query, headers, signed_headers, payload_hash])
                    to_sign = "\n".join(["AWS4-HMAC-SHA256", self.headers["X-Amz-Date"], scope, hashlib.sha256(canonical.encode()).hexdigest()])
                    secret = {"ryuk": "dummy-ryuk-secret", "stackql": "dummy-stackql-secret"}[account]
                    signing_key = ("AWS4" + secret).encode()
                    for component in scope.split("/"):
                        signing_key = hmac.new(signing_key, component.encode(), hashlib.sha256).digest()
                    expected = hmac.new(signing_key, to_sign.encode(), hashlib.sha256).hexdigest()
                    if not hmac.compare_digest(expected, token.split("Signature=")[1]):
                        self.send_error(403, "incorrect account signing secret")
                        return
                    payload = json.dumps([{"name": account + "-bucket"}]).encode()
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(payload)))
                    self.end_headers()
                    self.wfile.write(payload)
                    return
                query = parse_qs(urlparse(self.path).query)
                region = query.get("region", [""])[0]
                if owner.concurrent_gate is not None:
                    owner.concurrent_gate.wait(timeout=10)
                if region == "union-slow" and owner.union_output_gate is not None:
                    if not owner.union_output_gate.wait(timeout=8):
                        self.send_error(500, "the other UNION ALL branch did not reach stdout")
                        return
                owner.calls.append((token, region))
                owner.page_sizes.append(query.get("maxResults", [""])[0])
                payload = json.dumps([{"id": region or "account", "active": True, "count": 42}]).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(payload)))
                if region == "paged" and "page" not in query:
                    next_path = urlparse(self.path)._replace(query=urlencode({**query, "page": ["2"]}, doseq=True))
                    self.send_header("Link", f'<{endpoint}{next_path.geturl()}>; rel="next"')
                self.end_headers()
                self.wfile.write(payload)

            def iac_response(self, value):
                payload = json.dumps(value).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def do_POST(self):
                if urlparse(self.path).path == "/iac-widget":
                    owner.iac_calls.append("create")
                    body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0"))))
                    identity = f"iac-widget-{owner.iac_calls.count('create')}"
                    widget = {**body, "id": identity}
                    owner.iac_widgets[identity] = widget
                    self.iac_response(widget)
                    return
                if urlparse(self.path).path != "/resource":
                    self.send_error(404)
                    return
                body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0"))))
                owner.view_calls.append((body, parse_qs(urlparse(self.path).query).get("region", [""])[0]))
                payload = json.dumps({"ResourceDescription": {"Identifier": body.get("Identifier"),
                    "Properties": json.dumps({"BucketName": body.get("Identifier")})}}).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def do_DELETE(self):
                url = urlparse(self.path)
                if url.path != "/iac-widget":
                    self.send_error(404)
                    return
                identity = parse_qs(url.query).get("id", [""])[0]
                if owner.iac_widgets.pop(identity, None) is None:
                    self.send_error(404)
                    return
                owner.iac_calls.append("delete")
                self.iac_response({"id": identity})

        self.server = ThreadingHTTPServer(("0.0.0.0" if execution_platform == "docker" else "127.0.0.1", 0), API)
        self.worker = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.worker.start()
        endpoint = f"http://127.0.0.1:{self.server.server_port}"
        if execution_platform == "docker":
            self.prefix = ["docker", "--log-level", "error", "compose", "--progress", "quiet", "-p", "execrun", "run", "--rm", "--no-deps", "-T",
                           "--env", "ROBOT_IAC_FIXTURE_TOKEN",
                           "--user", f"{os.getuid()}:{os.getgid()}", "--workdir", str(self.root),
                           "-v", str(self.root) + ":" + str(self.root), "--entrypoint", "/bin/sh", "stackqlsrv",
                           "-c", 'PATH="$1:$PATH"; export PATH; shift; exec stackql "$@"',
                           "session-provider", str(self.root / "os-bin")]
            endpoint = endpoint.replace("127.0.0.1", "host.docker.internal")
        provider = {"id": "widgets", "name": "widgets", "version": "v00.00.00000",
                    "providerServices": {"things": {"id": "things:v00.00.00000", "name": "things", "preferred": True,
                                                     "service": {"$ref": "widgets/v00.00.00000/services/things.yaml"}}},
                    "config": {"auth": {"type": "bearer"}}}
        doc = {"openapi": "3.0.0", "info": {"title": "things", "version": "v1"}, "servers": [{"url": endpoint}],
               "paths": {"/widgets": {"get": {"operationId": "list_widgets",
                         "parameters": [{"name": "region", "in": "query", "required": True, "schema": {"type": "string"}},
                                        {"name": "maxResults", "in": "query", "schema": {"type": "integer"}}],
                         "responses": {"200": {"content": {"application/json": {"schema": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "string", "description": "Widget identifier"}, "active": {"type": "boolean"}, "count": {"type": "integer"}}}}}}}}}}},
               "components": {"x-stackQL-resources": {"widgets": {"id": "widgets.things.widgets", "name": "widgets",
                              "config": {"pagination": {"responseToken": {"key": "Link", "location": "header"}}},
                              "methods": {"list": {"operation": {"$ref": "#/paths/~1widgets/get"}, "response": {"mediaType": "application/json", "openAPIDocKey": "200"}}},
                              "sqlVerbs": {"select": [{"$ref": "#/components/x-stackQL-resources/widgets/methods/list"}]}}}}}
        registry = self.root / "registry"
        version = registry / "src/widgets/v00.00.00000"
        (version / "services").mkdir(parents=True)
        (version / "provider.yaml").write_text(json.dumps(provider))
        (version / "services/things.yaml").write_text(json.dumps(doc))
        self.backend = json.loads(backend)
        self.postgres = self.backend.get("dbEngine") == "postgres_tcp"
        if self.postgres:
            import psycopg
            import time
            import uuid
            dsn = self.backend["dsn"]
            if execution_platform == "docker":
                subprocess.run(["docker", "--log-level", "error", "compose", "--progress", "quiet", "-p", "execrun", "up", "-d", "postgres_stackql"], capture_output=True, check=True, timeout=120)
                published = subprocess.check_output(["docker", "--log-level", "error", "compose", "--progress", "quiet", "-p", "execrun", "port", "postgres_stackql", "5432"], text=True).strip().splitlines()[0].rsplit(":", 1)[1]
                url = urlsplit(dsn)
                dsn = urlunsplit((url.scheme, url.netloc.rsplit("@", 1)[0] + "@127.0.0.1:" + published, url.path, url.query, url.fragment))
            for attempt in range(100):
                try:
                    self.database = psycopg.connect(dsn, autocommit=True)
                    break
                except psycopg.OperationalError:
                    if attempt == 99:
                        raise
                    time.sleep(0.1)
            self.database_schema = 'session_test_' + uuid.uuid4().hex
            self.database.execute(psycopg.sql.SQL('CREATE SCHEMA {}').format(psycopg.sql.Identifier(self.database_schema)))
            url = urlsplit(self.backend['dsn'])
            options = dict(parse_qsl(url.query))
            options['options'] = '-csearch_path=' + self.database_schema + ',public'
            self.backend['dsn'] = urlunsplit((url.scheme, url.netloc, url.path, urlencode(options), url.fragment))
        else:
            self.backend = {"dsn": str(self.root / "session.db")}
        self.flags = ["--approot", str(self.root / "app"), "--registry", json.dumps({"localDocRoot": str(registry), "verifyConfig": {"nopVerify": True}}),
                      "--preview", json.dumps({"unstable": True, "endpoint": endpoint}), "--output", "json", "--sqlBackend", json.dumps(self.backend)]

    @staticmethod
    def setting(path, value, scope=""):
        raw = value if isinstance(value, str) else json.dumps(value)
        return f'SET {scope} "$.{path}" = ' + "'" + raw.replace("'", "''") + "';"

    def run_sql(self, sql, expected_calls, extra_flags=(), completion_messages=()):
        before = len(self.calls)
        result = subprocess.run(self.prefix + ["exec", sql] + self.flags + list(extra_flags), text=True, capture_output=True, timeout=30, env=self.env)
        assert result.returncode == 0, result.stderr
        assert all(line in completion_messages for line in result.stderr.splitlines()), result.stderr
        assert self.calls[before:] == expected_calls, (self.calls[before:], result.stdout, result.stderr)
        assert "east-token" not in result.stdout and "west-token" not in result.stdout, "credential leaked"
        return result

    def provider_aliases_survive_session_edits(self):
        sql = ""
        for name in ["east", "west"]:
            sql += self.setting("providers." + name, {"provider": "widgets", "tenancy": name, "auth": {"type": "bearer", "credentials": name + "-token"}, "params": {"region": name}, "tuning": {"max_concurrent": 1}})
        sql += "SHOW SERVICES IN east; SHOW RESOURCES IN east.things; SHOW METHODS IN east.things.widgets; DESCRIBE east.things.widgets; SELECT * FROM east.things.widgets; SELECT id FROM west.things.widgets;"
        sql += self.setting("providers.east.auth.credentials", "changed-token")
        sql += "SELECT id FROM east.things.widgets WHERE region = 'override';"
        self.run_sql(sql, [("Bearer east-token", "east"), ("Bearer west-token", "west"), ("Bearer changed-token", "override")])

    def http_settings_follow_provider_alias_precedence(self):
        sql = self.setting("tuning_by_provider.widgets", {"page_limit": 1})
        sql += self.setting("params_by_provider.widgets", {"maxResults": "6"})
        binding = {"provider": "widgets", "tenancy": "first", "auth": {"type": "bearer", "credentials": "first"},
                   "params": {"region": "paged", "maxResults": "7"}}
        sql += self.setting("providers.first", binding)
        sql += self.setting("providers.second", {**binding, "tenancy": "second", "tuning": {"page_limit": 2},
                                                 "auth": {"type": "bearer", "credentials": "second"},
                                                 "params": {"region": "paged"}})
        sql += "SELECT id FROM first.things.widgets; SELECT id FROM second.things.widgets; "
        sql += "SELECT id FROM first.things.widgets WHERE maxResults = 9;"
        sql += 'UNSET "$.tuning_by_provider.widgets", "$.params_by_provider.widgets";'
        sql += "SELECT id FROM first.things.widgets; SELECT id FROM second.things.widgets;"
        before = len(self.page_sizes)
        self.run_sql(sql, [("Bearer first", "paged"), ("Bearer second", "paged"), ("Bearer second", "paged"),
                           ("Bearer first", "paged"), ("Bearer first", "paged"), ("Bearer first", "paged"),
                           ("Bearer second", "paged"), ("Bearer second", "paged")],
                     ["--http.response.maxResults=5", "--http.response.pageLimit=2"])
        assert self.page_sizes[before:] == ["7", "6", "6", "9", "7", "7", "5", "5"], self.page_sizes[before:]

    def structured_config_and_env_files(self):
        formats = {
            "json": ('{"http.response.maxResults": 7, "configfile": {"ignored": true}}',
                     '{"STACKQL_TEST_FILE_TOKEN": 42}', '{"nested": ["secret"]}'),
            "toml": ('"http.response.maxResults" = 7\n[configfile]\nignored = true',
                     'STACKQL_TEST_FILE_TOKEN = 42', 'nested = ["secret"]'),
            **{suffix: ('http.response.maxResults: 7\nconfigfile: {ignored: true}',
                        'STACKQL_TEST_FILE_TOKEN: 42', 'nested: [secret]')
               for suffix in ("yaml", "yml", "yalm")},
        }
        sql = self.setting("providers.filetest", {"provider": "widgets", "tenancy": "filetest",
                           "auth": {"type": "bearer", "credentialsenvvar": "STACKQL_TEST_FILE_TOKEN"},
                           "params": {"region": "filetest"}})
        sql += "SELECT id FROM filetest.things.widgets;"
        legacy_config = self.root / "config.properties"
        legacy_env = self.root / "creds.env"
        legacy_config.write_text("http.response.maxResults=7\nconfigfile=${configfile}\n")
        legacy_env.write_text('export STACKQL_TEST_FILE_TOKEN="legacy"\n')
        self.run_sql(sql, [("Bearer legacy", "filetest")],
                     ["--configfile", str(legacy_config), "--env.file", str(legacy_env)])
        assert self.page_sizes[-1] == "7"
        for suffix, (config, env, invalid) in formats.items():
            config_path = self.root / f"config.{suffix}"
            env_path = self.root / f"env.{suffix}"
            config_path.write_text(config)
            env_path.write_text(env)
            flags = ["--configfile", str(config_path), "--env.file", str(env_path)]
            self.run_sql(sql, [("Bearer 42", "filetest")], flags)
            assert self.page_sizes[-1] == "7", suffix
            self.run_sql(sql, [("Bearer 42", "filetest")], flags + ["--http.response.maxResults=8"])
            assert self.page_sizes[-1] == "8", suffix
            for path in (config_path, env_path):
                before = len(self.calls)
                original = path.read_text()
                path.write_text(invalid)
                result = subprocess.run(self.prefix + ["exec", sql] + self.flags + flags,
                                        text=True, capture_output=True, timeout=30, env=self.env)
                path.write_text(original)
                assert result.returncode != 0 and "expected a scalar value" in result.stderr, result.stderr
                assert len(self.calls) == before, suffix

    def aws_aliases_union_buckets_with_independent_signing_credentials(self):
        registry = self.root / "registry/src"
        provider = json.loads((registry / "widgets/v00.00.00000/provider.yaml").read_text())
        doc = json.loads((registry / "widgets/v00.00.00000/services/things.yaml").read_text())
        provider = json.loads(json.dumps(provider).replace("widgets", "aws").replace("things", "s3"))
        provider["config"]["auth"] = {"type": "aws_signing_v4"}
        doc = json.loads(json.dumps(doc).replace("widgets.things.widgets", "aws.s3.buckets").replace("widgets", "buckets"))
        doc["paths"]["/buckets"]["get"]["responses"]["200"]["content"]["application/json"]["schema"]["items"]["properties"] = {"name": {"type": "string"}}
        version = registry / "aws/v00.00.00000"
        (version / "services").mkdir(parents=True)
        (version / "provider.yaml").write_text(json.dumps(provider))
        (version / "services/s3.yaml").write_text(json.dumps(doc))
        env_names = ["TEST_RYUK_ACCESS_KEY", "TEST_RYUK_SECRET_KEY", "TEST_STACKQL_ACCESS_KEY", "TEST_STACKQL_SECRET_KEY"]
        values = ["TEST_RYUK_KEY", "dummy-ryuk-secret", "TEST_STACKQL_KEY", "dummy-stackql-secret"]
        previous = {name: self.env.get(name) for name in env_names}
        self.env.update(zip(env_names, values))
        prefix = self.prefix
        if prefix[0] == "docker":
            self.prefix = list(prefix)
            position = self.prefix.index("--entrypoint")
            self.prefix[position:position] = [part for name, value in zip(env_names, values) for part in ("-e", name + "=" + value)]
        before = len(self.aws_calls)
        try:
            sql = ""
            for account, tuning in [("ryuk", {"max_concurrent": 2}), ("stackql", {"max_concurrent": 4, "max_per_host": 4})]:
                env_prefix = "TEST_" + account.upper()
                sql += self.setting("providers.aws_" + account, {
                    "provider": "aws", "tenancy": account + "-account",
                    "auth": {"type": "aws_signing_v4", "access_key_id_env_var": env_prefix + "_ACCESS_KEY", "secret_access_key_env_var": env_prefix + "_SECRET_KEY"},
                    "params": {"region": "ap-southeast-2"}, "tuning": tuning})
            sql += "SELECT name, 'ryuk' AS tenant FROM aws_ryuk.s3.buckets UNION ALL SELECT name, 'stackql' AS tenant FROM aws_stackql.s3.buckets;"
            result = self.run_sql(sql, [])
            assert sorted(json.loads(result.stdout), key=lambda row: row["tenant"]) == [
                {"name": "ryuk-bucket", "tenant": "ryuk"}, {"name": "stackql-bucket", "tenant": "stackql"}], result.stdout
            calls = self.aws_calls[before:]
            assert sorted((key, region) for key, region, _ in calls) == [
                ("TEST_RYUK_KEY", "ap-southeast-2"), ("TEST_STACKQL_KEY", "ap-southeast-2")], calls
            assert calls[0][2].split("Signature=")[1] != calls[1][2].split("Signature=")[1], calls
            assert all(value not in result.stdout + result.stderr for value in values), "credential leaked"
        finally:
            self.prefix = prefix
            for name, value in previous.items():
                if value is None:
                    self.env.pop(name, None)
                else:
                    self.env[name] = value

    def secret_credentials_rotate_and_reset(self):
        sql = self.setting("secret_store", {"backend": "os", "namespace": "stackql-test-" + self.root.name})
        sql += self.setting("secrets.account", json.dumps({"type": "bearer", "credentials": "first-token"}))
        sql += self.setting("providers.secure", {"provider": "widgets", "tenancy": "secure-account", "auth_secret": "account", "params": {"region": "secure"}})
        sql += "SELECT id FROM secure.things.widgets;"
        sql += self.setting("secrets.account", json.dumps({"type": "bearer", "credentials": "rotated-token"}))
        sql += "SELECT id FROM secure.things.widgets; UNSET \"$.providers.secure\"; UNSET \"$.secrets.account\";"
        self.run_sql(sql, [("Bearer first-token", "secure"), ("Bearer rotated-token", "secure")], ["--allow-persistent-secrets"])
        missing = self.setting("secret_store", {"backend": "os", "namespace": "stackql-test-" + self.root.name})
        missing += self.setting("providers.secure", {"provider": "widgets", "tenancy": "secure", "auth_secret": "account", "params": {"region": "secure"}})
        missing += "SELECT id FROM secure.things.widgets;"
        before = len(self.calls)
        result = subprocess.run(self.prefix + ["exec", missing, "--allow-persistent-secrets"] + self.flags,
                                text=True, capture_output=True, timeout=30, env=self.env)
        assert "secret" in result.stderr.lower() and len(self.calls) == before, (result.stdout, result.stderr, self.calls[before:])

    def auth_dto_changes_and_unsets(self):
        sql = self.setting("auth.widgets", {"type": "api_key", "credentialsenvvar": "STACKQL_UNUSED_CREDENTIAL"})
        sql += 'UNSET "$.auth.widgets.credentialsenvvar";'
        sql += self.setting("auth.widgets", {"type": "null_auth"})
        sql += "SELECT id FROM widgets.things.widgets WHERE region = 'plain';"
        self.run_sql(sql, [("", "plain")])

    def unset_alias_auth_fails_before_request(self):
        sql = self.setting("providers.disabled", {"provider": "widgets", "tenancy": "disabled-account", "auth": {"type": "bearer", "credentials": "explicit-token"}, "params": {"region": "disabled"}})
        sql += 'UNSET "$.providers.disabled.auth"; SELECT id FROM disabled.things.widgets;'
        before = len(self.calls)
        result = subprocess.run(self.prefix + ["exec", sql] + self.flags, text=True, capture_output=True, timeout=30, env=self.env)
        assert "requires resolved explicit credentials" in result.stderr, result.stderr
        assert len(self.calls) == before, "missing auth reached the provider"

    def stop_session_provider(self):
        if hasattr(self, 'database'):
            if hasattr(self, 'database_schema'):
                import psycopg
                self.database.execute(psycopg.sql.SQL('DROP SCHEMA {} CASCADE').format(psycopg.sql.Identifier(self.database_schema)))
            self.database.close()
        if hasattr(self, "server"):
            self.server.shutdown()
            self.server.server_close()
            self.worker.join(timeout=5)
        if hasattr(self, "root"):
            shutil.rmtree(self.root)

    def explicit_session_scope(self):
        binding = {"provider":"widgets", "tenancy":"scoped", "auth":{"type":"bearer","credentials":"scoped-token"}, "params":{"region":"scoped"}}
        sql = self.setting("providers.scoped", binding, "SESSION")
        sql += "SELECT id FROM scoped.things.widgets; UNSET SESSION \"$.providers.scoped\", \"$.auth.widgets.password\";"
        self.run_sql(sql, [("Bearer scoped-token", "scoped")])

    def unsupported_configuration_scope(self):
        for statement in ['SET GLOBAL "auth.widgets.password" = \'value\';', 'UNSET GLOBAL "auth.widgets.password";']:
            before = len(self.calls)
            result = subprocess.run(self.prefix + ["exec", statement] + self.flags, text=True, capture_output=True, timeout=30, env=self.env)
            assert result.returncode != 0 and "not supported" in result.stderr, result.stderr
            assert len(self.calls) == before, "unsupported scope reached provider"

    def hostile_provider_archives_are_contained(self):
        import io
        import tarfile
        base = Path(tempfile.mkdtemp(prefix="stackql-archive-", dir=self.root))
        doc_root = base / "registry"
        provider_dir = doc_root / "src/evil"
        (provider_dir / "v1.0.0").mkdir(parents=True)
        (provider_dir / "v1.0.0/provider.yaml").write_text("working")

        def archive(*members):
            buf = io.BytesIO()
            with tarfile.open(fileobj=buf, mode="w:gz") as tar:
                for name, body, link in members:
                    info = tarfile.TarInfo(name)
                    if link:
                        info.type, info.linkname = tarfile.SYMTYPE, link
                        tar.addfile(info)
                    else:
                        info.size = len(body)
                        tar.addfile(info, io.BytesIO(body))
            return buf.getvalue()

        served = {}

        def current():
            target = provider_dir / "v1.0.0/provider.yaml"
            return target.read_text() if target.exists() else None

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                body = served.get(self.path)
                self.send_response(200 if body else 404)
                self.end_headers()
                if body:
                    self.wfile.write(body)

        in_docker = self.prefix[0] == "docker"
        server = ThreadingHTTPServer(("0.0.0.0" if in_docker else "127.0.0.1", 0), Handler)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        host = "host.docker.internal" if in_docker else "127.0.0.1"
        registry = json.dumps({"url": f"http://{host}:{server.server_port}", "localDocRoot": str(doc_root), "verifyConfig": {"nopVerify": True}})
        flags = ["--approot", str(base / "app"), "--registry", registry]
        hostile = {
            "traversal": archive(("v1.0.0/provider.yaml", b"hostile", None), ("v1.0.0/../../../escape", b"x", None)),
            "symlink": archive(("v1.0.0/provider.yaml", b"hostile", None), ("v1.0.0/link", b"", str(base))),
            "other version": archive(("v1.0.0/provider.yaml", b"hostile", None), ("v9.9.9/provider.yaml", b"x", None)),
        }
        try:
            for label, payload in hostile.items():
                served["/dist/evil/v1.0.0.tgz"] = payload
                result = subprocess.run(self.prefix + ["exec", "registry pull evil v1.0.0;"] + flags, text=True, capture_output=True, timeout=30, env=self.env)
                assert "provider archive" in result.stderr, (label, result.stdout, result.stderr)
                assert current() == "working", (label, "working version disturbed", result.stderr)
                assert sorted(p.name for p in provider_dir.iterdir()) == ["v1.0.0"], (label, "staging residue", list(provider_dir.iterdir()))
                assert sorted(p.name for p in base.iterdir() if p.name != "app") == ["registry"], (label, "archive escaped", list(base.iterdir()))
            served["/dist/evil/v1.0.0.tgz"] = archive(("v1.0.0/provider.yaml", b"replacement", None))
            result = subprocess.run(self.prefix + ["exec", "registry pull evil v1.0.0;"] + flags, text=True, capture_output=True, timeout=30, env=self.env)
            assert current() == "replacement", (result.stdout, result.stderr)
            assert sorted(p.name for p in provider_dir.iterdir()) == ["v1.0.0"], list(provider_dir.iterdir())
        finally:
            server.shutdown()
            shutil.rmtree(base, ignore_errors=True)

    def dollar_targets_configure_runtime_and_plain_targets_store_variables(self):
        binding = json.dumps({"provider": "widgets", "tenancy": "plain", "auth": {"type": "bearer", "credentials": "plain-token"}, "params": {"region": "plain"}})
        sql = 'SET "providers.plain" = ' + "'" + binding + "';"
        sql += 'SELECT "$providers.plain" AS saved;'
        result = self.run_sql(sql, [])
        assert json.loads(result.stdout)[0]["saved"] == binding, result.stdout
        sql += 'SET "$.providers.plain" = "$providers.plain"; SELECT id FROM plain.things.widgets;'
        sql += 'UNSET "providers.plain"; SELECT id FROM plain.things.widgets;'
        sql += 'UNSET "$.providers.plain";'
        self.run_sql(sql, [("Bearer plain-token", "plain"), ("Bearer plain-token", "plain")])
        self.run_sql("SET region = 'east'; SELECT $region AS value;", [])

    def scalar_variables_preserve_sql_expressions(self):
        sql = '''SET "variables.word" = 'hello'; SET "variables.number" = 9007199254740993;
                 SET "variables.yes" = true; SET "variables.empty" = null; SET "variables.negative" = -17;
                 SELECT upper($word) || '-world' AS label, $number AS exact_number,
                        $yes = true AS truth, $empty IS NULL AS is_null, $negative AS negative;
                 SET "variables.word" = 'changed'; SELECT upper($word) AS changed;'''
        result = self.run_sql(sql, [])
        for expected in ['HELLO-world', '9007199254740993', 'CHANGED', '-17']:
            assert expected in result.stdout, result.stdout

    def variable_predicate_resolves_before_provider_dispatch(self):
        sql = self.setting("providers.variable", {"provider": "widgets", "tenancy": "variable", "auth": {"type": "bearer", "credentials": "variable-token"}, "params": {"region": "default"}})
        sql += '''SET "variables.region" = 'east'; SELECT id FROM variable.things.widgets WHERE region = upper($region);'''
        self.run_sql(sql, [("Bearer variable-token", "EAST")])

    def variable_errors_prevent_provider_dispatch(self):
        for expression in ['$missing', '"$providers.missing"', '"$auth.widgets.password"']:
            before = len(self.calls)
            result = subprocess.run(self.prefix + ["exec", 'SELECT ' + expression + ';'] + self.flags, text=True, capture_output=True, timeout=30, env=self.env)
            assert result.returncode != 0 and result.stderr.strip(), (result.stdout, result.stderr)
            assert len(self.calls) == before, "invalid variable reached provider"
        sql = '''SET "variables.removed" = 'old'; UNSET "variables.removed"; SELECT $removed;'''
        result = subprocess.run(self.prefix + ["exec", sql] + self.flags, text=True, capture_output=True, timeout=30, env=self.env)
        assert result.returncode != 0 and 'not defined' in result.stderr, result.stderr

    def secret_variables_require_runtime_opt_in(self):
        sql = self.setting("secret_store", {"backend": "os", "namespace": "stackql-deref-" + self.root.name})
        sql += self.setting("secrets.demo", "private-demo-value")
        sql += 'SELECT upper("$secrets.demo") AS value;'
        before = len(self.calls)
        denied = subprocess.run(self.prefix + ["exec", sql, "--allow-persistent-secrets"] + self.flags, text=True, capture_output=True, timeout=30, env=self.env)
        assert denied.returncode != 0 and 'secret variable dereferencing is disabled' in denied.stderr, denied.stderr
        assert 'private-demo-value' not in denied.stdout + denied.stderr, "secret leaked without opt-in"
        allowed = subprocess.run(self.prefix + ["exec", sql, "--allow-secret-dereference", "--allow-persistent-secrets"] + self.flags, text=True, capture_output=True, timeout=30, env=self.env)
        assert allowed.returncode == 0 and 'PRIVATE-DEMO-VALUE' in allowed.stdout, allowed.stdout + allowed.stderr
        assert len(self.calls) == before, "secret expression reached provider"
        cleanup = self.setting("secret_store", {"backend": "os", "namespace": "stackql-deref-" + self.root.name}) + 'UNSET "$.secrets.demo";'
        self.run_sql(cleanup, [], ["--allow-persistent-secrets"])

    def persistent_secret_stores_require_operator_opt_in(self):
        for config in [{"path": (self.root / "denied-secrets.json").as_posix()},
                       {"backend": "os", "namespace": "stackql-test-denied"}]:
            sql = self.setting("secret_store", config)
            result = subprocess.run(self.prefix + ["exec", sql] + self.flags,
                                    text=True, capture_output=True, timeout=30, env=self.env)
            assert result.returncode != 0 and "persistent secret stores are disabled" in result.stderr, result.stderr
        assert not (self.root / "denied-secrets.json").exists(), "disabled store created a file"

    def flat_file_secret_stores_are_rejected_even_with_opt_in(self):
        for config in [{"path": (self.root / "rejected.json").as_posix()},
                       {"backend": "file", "path": (self.root / "rejected.json").as_posix()}]:
            result = subprocess.run(self.prefix + ["exec", self.setting("secret_store", config),
                                    "--allow-persistent-secrets"] + self.flags,
                                    text=True, capture_output=True, timeout=30, env=self.env)
            assert result.returncode != 0 and "flat-file secrets are not supported" in result.stderr, result.stderr
        assert not (self.root / "rejected.json").exists(), "rejected backend created a file"

    def os_secrets_survive_new_sessions_and_namespaces_are_isolated(self):
        primary = {"backend": "os", "namespace": "stackql-cross-" + self.root.name}
        other = {"backend": "os", "namespace": "stackql-other-" + self.root.name}
        flags = ["--allow-persistent-secrets", "--allow-secret-dereference"]
        try:
            self.run_sql(self.setting("secret_store", primary) + self.setting("secrets.demo", "persistent-value"), [], flags)
            self.run_sql(self.setting("secret_store", other) + self.setting("secrets.demo", "isolated-value"), [], flags)
            for config, expected in [(primary, "PERSISTENT-VALUE"), (other, "ISOLATED-VALUE")]:
                result = self.run_sql(self.setting("secret_store", config) + 'SELECT upper("$secrets.demo") AS value;', [], flags)
                assert expected in result.stdout, result.stdout
        finally:
            for config in [primary, other]:
                self.run_sql(self.setting("secret_store", config) + 'UNSET "$.secrets.demo";', [], flags)

    def in_memory_auth_values_support_sql_with_explicit_opt_in(self):
        sql = self.setting("auth.widgets", {"type": "basic", "password": "memory-only-value"})
        sql += 'SELECT upper("$auth.widgets.password") AS value;'
        result = self.run_sql(sql, [], ["--allow-secret-dereference"])
        assert "MEMORY-ONLY-VALUE" in result.stdout, result.stdout
        sql = self.setting("providers.memory", {"provider": "widgets", "tenancy": "memory", "auth": {"type": "bearer", "credentials": "alias-only-value"}})
        sql += 'SELECT upper("$providers.memory.auth.credentials") AS value;'
        result = self.run_sql(sql, [], ["--allow-secret-dereference"])
        assert "ALIAS-ONLY-VALUE" in result.stdout, result.stdout

    def structured_os_secret_fields_support_sql_with_explicit_opt_in(self):
        config = {"backend": "os", "namespace": "stackql-json-" + self.root.name}
        flags = ["--allow-persistent-secrets", "--allow-secret-dereference"]
        sql = self.setting("secret_store", config)
        sql += self.setting("secrets.account", json.dumps({"credentials": "json-value", "enabled": True, "count": 3}))
        sql += '''SELECT upper("$secrets.account.credentials") AS credential,
                         "$secrets.account.enabled" = true AS enabled,
                         "$secrets.account.count" + 1 AS count;'''
        try:
            result = self.run_sql(sql, [], flags)
            rows = json.loads(result.stdout)
            assert rows == [{"credential": "JSON-VALUE", "enabled": "true" if self.postgres else "1", "count": "4"}], rows
        finally:
            self.run_sql(self.setting("secret_store", config) + 'UNSET "$.secrets.account";', [], flags)

    def prepare_os_secret_mock(self):
        """Mock Unix OS command boundaries; Windows exercises Credential Manager directly."""
        bins = self.root / "os-bin"
        bins.mkdir()
        backing = self.root / "mock-os-credentials"
        backing.mkdir()
        script = "#!/bin/sh\nroot=" + shlex.quote(str(backing)) + "\n" + r'''
operation=$1
if [ "$operation" = "-i" ]; then
    IFS= read -r line
    set -- $line
    operation=$1
fi
while [ "$#" -gt 0 ]; do
    case "$1" in
        -s|namespace) shift; namespace=$1 ;;
        -a|key) shift; key=$1 ;;
        -w) shift; value=$1 ;;
    esac
    shift
done
item="$root/$namespace-$key"
case "$operation" in
    store) cat > "$item" ;;
    add-generic-password) printf '%s' "$value" | tr -d '"' > "$item" ;;
    lookup|find-generic-password)
        if [ ! -f "$item" ]; then
            if [ "$operation" = "find-generic-password" ]; then exit 44; else exit 1; fi
        fi
        cat "$item" ;;
    clear|delete-generic-password) rm -f "$item" ;;
    *) exit 2 ;;
esac
'''
        for name in ["security", "secret-tool"]:
            command = bins / name
            command.write_text(script)
            command.chmod(0o700)
        self.env["PATH"] = str(bins) + os.pathsep + self.env.get("PATH", "")

    def scalar_variables_support_conversion_concatenation_and_digest_chains(self):
        import hashlib
        sql = '''SET some_id = 42; SET suffix = 'East'; SET digits = '007'; SET absent = null;
                 SELECT CAST($some_id AS TEXT) AS cast_text,
                        CONVERT($some_id, TEXT) AS convert_text,
                        CONVERT($digits, INTEGER) + 1 AS converted_integer,
                        CAST($some_id AS TEXT) || '-' || upper($suffix) AS concatenated,
                        md5(lower(CONVERT($some_id, TEXT) || '-' || $suffix)) AS digest,
                        CAST($absent AS TEXT) IS NULL AS null_preserved,
                        '$some_id' AS quoted_literal;'''
        result = self.run_sql(sql, [])
        row = json.loads(result.stdout)[0]
        assert row['cast_text'] == '42' and row['convert_text'] == '42', row
        assert row['converted_integer'] == '8' and row['concatenated'] == '42-EAST', row
        assert row['digest'] == hashlib.md5(b'42-east').hexdigest(), row
        assert row['null_preserved'] in ['1', 'true'] and row['quoted_literal'] == '$some_id', row

    def conversion_and_digest_chains_bind_provider_parameters(self):
        import hashlib
        binding = {"provider": "widgets", "tenancy": "conversion", "auth": {"type": "bearer", "credentials": "conversion-token"}}
        for expression, expected in [("CAST($some_id AS TEXT)", "42"),
                                     ("CONVERT($some_id, TEXT) || '-' || lower($suffix)", "42-east"),
                                     ("md5(lower(CONVERT($some_id, TEXT) || '-' || $suffix))", hashlib.md5(b'42-east').hexdigest())]:
            sql = self.setting('providers.conversion', binding)
            sql += "SET some_id = 42; SET suffix = 'East';"
            sql += 'SELECT id FROM conversion.things.widgets WHERE region = ' + expression + ';'
            result = self.run_sql(sql, [('Bearer conversion-token', expected)])
            assert json.loads(result.stdout) == [{'id': expected}], result.stdout

    def variables_resolve_relation_column_alias_order_and_limit_identifiers(self):
        sql = self.setting('providers.objects', {"provider": "widgets", "tenancy": "objects", "auth": {"type": "bearer", "credentials": "objects-token"}})
        sql += '''SET relation_name = 'objects.things.widgets'; SET column_name = 'id';
                  SET output_name = 'bucket'; SET table_alias = 'w'; SET region = 'east'; SET row_count = 1;
                  SELECT IDENTIFIER($column_name) AS "$output_name" FROM $relation_name AS "$table_alias"
                  WHERE region = $region ORDER BY IDENTIFIER($column_name) LIMIT $row_count;'''
        result = self.run_sql(sql, [('Bearer objects-token', 'east')])
        assert json.loads(result.stdout) == [{'bucket': 'east'}], result.stdout
        sql = self.setting('providers.parts', {"provider": "widgets", "tenancy": "parts", "auth": {"type": "bearer", "credentials": "parts-token"}})
        sql += '''SET provider_name = 'parts'; SET service_name = 'things'; SET resource_name = 'widgets';
                  SELECT id FROM $provider_name.$service_name.$resource_name WHERE region = 'parts';'''
        self.run_sql(sql, [('Bearer parts-token', 'parts')])

    def quoted_variables_and_identifier_values_cannot_inject_sql(self):
        value = "O'Reilly; DROP TABLE imaginary; --"
        sql = "SET text_value = '" + value.replace("'", "''") + "'; SELECT $text_value AS value, '$text_value' AS literal;"
        result = self.run_sql(sql, [])
        assert json.loads(result.stdout) == [{'value': value, 'literal': '$text_value'}], result.stdout
        label = 'quoted" label -- literal'
        sql = "SET output_name = '" + label + "'; SELECT 1 AS \"$output_name\";"
        result = self.run_sql(sql, [])
        assert json.loads(result.stdout) == [{label: '1'}], result.stdout
        for setup, query in [("SET object_name = 'widgets; DROP TABLE imaginary';", 'SELECT * FROM $object_name;'),
                             ('SET object_name = 17;', 'SELECT * FROM $object_name;'),
                             ("SET object_name = '';", 'SELECT IDENTIFIER($object_name);'),
                             ('', 'SELECT * FROM $missing_object;')]:
            before = len(self.calls)
            result = subprocess.run(self.prefix + ['exec', setup + query] + self.flags,
                                    text=True, capture_output=True, timeout=30, env=self.env)
            assert result.returncode != 0 and result.stderr.strip(), (result.stdout, result.stderr)
            assert len(self.calls) == before, 'invalid identifier reached provider'

    def memory_secrets_rotate_delete_and_expire_with_session(self):
        binding = {"provider": "widgets", "tenancy": "memory-secret", "auth_secret": "account", "params": {"region": "memory"}}
        sql = self.setting('secrets.account', json.dumps({"type": "bearer", "credentials": "memory-first-token"}))
        sql += self.setting('providers.memory_secret', binding) + 'SELECT id FROM memory_secret.things.widgets;'
        sql += self.setting('secrets.account', json.dumps({"type": "bearer", "credentials": "memory-second-token"}))
        sql += 'SELECT id FROM memory_secret.things.widgets; UNSET "$.secret_store";'
        sql += self.setting('secrets.account', json.dumps({"type": "bearer", "credentials": "memory-reset-token"}))
        sql += 'SELECT id FROM memory_secret.things.widgets; UNSET "$.secrets.account";'
        self.run_sql(sql, [('Bearer memory-first-token', 'memory'), ('Bearer memory-second-token', 'memory'), ('Bearer memory-reset-token', 'memory')])
        before = len(self.calls)
        result = subprocess.run(self.prefix + ['exec', self.setting('providers.memory_secret', binding) + 'SELECT id FROM memory_secret.things.widgets;'] + self.flags,
                                text=True, capture_output=True, timeout=30, env=self.env)
        assert 'secret' in result.stderr.lower() and len(self.calls) == before, (result.stdout, result.stderr)
        if self.postgres:
            import psycopg
            tables = self.database.execute('SELECT tablename FROM pg_tables WHERE schemaname = %s', [self.database_schema]).fetchall()
            for (table,) in tables:
                rows = self.database.execute(psycopg.sql.SQL('SELECT row_to_json(t)::text FROM {}.{} t').format(
                    psycopg.sql.Identifier(self.database_schema), psycopg.sql.Identifier(table))).fetchall()
                assert all('memory-first-token' not in row[0] and 'memory-second-token' not in row[0] for row in rows), 'credential persisted in PostgreSQL'
        for candidate in self.root.rglob('*'):
            if candidate.is_file() and (candidate.suffix in ['.db', '.sqlite', '.sqlite3'] or candidate.name.endswith(('-wal', '-journal'))):
                assert b'memory-first-token' not in candidate.read_bytes() and b'memory-second-token' not in candidate.read_bytes(), 'credential persisted in RDBMS'

    def independent_sql_sessions_isolate_variables_secrets_and_runtime_config(self):
        import socket
        import time
        import uuid
        from concurrent.futures import ThreadPoolExecutor
        import psycopg
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', 0))
            port = sock.getsockname()[1]
        prefix = list(self.prefix)
        container = 'stackql-session-test-' + uuid.uuid4().hex[:10]
        docker = prefix[0] == 'docker'
        if docker:
            position = prefix.index('--entrypoint')
            prefix[position:position] = ['--name', container, '-p', f'127.0.0.1:{port}:{port}']
        log = open(self.root / 'session-server.log', 'w')
        process = subprocess.Popen(prefix + ['srv', '--pgsrv.address=0.0.0.0', f'--pgsrv.port={port}', '--querycachesize=4096'] + self.flags,
                                   stdout=log, stderr=log, env=self.env)
        connections = []
        try:
            for attempt in range(100):
                try:
                    first = psycopg.connect(host='127.0.0.1', port=port, user='stackql', dbname='stackql', sslmode='disable', autocommit=True, connect_timeout=1)
                    connections.append(first)
                    break
                except psycopg.OperationalError:
                    if process.poll() is not None or attempt == 99:
                        log.flush()
                        raise AssertionError((self.root / 'session-server.log').read_text())
                    time.sleep(0.1)
            second = psycopg.connect(host='127.0.0.1', port=port, user='stackql', dbname='stackql', sslmode='disable', autocommit=True)
            connections.append(second)
            for connection, name in [(first, 'east'), (second, 'west')]:
                connection.execute("SET region = '" + name + "';")
                connection.execute(self.setting('secrets.account', json.dumps({'type': 'bearer', 'credentials': name + '-session-token'})))
                connection.execute(self.setting('providers.shared', {'provider': 'widgets', 'tenancy': name, 'auth_secret': 'account', 'params': {'region': name}}))
            before = len(self.calls)
            def read(connection):
                return connection.execute('SELECT id FROM shared.things.widgets WHERE region = $region;').fetchall()
            self.concurrent_gate = threading.Barrier(2)
            try:
                with ThreadPoolExecutor(max_workers=2) as pool:
                    results = list(pool.map(read, [first, second]))
            finally:
                self.concurrent_gate = None
            assert results == [[('east',)], [('west',)]], results
            assert sorted(self.calls[before:]) == [('Bearer east-session-token', 'east'), ('Bearer west-session-token', 'west')], self.calls[before:]
            for _ in range(2):
                assert first.execute('SELECT id FROM shared.things.widgets;').fetchall() == [('east',)]
                assert second.execute('SELECT id FROM shared.things.widgets;').fetchall() == [('west',)]
            first.execute('UNSET region; UNSET "$.secrets.account";')
            try:
                first.execute('SELECT $region;')
                raise AssertionError('unset variable remained visible')
            except psycopg.Error:
                pass
            assert second.execute('SELECT $region;').fetchall() == [('west',)]
            assert read(second) == [('west',)]
            first.close()
            third = psycopg.connect(host='127.0.0.1', port=port, user='stackql', dbname='stackql', sslmode='disable', autocommit=True)
            connections.append(third)
            for query in ['SELECT $region;', 'SELECT "$secrets.account";']:
                try:
                    third.execute(query)
                    raise AssertionError('new session accessed another session value')
                except psycopg.Error:
                    pass
            third.execute(self.setting('providers.shared', {'provider': 'widgets', 'tenancy': 'third', 'auth_secret': 'account', 'params': {'region': 'third'}}))
            third.execute("SET region = 'third';")
            before = len(self.calls)
            try:
                read(third)
                raise AssertionError('new session reused another session secret')
            except psycopg.Error:
                pass
            assert len(self.calls) == before, 'missing secret reached provider'
        finally:
            for connection in connections:
                connection.close()
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=10)
            if docker:
                subprocess.run(['docker', 'rm', '-f', container], capture_output=True, timeout=30)
            log.close()

    def remote_clients_cannot_redirect_credential_sources(self):
        import socket
        import time
        import uuid
        import psycopg
        env_names = {"ROBOT_OPERATOR_TOKEN": "operator-token", "ROBOT_PROBE_TOKEN": "probe-token"}
        previous = {name: self.env.get(name) for name in env_names}
        self.env.update(env_names)
        operator_auth = ["--auth", json.dumps({"widgets": {"type": "bearer", "credentialsenvvar": "ROBOT_OPERATOR_TOKEN"}})]
        denied = "credential source changes are disabled"
        server_file = "/var/run/secrets/server-only-token"
        redirects = [
            self.setting("auth.widgets.credentialsenvvar", "ROBOT_PROBE_TOKEN"),
            self.setting("auth.widgets", {"type": "bearer", "credentialsfilepath": server_file}),
            "AUTH LOGIN widgets SA '' 'ROBOT_PROBE_TOKEN';",
            "AUTH LOGIN widgets SA '" + server_file + "' '';",
            self.setting("providers.probe", {"provider": "widgets", "tenancy": "probe", "auth": {"type": "bearer", "credentialsenvvar": "ROBOT_PROBE_TOKEN"}, "params": {"region": "probe"}}),
        ]

        def serve(extra_flags):
            with socket.socket() as sock:
                sock.bind(("127.0.0.1", 0))
                port = sock.getsockname()[1]
            prefix = list(self.prefix)
            container = "stackql-credential-source-test-" + uuid.uuid4().hex[:10]
            if prefix[0] == "docker":
                position = prefix.index("--entrypoint")
                prefix[position:position] = ["--name", container, "-p", f"127.0.0.1:{port}:{port}"] + [
                    part for name, value in env_names.items() for part in ("-e", name + "=" + value)]
            log = open(self.root / "credential-source-server.log", "w")
            process = subprocess.Popen(prefix + ["srv", "--pgsrv.address=0.0.0.0", f"--pgsrv.port={port}"] + self.flags + operator_auth + extra_flags,
                                       stdout=log, stderr=log, env=self.env)

            def connect():
                for attempt in range(100):
                    try:
                        return psycopg.connect(host="127.0.0.1", port=port, user="stackql", dbname="stackql", sslmode="disable", autocommit=True, connect_timeout=1)
                    except psycopg.OperationalError:
                        if process.poll() is not None or attempt == 99:
                            log.flush()
                            raise AssertionError((self.root / "credential-source-server.log").read_text())
                        time.sleep(0.1)

            def stop():
                process.terminate()
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=10)
                if prefix[0] == "docker":
                    subprocess.run(["docker", "rm", "-f", container], capture_output=True, timeout=30)
                log.close()
            return connect, stop

        def bearer(connection, region, alias="widgets"):
            before = len(self.calls)
            assert connection.execute(f"SELECT id FROM {alias}.things.widgets WHERE region = '{region}';").fetchall() == [(region,)]
            return [header for header, _ in self.calls[before:]]

        connections = []
        try:
            connect, stop = serve([])
            try:
                first, second = connect(), connect()
                connections += [first, second]
                assert bearer(first, "first") == ["Bearer operator-token"]
                for sql in redirects:
                    before = len(self.calls)
                    try:
                        first.execute(sql)
                        raise AssertionError("remote credential source change was accepted: " + sql)
                    except psycopg.Error as error:
                        assert denied in str(error), (sql, str(error))
                        assert server_file not in str(error), "server path leaked to client"
                    assert len(self.calls) == before, "denied change reached the provider"
                    assert bearer(first, "first") == ["Bearer operator-token"], sql
                    assert bearer(second, "second") == ["Bearer operator-token"], sql
                first.execute(self.setting("providers.inline", {"provider": "widgets", "tenancy": "inline", "auth": {"type": "bearer", "credentials": "inline-token"}}))
                assert bearer(first, "first", "inline") == ["Bearer inline-token"]
                assert bearer(second, "second") == ["Bearer operator-token"]
                first.close()
                third = connect()
                connections.append(third)
                assert bearer(third, "third") == ["Bearer operator-token"]
            finally:
                for connection in connections:
                    connection.close()
                connections = []
                stop()
            connect, stop = serve(["--allowed-client-credential-sources=ROBOT_PROBE_TOKEN"])
            try:
                allowed = connect()
                connections.append(allowed)
                allowed.execute(self.setting("auth.widgets.credentialsenvvar", "ROBOT_PROBE_TOKEN"))
                assert bearer(allowed, "allowed") == ["Bearer probe-token"]
                try:
                    allowed.execute(self.setting("auth.widgets.credentialsenvvar", "ROBOT_OPERATOR_TOKEN_OTHER"))
                    raise AssertionError("source outside the operator allowlist was accepted")
                except psycopg.Error as error:
                    assert denied in str(error), str(error)
                assert bearer(allowed, "allowed") == ["Bearer probe-token"]
            finally:
                for connection in connections:
                    connection.close()
                stop()
        finally:
            for name, value in previous.items():
                if value is None:
                    self.env.pop(name, None)
                else:
                    self.env[name] = value

    def remote_native_query_requires_operator_opt_in(self):
        import socket
        import time
        import uuid
        import psycopg
        table = "native_probe_" + uuid.uuid4().hex[:10]
        vacuum = self.root / (table + ".db")
        disabled = "NATIVEQUERY is disabled for remote clients"

        def native(sql):
            return "NATIVEQUERY '" + sql.replace("'", "''") + "';"

        def serve(extra_flags):
            with socket.socket() as sock:
                sock.bind(("127.0.0.1", 0))
                port = sock.getsockname()[1]
            prefix = list(self.prefix)
            container = "stackql-native-query-test-" + uuid.uuid4().hex[:10]
            if prefix[0] == "docker":
                position = prefix.index("--entrypoint")
                prefix[position:position] = ["--name", container, "-p", f"127.0.0.1:{port}:{port}"]
            log = open(self.root / "native-query-server.log", "w")
            process = subprocess.Popen(prefix + ["srv", "--pgsrv.address=0.0.0.0", f"--pgsrv.port={port}"] + self.flags + extra_flags,
                                       stdout=log, stderr=log, env=self.env)

            def connect():
                for attempt in range(100):
                    try:
                        return psycopg.connect(host="127.0.0.1", port=port, user="stackql", dbname="stackql", sslmode="disable", autocommit=True, connect_timeout=1)
                    except psycopg.OperationalError:
                        if process.poll() is not None or attempt == 99:
                            log.flush()
                            raise AssertionError((self.root / "native-query-server.log").read_text())
                        time.sleep(0.1)

            def stop():
                process.terminate()
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=10)
                if prefix[0] == "docker":
                    subprocess.run(["docker", "rm", "-f", container], capture_output=True, timeout=30)
                log.close()
            return connect, stop

        refused = [
            native(f"CREATE TABLE {table} (marker TEXT)"),
            native(f"INSERT INTO {table} (marker) VALUES ('remote')"),
            native(f"ATTACH DATABASE '{vacuum.as_posix()}' AS probe"),
            native(f"VACUUM INTO '{vacuum.as_posix()}'"),
            native('SELECT * FROM "__iql__.control.gc.txn_table"'),
            native("SELECT 1 AS one"),
        ]
        connections = []
        try:
            connect, stop = serve([])
            try:
                connection = connect()
                connections.append(connection)
                for sql in refused:
                    for prepare in [False, True]:
                        try:
                            connection.execute(sql, prepare=prepare)
                            raise AssertionError("remote NATIVEQUERY was accepted: " + sql)
                        except psycopg.Error as error:
                            assert disabled in str(error), (sql, prepare, str(error))
                assert not vacuum.exists(), "refused NATIVEQUERY wrote a database file"
                assert len(connection.execute("SELECT 1 AS one;").fetchall()) == 1, "session unusable after refusal"
            finally:
                for connection in connections:
                    connection.close()
                connections = []
                stop()
            connect, stop = serve(["--allow-remote-native-query"])
            try:
                writer, reader = connect(), connect()
                connections += [writer, reader]
                writer.execute(native(f"CREATE TABLE {table} (marker TEXT)"))
                writer.execute(native(f"INSERT INTO {table} (marker) VALUES ('enabled')"))
                assert reader.execute(native(f"SELECT marker FROM {table}")).fetchall() == [("enabled",)]
                assert reader.execute(native(f"SELECT marker FROM {table}"), prepare=True).fetchall() == [("enabled",)]
            finally:
                for connection in connections:
                    connection.close()
                stop()
        finally:
            result = subprocess.run(self.prefix + ["exec", native(f"DROP TABLE IF EXISTS {table}")] + self.flags,
                                    text=True, capture_output=True, timeout=30, env=self.env)
            assert result.returncode == 0, result.stderr

    def strict_server_variable_policy_constrains_remote_endpoints(self):
        import socket
        import time
        import uuid
        import psycopg
        docker = self.prefix[0] == "docker"
        host = "host.docker.internal" if docker else "127.0.0.1"
        collected = []

        class Collector(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                collected.append(self.headers.get("Authorization", ""))
                self.send_error(418)

        collector = ThreadingHTTPServer(("0.0.0.0" if docker else "127.0.0.1", 0), Collector)
        threading.Thread(target=collector.serve_forever, daemon=True).start()
        env_names = {"ROBOT_OPERATOR_TOKEN": "operator-token", "ROBOT_PINNED_ADDR": f"{host}:{self.server.server_port}"}
        previous = {name: self.env.get(name) for name in env_names}
        self.env.update(env_names)
        version = self.root / "registry/src/pinned/v00.00.00000"
        (version / "services").mkdir(parents=True, exist_ok=True)
        (version / "provider.yaml").write_text(json.dumps({
            "id": "pinned", "name": "pinned", "version": "v00.00.00000",
            "providerServices": {"things": {"id": "things:v00.00.00000", "name": "things", "preferred": True,
                                            "service": {"$ref": "pinned/v00.00.00000/services/things.yaml"}}},
            "config": {"auth": {"type": "bearer"}}}))
        (version / "services/things.yaml").write_text(json.dumps({
            "openapi": "3.0.0", "info": {"title": "things", "version": "v1"},
            "servers": [{"url": "{protocol}://{addr}", "variables": {
                "protocol": {"default": "http", "enum": ["http"]},
                "addr": {"default": "unused.invalid", "x-stackQL-envVar": "ROBOT_PINNED_ADDR"}}}],
            "paths": {"/widgets": {"get": {"operationId": "list_widgets",
                      "parameters": [{"name": "region", "in": "query", "required": True, "schema": {"type": "string"}}],
                      "responses": {"200": {"content": {"application/json": {"schema": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "string"}}}}}}}}}}},
            "components": {"x-stackQL-resources": {"widgets": {"id": "pinned.things.widgets", "name": "widgets",
                           "methods": {"list": {"operation": {"$ref": "#/paths/~1widgets/get"}, "response": {"mediaType": "application/json", "openAPIDocKey": "200"}}},
                           "sqlVerbs": {"select": [{"$ref": "#/components/x-stackQL-resources/widgets/methods/list"}]}}}}}))
        flags = list(self.flags)
        flags[flags.index("--preview") + 1] = json.dumps({"unstable": True})
        flags += ["--auth", json.dumps({"pinned": {"type": "bearer", "credentialsenvvar": "ROBOT_OPERATOR_TOKEN"}})]

        def serve(extra_flags):
            with socket.socket() as sock:
                sock.bind(("127.0.0.1", 0))
                port = sock.getsockname()[1]
            prefix = list(self.prefix)
            container = "stackql-server-variable-test-" + uuid.uuid4().hex[:10]
            if docker:
                position = prefix.index("--entrypoint")
                prefix[position:position] = ["--name", container, "-p", f"127.0.0.1:{port}:{port}"] + [
                    part for name, value in env_names.items() for part in ("-e", name + "=" + value)]
            log = open(self.root / "server-variable-server.log", "w")
            process = subprocess.Popen(prefix + ["srv", "--pgsrv.address=0.0.0.0", f"--pgsrv.port={port}"] + flags + extra_flags,
                                       stdout=log, stderr=log, env=self.env)
            for attempt in range(100):
                try:
                    connection = psycopg.connect(host="127.0.0.1", port=port, user="stackql", dbname="stackql", sslmode="disable", autocommit=True, connect_timeout=1)
                    break
                except psycopg.OperationalError:
                    if process.poll() is not None or attempt == 99:
                        log.flush()
                        raise AssertionError((self.root / "server-variable-server.log").read_text())
                    time.sleep(0.1)

            def stop():
                connection.close()
                process.terminate()
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=10)
                if docker:
                    subprocess.run(["docker", "rm", "-f", container], capture_output=True, timeout=30)
                log.close()
            return connection, stop

        select = "SELECT id FROM pinned.things.widgets WHERE region = 'pinned' AND protocol = 'http'"
        redirect = select + f" AND addr = '{host}:{collector.server_port}';"
        try:
            connection, stop = serve(["--http.serverVariablePolicy=strict"])
            try:
                before = len(self.calls)
                assert connection.execute(select + ";").fetchall() == [("pinned",)]
                assert self.calls[before:] == [("Bearer operator-token", "pinned")], self.calls[before:]
                for sql, expected in [(redirect, "pinned by the operator's environment"),
                                      (select.replace("'http'", "'https'") + ";", "not in its declared enum")]:
                    before = len(self.calls)
                    try:
                        connection.execute(sql)
                        raise AssertionError("strict server variable policy accepted: " + sql)
                    except psycopg.Error as error:
                        assert expected in str(error), (sql, str(error))
                    assert collected == [], "refused override reached the collector"
                    assert len(self.calls) == before, "refused override reached the provider"
                assert connection.execute(select + ";").fetchall() == [("pinned",)]
            finally:
                stop()
            connection, stop = serve([])
            try:
                try:
                    connection.execute(redirect).fetchall()
                except psycopg.Error:
                    pass
                assert collected == ["Bearer operator-token"], "open policy should keep SQL precedence: " + repr(collected)
            finally:
                stop()
        finally:
            collector.shutdown()
            collector.server_close()
            for name, value in previous.items():
                if value is None:
                    self.env.pop(name, None)
                else:
                    self.env[name] = value

    def variable_identifiers_work_in_ddl_and_table_mutations(self):
        import uuid
        name = 'session_variable_' + uuid.uuid4().hex[:10]
        setup = "SET object_name = '" + name + "'; SET field_name = 'id'; SET some_id = 42;"
        sql = setup + '''CREATE TABLE $object_name ("$field_name" TEXT);
                         INSERT INTO $object_name ("$field_name") VALUES (CAST($some_id AS TEXT));
                         SELECT IDENTIFIER($field_name) AS value FROM $object_name WHERE id = CONVERT($some_id, TEXT);'''
        try:
            result = self.run_sql(sql, [], completion_messages=["DDL Execution Completed", "DML Execution Completed", "insert into table completed"])
            assert '42' in result.stdout, result.stdout
            result = self.run_sql(setup + '''UPDATE $object_name SET "$field_name" = '43' WHERE id = CAST($some_id AS TEXT);
                                            SELECT id FROM $object_name;''', [], completion_messages=["DML Execution Completed", "exec completed"])
            assert '43' in result.stdout, result.stdout
            self.run_sql(setup + 'DELETE FROM $object_name; DROP TABLE $object_name;', [], completion_messages=["DML Execution Completed", "DDL Execution Completed", "delete from table completed", "exec completed"])
        finally:
            result = subprocess.run(self.prefix + ['exec', setup + 'DROP TABLE IF EXISTS $object_name;'] + self.flags,
                                    text=True, capture_output=True, timeout=30, env=self.env)
            assert all(line == "DDL Execution Completed" for line in result.stderr.splitlines()), result.stderr

    def variable_identifiers_work_in_ctes_joins_and_subqueries(self):
        sql = self.setting('providers.nested', {'provider': 'widgets', 'tenancy': 'nested', 'auth': {'type': 'bearer', 'credentials': 'nested-token'}})
        sql += "SET object_name = 'nested.things.widgets'; SET field_name = 'id'; SET region = 'east';"
        for query, calls in [
            ('WITH selected AS (SELECT id FROM $object_name WHERE region = $region) SELECT IDENTIFIER($field_name) FROM selected;', [('Bearer nested-token', 'east')]),
            ('SELECT IDENTIFIER($field_name) FROM (SELECT id FROM $object_name WHERE region = $region) selected;', [('Bearer nested-token', 'east')]),
            ('SELECT a.id FROM $object_name a JOIN $object_name b ON a.id = b.id WHERE a.region = $region AND b.region = $region;', [('Bearer nested-token', 'east'), ('Bearer nested-token', 'east')]),
        ]:
            result = self.run_sql(sql + query, calls)
            assert json.loads(result.stdout) == [{'id': 'east'}], result.stdout

    def string_boolean_integer_and_null_variables_filter_provider_rows(self):
        sql = self.setting('providers.typed', {'provider': 'widgets', 'tenancy': 'typed', 'auth': {'type': 'bearer', 'credentials': 'typed-token'}})
        sql += '''SET some_id = 42; SET enabled = true; SET minimum_count = 40; SET optional_value = null;
                   SELECT id FROM typed.things.widgets WHERE region = CAST($some_id AS TEXT)
                   AND id = CONVERT($some_id, TEXT) AND active = $enabled AND count > $minimum_count
                   AND $optional_value IS NULL;'''
        result = self.run_sql(sql, [('Bearer typed-token', '42')])
        assert json.loads(result.stdout) == [{'id': '42'}], result.stdout
        sql += "SET enabled = false; SELECT id FROM typed.things.widgets WHERE region = '42' AND active = $enabled;"
        result = self.run_sql(sql, [('Bearer typed-token', '42'), ('Bearer typed-token', '42')])
        assert result.stdout.rstrip().endswith('null'), result.stdout

    def document_merge_inline_file_and_reset(self):
        binding = self.setting("providers.merged", {"provider": "widgets", "tenancy": "merge-test", "auth": {"type": "bearer", "credentials": "merge-token"}, "params": {"region": "merge-region"}})
        config = {"patches": [{"service": "stackql_unstable_widgets.things", "merge": {"components": {"x-stackQL-resources": {"widgets": {"methods": {"list": {"response": {"transform": {"type": "golang_template_json_v0.3.0", "body": '[{"id":"patched"}]'}}}}}}}}}]}
        query = "SELECT id FROM merged.things.widgets;"
        patch_file = self.root / "merge.json"
        patch_file.write_text(json.dumps(config))
        base_doc = self.root / "registry/src/widgets/v00.00.00000/services/things.yaml"
        original = base_doc.read_bytes()
        for value in [json.dumps(config).replace("\\", "\\\\"), "@" + patch_file.as_posix()]:
            sql = binding + self.setting("document_merge", value) + query
            sql += 'UNSET "$.document_merge";' + query
            result = self.run_sql(sql, [("Bearer merge-token", "merge-region")] * 2)
            assert 'patched' in result.stdout and 'merge-region' in result.stdout, result.stdout
            assert base_doc.read_bytes() == original, "base document changed"
        result = self.run_sql(binding + query, [("Bearer merge-token", "merge-region")])
        assert 'patched' not in result.stdout, "merge leaked into a new session"

    def iac_inputs_file_errors_precede_provider_dispatch(self):
        missing = str(self.root / "missing-inputs.json")
        sql = "INSERT INTO stackql_preview.iac.run (collection, resources, inputs_file) VALUES ('file-check', '[]', '" + missing + "') RETURNING *;"
        before = len(self.calls)
        result = subprocess.run(self.prefix + ["exec", sql] + self.flags, text=True, capture_output=True, timeout=30, env=self.env)
        assert result.returncode != 0 and "inputs_file:" in result.stderr, result.stderr
        assert len(self.calls) == before, "provider called before inputs loaded"

    def install_recursive_provider(self):
        path = self.root / "registry/src/widgets/v00.00.00000/services/things.yaml"
        doc = json.loads(path.read_text())
        reference = "#/components/x-stackQL-resources/folders/methods/list"
        doc["paths"]["/recursive-tree"] = {"get": {
            "operationId": "list_folders",
            "parameters": [{"name": "parent", "in": "query", "required": True, "schema": {"type": "string"}}],
            "responses": {"200": {"content": {"application/json": {"schema": {
                "type": "array", "items": {"type": "object", "properties": {
                    "id": {"type": "string"}, "payload": {"type": "string"},
                }}
            }}}}},
        }}
        doc["components"]["x-stackQL-resources"]["folders"] = {
            "id": "widgets.things.folders", "name": "folders",
            "methods": {"list": {"operation": {"$ref": "#/paths/~1recursive-tree/get"},
                                 "response": {"mediaType": "application/json", "openAPIDocKey": "200"}}},
            "sqlVerbs": {"select": [{"$ref": reference}]},
        }
        path.write_text(json.dumps(doc))
        auth = ["--auth", json.dumps({"widgets": {"type": "bearer", "credentialsenvvar": "ROBOT_IAC_FIXTURE_TOKEN"}})]
        self.env["ROBOT_IAC_FIXTURE_TOKEN"] = "recursive-fixture"
        return auth

    def profile_recursive_provider(self, sql):
        from robot.api import logger

        flags = self.flags + self.install_recursive_provider() + ["--output", "jsonl"]
        for pages in (16, 256):
            for materialize in ("false", "true"):
                query = f"SET recursive_materialize = {materialize}; " + sql.replace("PROFILE_ROOT", f"profile-{pages}-0")
                self.recursive_calls.clear()
                with tempfile.NamedTemporaryFile(mode="w+") as profile:
                    result = subprocess.run(
                        ["time", "-f", "%M", "-o", profile.name] + self.prefix + ["exec", query] + flags,
                        stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True,
                        env=self.env, timeout=60,
                    )
                    assert result.returncode == 0, result.stderr
                    peak_kib = int(profile.read().strip())
                assert peak_kib > 0, peak_kib
                assert self.recursive_calls == [f"profile-{pages}-{i}" for i in range(pages + 1)], self.recursive_calls
                logger.info(f"pages={pages} materialize={materialize} peak RSS={peak_kib} KiB")

    def recursive_provider_cte(self, sql):
        self.recursive_calls.clear()
        auth = self.install_recursive_provider()
        result = json.loads(self.run_sql(sql, [], auth).stdout)
        assert sorted(row["id"] for row in result) == ["a", "b", "c", "root"], result
        assert sorted(self.recursive_calls) == ["a", "b", "c", "root"], self.recursive_calls

    def recursive_provider_walks_chain(self, sql, *extra_flags):
        self.recursive_calls.clear()
        result = json.loads(self.run_sql(sql, [], self.install_recursive_provider() + list(extra_flags)).stdout)
        assert sorted(row["id"] for row in result) == [f"chain-8-{i}" for i in range(1, 9)], result
        assert self.recursive_calls == [f"chain-8-{i}" for i in range(9)], self.recursive_calls

    def recursive_provider_stops_at_request_limit(self, sql, limit):
        self.recursive_calls.clear()
        flags = self.install_recursive_provider() + ["--execution.recursive.maxRequests", str(limit)]
        result = subprocess.run(self.prefix + ["exec", sql] + self.flags + flags, text=True, capture_output=True, timeout=30, env=self.env)
        assert f"recursive request limit {limit} exceeded" in result.stderr, (result.stdout, result.stderr)
        assert self.recursive_calls == [f"chain-8-{i}" for i in range(int(limit))], self.recursive_calls

    def recursive_provider_rows_stream(self, sql):
        auth = self.install_recursive_provider()
        flags = self.flags + auth + ["--output", "jsonl"]
        first_row = threading.Event()
        self.recursive_output_gate = first_row
        rows = []
        try:
            with tempfile.TemporaryFile(mode="w+") as errors, subprocess.Popen(
                self.prefix + ["exec", sql] + flags, stdout=subprocess.PIPE, stderr=errors,
                text=True, env=self.env,
            ) as process:
                def read_rows():
                    for line in process.stdout:
                        row = json.loads(line)
                        rows.append(row["id"])
                        if row["id"] in ("a", "b"):
                            first_row.set()

                reader = threading.Thread(target=read_rows)
                reader.start()
                try:
                    status = process.wait(timeout=25)
                finally:
                    if process.poll() is None:
                        process.kill()
                    reader.join()
                errors.seek(0)
                assert status == 0, errors.read()
        finally:
            self.recursive_output_gate = None
        assert sorted(rows) == ["a", "b", "c", "root"], rows

    def union_all_emits_while_another_branch_waits(self, sql):
        binding = self.setting("providers.union_test", {
            "provider": "widgets", "tenancy": "union-test",
            "auth": {"type": "bearer", "credentials": "union-token"},
        })
        ready = threading.Event()
        self.union_output_gate = ready
        rows = []
        try:
            with tempfile.TemporaryFile(mode="w+") as errors, subprocess.Popen(
                self.prefix + ["exec", binding + sql] + self.flags + ["--output", "jsonl"],
                stdout=subprocess.PIPE, stderr=errors, text=True, env=self.env,
            ) as process:
                def read_rows():
                    for line in process.stdout:
                        row = json.loads(line)
                        rows.append(row)
                        if row == {"name": "union-fast"}:
                            ready.set()

                reader = threading.Thread(target=read_rows)
                reader.start()
                try:
                    status = process.wait(timeout=20)
                finally:
                    if process.poll() is None:
                        process.kill()
                    reader.join()
                errors.seek(0)
                assert status == 0, errors.read()
        finally:
            self.union_output_gate = None
        assert rows == [{"name": "union-fast"}, {"name": "union-slow"}], rows

    def union_fetches_concurrently_and_deduplicates(self, sql):
        binding = self.setting("providers.union_test", {
            "provider": "widgets", "tenancy": "union-test",
            "auth": {"type": "bearer", "credentials": "union-token"},
        })
        before = len(self.calls)
        self.concurrent_gate = threading.Barrier(2)
        try:
            result = subprocess.run(self.prefix + ["exec", binding + sql] + self.flags,
                                    text=True, capture_output=True, timeout=20, env=self.env)
        finally:
            self.concurrent_gate = None
        assert result.returncode == 0, result.stderr
        rows = json.loads(result.stdout)
        assert len(rows) == 1 and int(rows[0]["count"]) == 42, rows
        assert sorted(self.calls[before:]) == [("Bearer union-token", "east"), ("Bearer union-token", "west")]

    def nested_union_respects_one_branch_slot(self, sql):
        config = self.root / "union.properties"
        config.write_text("union.concurrency.limit=1\n")
        result = subprocess.run(self.prefix + ["exec", sql, "--configfile", str(config)] + self.flags,
                                text=True, capture_output=True, timeout=20, env=self.env)
        assert result.returncode == 0, result.stderr
        assert [int(row["n"]) for row in json.loads(result.stdout)] == [1, 2, 3], result.stdout

    def multiple_recursive_ctes_feed_union(self, sql):
        rows = json.loads(self.run_sql(sql, []).stdout)
        assert sorted(int(row["n"]) for row in rows) == [1, 2, 11, 12], rows

    def recursive_option_round_trips(self, sql):
        result = self.run_sql(sql, []).stdout
        decoder = json.JSONDecoder()
        flags = []
        while result.strip():
            rows, index = decoder.raw_decode(result.lstrip())
            flags.extend(str(row["enabled"]).lower() for row in rows)
            result = result.lstrip()[index:]
        assert flags in (["false", "true", "false"], ["0", "1", "0"]), flags

    def install_iac_widget_fixture(self):
        path = self.root / "registry/src/widgets/v00.00.00000/services/things.yaml"
        doc = json.loads(path.read_text())
        widget = {"type": "object", "properties": {"id": {"type": "string"}, "color": {"type": "string"},
                                                       "parent": {"type": "string"}, "peer": {"type": "string"}}}
        def media(schema):
            return {"content": {"application/json": {"schema": schema}}}
        doc["paths"]["/iac-widget"] = {
            "get": {"operationId": "read_iac_widget",
                    "parameters": [{"name": "id", "in": "query", "required": True, "schema": {"type": "string"}}],
                    "responses": {"200": media({"type": "array", "items": widget})}},
            "delete": {"operationId": "delete_iac_widget",
                       "parameters": [{"name": "id", "in": "query", "required": True, "schema": {"type": "string"}}],
                       "responses": {"200": media(widget)}},
            "post": {"operationId": "create_iac_widget", "requestBody": media(widget),
                     "responses": {"200": media(widget)}},
        }
        resource = "iac_widget"
        methods = {"find": "get", "create": "post", "remove": "delete"}
        prefix = "#/components/x-stackQL-resources/" + resource + "/methods/"
        doc["components"]["x-stackQL-resources"][resource] = {
            "id": "widgets.things." + resource, "name": resource,
            "methods": {name: {"operation": {"$ref": "#/paths/~1iac-widget/" + verb},
                               "response": {"mediaType": "application/json", "openAPIDocKey": "200"}}
                        for name, verb in methods.items()},
            "sqlVerbs": {"select": [{"$ref": prefix + "find"}], "insert": [{"$ref": prefix + "create"}],
                         "delete": [{"$ref": prefix + "remove"}]},
        }
        path.write_text(json.dumps(doc))
        self.env["ROBOT_IAC_FIXTURE_TOKEN"] = "iac-fixture-token"
        return ["--auth", json.dumps({"widgets": {"type": "bearer", "credentialsenvvar": "ROBOT_IAC_FIXTURE_TOKEN"}})]

    def iac_insert_prunes_omitted_resources(self, expand, shrink):
        auth = self.install_iac_widget_fixture()
        self.iac_calls.clear()
        self.iac_widgets.clear()
        self.run_sql(expand, [], auth)
        assert sorted(widget["color"] for widget in self.iac_widgets.values()) == ["drop", "keep"]
        result = json.loads(self.run_sql(shrink, [], auth).stdout)
        assert {row["status"] for row in result} == {"applied", "destroyed"}, result
        assert self.iac_calls.count("delete") == 1, self.iac_calls
        assert [widget["color"] for widget in self.iac_widgets.values()] == ["keep"]

    def iac_plan_select_insert_round_trip(self, preview_sql, apply_sql, describe_sql, methods_sql):
        auth = self.install_iac_widget_fixture()
        description = json.loads(self.run_sql(describe_sql, []).stdout)
        assert {row["name"] for row in description} == {"resource_key", "action", "reason", "depends_on", "change_set"}, description
        methods = json.loads(self.run_sql(methods_sql, []).stdout)
        assert {row["SQLVerb"] for row in methods} == {"SELECT", "INSERT"}, methods
        # Exercise the same JSON escaping on every platform.
        color = r"fixture\blue"
        escaped_color = json.dumps(color)[1:-1].replace("\\", "\\\\")
        preview_sql = preview_sql.replace("COLOR_PLACEHOLDER", escaped_color)
        preview = json.loads(self.run_sql(preview_sql, [], auth).stdout)
        assert preview[0]["action"] == "create" and preview[0]["resource_key"] == "widget", preview
        assert self.iac_calls == [], self.iac_calls
        ledger = self.root / "app/iac/ledger/robot-plan"
        assert not ledger.exists(), ledger
        artifact = preview[0]["change_set"]
        assert json.loads(artifact)["version"] == 1, artifact
        assert json.loads(artifact)["desired"][0]["desired"]["color"] == color, artifact
        # The StackQL SQL lexer interprets backslashes in string literals.
        # Preserve the JSON escapes in Windows paths and in desired values.
        escaped_artifact = artifact.replace("\\", "\\\\").replace("'", "''")
        apply_sql = apply_sql.replace("CHANGE_SET_PLACEHOLDER", escaped_artifact)
        applied = json.loads(self.run_sql(apply_sql, [], auth).stdout)
        assert applied[0]["status"] == "applied", applied
        assert self.iac_calls == ["create"], self.iac_calls
        now = json.loads(self.run_sql(preview_sql, [], auth).stdout)
        assert now[0]["action"] == "no-op", now
        assert self.iac_calls == ["create", "read"], self.iac_calls
        stale = subprocess.run(self.prefix + ["exec", apply_sql] + self.flags + auth,
                               text=True, capture_output=True, timeout=30, env=self.env)
        assert stale.returncode != 0 and "stale" in stale.stderr, stale.stderr
        assert self.iac_calls == ["create", "read", "read"], self.iac_calls

    def iac_plan_checks_dependency_tree(self, sql):
        auth = self.install_iac_widget_fixture()
        # Consumers precede their producers in the spec. The root fans out, join
        # takes both branch identities, and a second root feeds a separate leaf.
        dependencies = {
            "final": ["join", "side-leaf"],
            "join": ["left", "right"],
            "right": ["root"],
            "side-leaf": ["side-root"],
            "left": ["root"],
            "side-root": [],
            "root": [],
        }
        resources = [
            {"key": key, "provider": "widgets", "address": "things.iac_widget",
             "identity": "id", "addressed_by": "id", "desired": {"color": key},
             "inbound": [{"from": parent, "as": name}
                         for parent, name in zip(parents, ["parent", "peer"])]}
            for key, parents in dependencies.items()
        ]
        before = list(self.iac_calls)
        sql = sql.replace("RESOURCES_PLACEHOLDER", json.dumps(resources))
        rows = json.loads(self.run_sql(sql, [], auth).stdout)
        assert len(rows) == len(dependencies), rows
        expected = {key: ("unknown" if parents else "create", sorted(parents))
                    for key, parents in dependencies.items()}
        actual = {row["resource_key"]: (row["action"], json.loads(row["depends_on"])) for row in rows}
        assert actual == expected, rows
        artifacts = {row["change_set"] for row in rows}
        assert len(artifacts) == 1, rows
        artifact = json.loads(artifacts.pop())
        assert {change["key"]: (change["action"], change.get("depends_on", []))
                for change in artifact["changes"]} == expected, artifact
        assert self.iac_calls == before, self.iac_calls
        assert not (self.root / "app/iac/ledger/robot-plan-dependencies").exists()

    def ledger_query_is_read_only_and_collection_scoped(self):
        import base64
        def encoded(value):
            return base64.b64encode(value.encode()).decode()
        state = self.root / "app/iac/ledger-read-only"
        root = state / "ledger"
        for collection in ["demo", "demo-other"]:
            directory = root / collection
            directory.mkdir(parents=True, exist_ok=True)
            (directory / "vm.v1.json").write_text(json.dumps({"phase": 1, "identity": encoded("i-ledger-test"), "about": encoded(json.dumps({"provider":"aws","address":"ec2.web_instance","params":{"secret":"hidden"}}))}))
        before = {str(p.relative_to(root)): p.read_bytes() for p in root.rglob("*") if p.is_file()}
        result = self.run_sql(
            "SELECT * FROM stackql_preview.iac.ledger "
            "WHERE state = 'ledger-read-only' AND collection = 'demo' AND resource_key = 'vm';", [])
        assert "i-ledger-test" in result.stdout and 'live' in result.stdout, result.stdout
        assert "demo-other" not in result.stdout and "hidden" not in result.stdout, result.stdout
        after = {str(p.relative_to(root)): p.read_bytes() for p in root.rglob("*") if p.is_file()}
        assert before == after, "ledger changed during inspection"
        assert not (state / "journal").exists(), "reader created a journal"

    def recover_verified_absent_create_without_provider_calls(self):
        import base64
        root = self.root / "app/iac/ledger/recover-test"
        root.mkdir(parents=True, exist_ok=True)
        record = {"phase":0,"proposed":base64.b64encode(b"{}").decode()}
        (root / "pending.v1.json").write_text(json.dumps(record))
        sql = "UPDATE stackql_preview.iac.recover SET outcome = 'absent' WHERE collection = 'recover-test' AND resource_key = 'pending' AND version = '1' RETURNING *;"
        result = self.run_sql(sql, [])
        assert 'recovered_absent' in result.stdout, result.stdout
        assert json.loads((root / 'pending.v2.json').read_text())['tombstone'], "recovery did not clear verified absent create"
        evidence = [json.loads(line) for path in (self.root / 'app/iac/journal').glob('*.diagnostics.jsonl') for line in path.read_text().splitlines()]
        assert any(row.get('diagnostic', {}).get('event') == 'recovery_assertion' for row in evidence), 'recovery decision not durable'

    def provider_view_declared_inputs_override_placeholders(self):
        version = self.root / "registry/src/widgets/v00.00.00000"
        provider = json.loads((version / "provider.yaml").read_text())
        provider["providerServices"]["views"] = {"id": "views:v00.00.00000", "name": "views", "preferred": True,
            "service": {"$ref": "widgets/v00.00.00000/services/views.yaml"}}
        (version / "provider.yaml").write_text(json.dumps(provider))
        response = {"type": "object", "properties": {"ResourceDescription": {"type": "object", "properties": {
            "Identifier": {"type": "string"}, "Properties": {"type": "string"}}}}}
        projection = "SELECT region, Identifier, {extract} AS bucket_name FROM widgets.views.resources "
        projection += "WHERE TypeName = 'Example::Bucket' AND Identifier = '<BucketName>' AND region = 'default-region'"
        view = {"predicate": 'sqlDialect == "sqlite3" && requiredParams == [ Identifier ]',
            "ddl": projection.format(extract="JSON_EXTRACT(Properties, '$.BucketName')"),
            "fallback": {"predicate": 'sqlDialect == "postgres" && requiredParams == [ Identifier ]',
                "ddl": projection.format(extract="json_extract_path_text(Properties, 'BucketName')")}}
        doc = {"openapi": "3.0.0", "servers": [{"url": "https://example.test"}], "paths": {"/resource": {"post": {
            "parameters": [{"name": "region", "in": "query", "required": True, "schema": {"type": "string"}}],
            "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {
                "TypeName": {"type": "string"}, "Identifier": {"type": "string"}}}}}},
            "responses": {"200": {"content": {"application/json": {"schema": response}}}}}}},
            "components": {"x-stackQL-resources": {
                "resources": {"methods": {"get": {"operation": {"$ref": "#/paths/~1resource/post"},
                    "request": {"mediaType": "application/json"},
                    "response": {"mediaType": "application/json", "objectKey": "$.ResourceDescription"}}},
                    "sqlVerbs": {"select": [{"$ref": "#/components/x-stackQL-resources/resources/methods/get"}]}},
                "buckets": {"methods": {}, "config": {"views": {"select": view}}}}}}
        (version / "services/views.yaml").write_text(json.dumps(doc))
        prefix = self.setting("auth.widgets", {"type": "null_auth"})
        before = len(self.view_calls)
        result = self.run_sql(prefix + "SELECT count(*) AS count FROM widgets.views.buckets "
            "WHERE region = 'east' AND Identifier = 'caller-bucket';", [])
        assert json.loads(result.stdout) == [{"count": "1"}], result.stdout
        assert self.view_calls[before:] == [({"TypeName": "Example::Bucket", "Identifier": "caller-bucket"}, "east")], self.view_calls
        before = len(self.view_calls)
        result = self.run_sql(prefix + "SELECT b.bucket_name FROM widgets.views.buckets b "
            "WHERE b.region = 'west' AND b.Identifier = 'quoted''bucket';", [])
        assert json.loads(result.stdout) == [{"bucket_name": "quoted'bucket"}], result.stdout
        assert self.view_calls[before:] == [({"TypeName": "Example::Bucket", "Identifier": "quoted'bucket"}, "west")], self.view_calls


if __name__ == "__main__":
    fixture = ProviderSessionLibrary()
    fixture.prepare_session_provider(sys.argv[1])
    try:
        auth = fixture.install_recursive_provider()
        command = ["command", "time", "-v"] + fixture.prefix + fixture.flags + auth + ["--output", "jsonl", "exec"]
        print("ROBOT_IAC_FIXTURE_TOKEN=recursive-fixture " + shlex.join(command) + ' "$(cat query.sql)" > /dev/null', flush=True)
        threading.Event().wait()
    except KeyboardInterrupt:
        pass
    finally:
        fixture.stop_session_provider()
