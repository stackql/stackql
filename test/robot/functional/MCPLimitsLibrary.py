"""Real-binary MCP limits with an isolated registry and gated loopback provider."""
import concurrent.futures
import contextlib
import json
import os
import queue
import select
import shutil
import socket
import subprocess
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit
from urllib.request import Request, urlopen


class _StdioClient:
    def __init__(self, process):
        self.process = process
        self.lock = threading.Lock()
        self.pending = {}
        self.identifier = 0
        self.reader = threading.Thread(target=self._read, daemon=True)
        self.reader.start()

    def _read(self):
        try:
            for line in self.process.stdout:
                message = json.loads(line)
                with self.lock:
                    target = self.pending.get(message.get("id"))
                if target is not None:
                    target.put(message)
        finally:
            with self.lock:
                for target in self.pending.values():
                    target.put({"error": "stdio process closed before replying"})

    def call(self, method, params=None, notification=False):
        with self.lock:
            self.identifier += 1
            identifier = self.identifier
            target = queue.Queue()
            message = {"jsonrpc": "2.0", "method": method, "params": params or {}}
            if not notification:
                message["id"] = identifier
                self.pending[identifier] = target
            self.process.stdin.write((json.dumps(message) + "\n").encode())
            self.process.stdin.flush()
        if notification:
            return {}
        try:
            return target.get(timeout=15)
        finally:
            with self.lock:
                self.pending.pop(identifier, None)


class _HTTPClient:
    def __init__(self, endpoint, token):
        self.endpoint = endpoint
        self.token = token
        self.session = ""
        self.identifier = 0
        self.lock = threading.Lock()

    def call(self, method, params=None, notification=False):
        with self.lock:
            self.identifier += 1
            identifier = self.identifier
        message = {"jsonrpc": "2.0", "method": method, "params": params or {}}
        if not notification:
            message["id"] = identifier
        headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
                   "Authorization": "Bearer " + self.token}
        if self.session:
            headers["Mcp-Session-Id"] = self.session
        request = Request(self.endpoint, json.dumps(message).encode(), headers)
        with urlopen(request, timeout=15) as response:
            self.session = response.headers.get("Mcp-Session-Id", self.session)
            raw = response.read().decode()
            if notification:
                return {}
            if response.headers.get_content_type() == "application/json":
                return json.loads(raw)
            for line in raw.splitlines():
                if line.startswith("data:"):
                    message = json.loads(line[5:].strip())
                    if message.get("id") == identifier:
                        return message
        raise AssertionError("HTTP MCP response did not contain the requested JSON-RPC result: " + raw)


class MCPLimitsLibrary:
    ROBOT_LIBRARY_SCOPE = "SUITE"

    def prepare_mcp_limits(self, binary):
        candidate = Path(binary).resolve()
        if os.name == "nt" and candidate.with_suffix(".exe").is_file():
            candidate = candidate.with_suffix(".exe")
        assert candidate.is_file(), "Build StackQL first, or set STACKQL_EXE to a freshly built binary"
        self.binary = str(candidate)
        self.root = Path("build") / (".mcp-limits-" + uuid.uuid4().hex)
        self.root.mkdir(parents=True)
        self.root = self.root.resolve()
        self.condition = threading.Condition()
        self.calls = []
        self.cancelled = []
        self.paged = None
        self.release = threading.Event()
        self.closing = threading.Event()
        owner = self

        class API(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                query = parse_qs(urlsplit(self.path).query)
                region = query.get("region", [""])[0]
                first_of_two = region == owner.paged and "page" not in query
                with owner.condition:
                    owner.calls.append(region)
                    owner.condition.notify_all()
                deadline = time.monotonic() + 12
                while not first_of_two and not owner.release.is_set() and not owner.closing.is_set():
                    readable, _, _ = select.select([self.connection], [], [], 0.02)
                    if readable and not self.connection.recv(1, socket.MSG_PEEK):
                        with owner.condition:
                            owner.cancelled.append(region)
                            owner.condition.notify_all()
                        return
                    if time.monotonic() > deadline:
                        return
                if region == "multi-5":
                    payload = json.dumps([{"id": f"item-{i}"} for i in range(1, 6)]).encode()
                else:
                    payload = json.dumps([{"id": region}]).encode()
                try:
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(payload)))
                    if first_of_two:
                        self.send_header("Link", f'<{endpoint}/items?region={owner.paged}&page=2>; rel="next"')
                    self.end_headers()
                    self.wfile.write(payload)
                except (BrokenPipeError, ConnectionResetError):
                    pass

        self.provider = ThreadingHTTPServer(("127.0.0.1", 0), API)
        self.provider.daemon_threads = True
        self.worker = threading.Thread(target=self.provider.serve_forever, daemon=True)
        self.worker.start()
        endpoint = "http://127.0.0.1:" + str(self.provider.server_port)
        registry = self.root / "registry"
        version = registry / "src" / "mcp_limits" / "v00.00.00000"
        (version / "services").mkdir(parents=True)
        provider = {"id": "mcp_limits", "name": "mcp_limits", "version": "v00.00.00000",
                    "providerServices": {
                        "testing": {"id": "testing:v00.00.00000", "name": "testing",
                                    "preferred": True, "service": {"$ref": "mcp_limits/v00.00.00000/services/testing.yaml"}},
                        "secondary": {"id": "secondary:v00.00.00000", "name": "secondary",
                                      "preferred": True, "service": {"$ref": "mcp_limits/v00.00.00000/services/testing.yaml"}}},
                    "config": {"auth": {"type": "null_auth"}}}
        doc = {"openapi": "3.0.0", "info": {"title": "testing", "version": "v1"},
               "servers": [{"url": endpoint}], "paths": {
                   "/items": {
                       "get": {
                           "operationId": "list_items",
                           "parameters": [{"name": "region", "in": "query", "required": True, "schema": {"type": "string"}}],
                           "responses": {"200": {"content": {"application/json": {"schema": {
                               "type": "array", "items": {"type": "object", "properties": {"id": {"type": "string"}}}}}}}}},
                       "delete": {
                           "operationId": "delete_item",
                           "parameters": [{"name": "region", "in": "query", "required": True, "schema": {"type": "string"}}],
                           "responses": {"200": {"content": {"application/json": {"schema": {"type": "object"}}}}}}}},
               "x-stackQL-config": {"pagination": {"requestToken": {"key": "page", "location": "query"},
                                                   "responseToken": {"key": "Link", "location": "header"}}},
               "components": {"x-stackQL-resources": {
                   "items": {
                       "id": "mcp_limits.testing.items", "name": "items",
                       "methods": {
                           "list": {"operation": {"$ref": "#/paths/~1items/get"},
                                    "response": {"mediaType": "application/json", "openAPIDocKey": "200"}},
                           "remove": {"operation": {"$ref": "#/paths/~1items/delete"},
                                      "response": {"mediaType": "application/json", "openAPIDocKey": "200"}}},
                       "sqlVerbs": {"select": [{"$ref": "#/components/x-stackQL-resources/items/methods/list"}],
                                    "delete": [{"$ref": "#/components/x-stackQL-resources/items/methods/remove"}]}},
                   "other_items": {
                       "id": "mcp_limits.testing.other_items", "name": "other_items",
                       "methods": {"list": {"operation": {"$ref": "#/paths/~1items/get"},
                                            "response": {"mediaType": "application/json", "openAPIDocKey": "200"}}},
                       "sqlVerbs": {"select": [{"$ref": "#/components/x-stackQL-resources/other_items/methods/list"}]}}}}}
        (version / "provider.yaml").write_text(json.dumps(provider), encoding="utf-8")
        (version / "services" / "testing.yaml").write_text(json.dumps(doc), encoding="utf-8")
        self.registry = json.dumps({"localDocRoot": str(registry), "verifyConfig": {"nopVerify": True}})

    def stop_mcp_limits(self):
        if hasattr(self, "closing"):
            self.closing.set()
            self.release.set()
        if hasattr(self, "provider"):
            self.provider.shutdown()
            self.provider.server_close()
            self.worker.join(timeout=5)
        if hasattr(self, "root"):
            for attempt in range(50):
                try:
                    shutil.rmtree(self.root)
                    break
                except PermissionError:
                    if os.name != "nt" or attempt == 49:
                        raise
                    time.sleep(0.1)

    @contextlib.contextmanager
    def _server(self, transport, concurrent, timeout, extra_env=None):
        run = self.root / uuid.uuid4().hex
        run.mkdir()
        token = uuid.uuid4().hex
        server = {"transport": transport, "mode": "read_only", "audit": {"disabled": True},
                  "max_concurrent_requests": concurrent, "request_timeout": timeout}
        if transport == "http":
            with socket.socket() as reservation:
                reservation.bind(("127.0.0.1", 0))
                address = "127.0.0.1:" + str(reservation.getsockname()[1])
            server.update(address=address, auth_token_env_var="STACKQL_MCP_LIMITS_TOKEN")
        env = dict(os.environ, GOMAXPROCS="2", STACKQL_MCP_LIMITS_TOKEN=token, **(extra_env or {}))
        command = [self.binary, "mcp", "--mcp.server.type=" + transport,
                   "--mcp.config", json.dumps({"server": server, "enabled_tools": [
                       "server_info", "run_select_query", "list_services", "list_resources", "list_methods"]}),
                   "--approot", str(run / "app"), "--registry", self.registry,
                   "--auth", json.dumps({"mcp_limits": {"type": "null_auth"}}),
                   "--sqlBackend", json.dumps({"dsn": str(run / "staging.db")})]
        process = subprocess.Popen(command, cwd=run, env=env, stdin=subprocess.PIPE,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        diagnostics = []
        stderr = threading.Thread(target=lambda: diagnostics.extend(
            line.decode(errors="replace") for line in process.stderr), daemon=True)
        stderr.start()
        try:
            if transport == "stdio":
                client = _StdioClient(process)
            else:
                threading.Thread(target=lambda: process.stdout.read(), daemon=True).start()
                client = _HTTPClient("http://" + address, token)
                deadline = time.monotonic() + 10
                while True:
                    try:
                        with socket.create_connection(tuple([address.split(":")[0], int(address.split(":")[1])]), timeout=0.2):
                            break
                    except OSError:
                        assert process.poll() is None, "".join(diagnostics)
                        assert time.monotonic() < deadline, "HTTP listener did not start: " + "".join(diagnostics)
                        time.sleep(0.02)
            initialized = client.call("initialize", {
                "protocolVersion": "2025-06-18", "capabilities": {},
                "clientInfo": {"name": "mcp-limits-robot", "version": "1"}})
            assert "result" in initialized, initialized
            client.call("notifications/initialized", notification=True)
            yield client
        finally:
            self.release.set()
            if process.stdin and not process.stdin.closed:
                process.stdin.close()
            try:
                process.wait(timeout=3)
            except subprocess.TimeoutExpired:
                process.terminate()
                try:
                    process.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=3)
            stderr.join(timeout=3)
            for stream in (process.stdout, process.stderr):
                stream.close()

    def _wait_for(self, predicate, message):
        with self.condition:
            assert self.condition.wait_for(predicate, timeout=5), message + ": " + repr(self.calls)

    @staticmethod
    def _query(client, region):
        return client.call("tools/call", {"name": "run_select_query", "arguments": {
            "sql": "SELECT id FROM mcp_limits.testing.items WHERE region = '" + region + "';", "format": "json"}})

    @staticmethod
    def _success(response, region):
        assert "error" not in response and not response.get("result", {}).get("isError"), response
        assert region in json.dumps(response["result"]), response

    def configured_concurrency_bounds_provider_requests(self, transport):
        for limit in (1, 2):
            self.release.clear()
            first, second = (uuid.uuid4().hex for _ in range(2))
            with self._server(transport, limit, "10s") as client:
                with concurrent.futures.ThreadPoolExecutor(max_workers=2) as executor:
                    holder = executor.submit(self._query, client, first)
                    self._wait_for(lambda: first in self.calls, "first call did not reach provider")
                    queued = executor.submit(self._query, client, second)
                    try:
                        if limit == 1:
                            with self.condition:
                                assert not self.condition.wait_for(lambda: second in self.calls, timeout=0.3), (
                                    "max_concurrent_requests=1 admitted two blocked provider calls", self.calls)
                        else:
                            self._wait_for(lambda: second in self.calls, "max_concurrent_requests=2 did not admit both calls")
                        info = client.call("tools/call", {"name": "server_info"})
                        assert "error" not in info and not info["result"].get("isError"), info
                    finally:
                        self.release.set()
                    self._success(holder.result(timeout=12), first)
                    self._success(queued.result(timeout=12), second)

    def configured_deadline_cancels_provider_and_session_survives(self, transport):
        self.release.clear()
        slow, followup = (uuid.uuid4().hex for _ in range(2))
        with self._server(transport, 1, "1s") as client:
            with concurrent.futures.ThreadPoolExecutor(max_workers=1) as executor:
                started = time.monotonic()
                pending = executor.submit(self._query, client, slow)
                self._wait_for(lambda: slow in self.calls, "deadline call did not reach provider")
                response = pending.result(timeout=4)
            assert time.monotonic() - started < 4, "request_timeout did not bound the provider call"
            assert response.get("result", {}).get("isError"), response
            assert "server.request_timeout" in json.dumps(response), response
            self._wait_for(lambda: slow in self.cancelled, "deadline did not cancel the provider HTTP connection")
            self.release.set()
            self._success(self._query(client, followup), followup)
            assert "result" in client.call("ping"), "session died after the timeout"

    def deadline_mid_read_is_not_a_partial_result(self, transport):
        self.release.clear()
        self.paged = uuid.uuid4().hex
        with self._server(transport, 1, "1s") as client:
            response = self._query(client, self.paged)
            assert self.calls.count(self.paged) == 2, "the deadline did not fall on the second page: " + repr(self.calls)
            assert response.get("result", {}).get("isError"), response
            assert "server.request_timeout" in json.dumps(response), response

    @staticmethod
    def _extract_rows(response):
        assert "error" not in response and not response.get("result", {}).get("isError"), response
        result = response["result"]
        if "structuredContent" in result and isinstance(result["structuredContent"], dict):
            rows = result["structuredContent"].get("rows")
            if isinstance(rows, list):
                return rows
        for item in result.get("content", []):
            if item.get("type") == "text":
                parsed = json.loads(item["text"])
                if isinstance(parsed, dict) and isinstance(parsed.get("rows"), list):
                    return parsed["rows"]
                if isinstance(parsed, list):
                    return parsed
        raise AssertionError("MCP response did not contain rows: " + repr(response))

    def row_limit_truncates_query_and_hierarchy_results(self, transport):
        self.release.set()
        with self._server(transport, 1, "10s") as client:
            all_rows = self._extract_rows(client.call("tools/call", {
                "name": "run_select_query",
                "arguments": {
                    "sql": "SELECT id FROM mcp_limits.testing.items WHERE region = 'multi-5';",
                    "format": "json"}}))
            assert len(all_rows) == 5, f"expected 5 unlimited rows, got {len(all_rows)}: {all_rows}"

            limited_rows = self._extract_rows(client.call("tools/call", {
                "name": "run_select_query",
                "arguments": {
                    "sql": "SELECT id FROM mcp_limits.testing.items WHERE region = 'multi-5';",
                    "format": "json",
                    "row_limit": 2}}))
            assert len(limited_rows) == 2, f"expected 2 limited rows, got {len(limited_rows)}: {limited_rows}"

            for tool_name, base_args in (
                ("list_services", {"provider": "mcp_limits", "format": "json"}),
                ("list_resources", {"provider": "mcp_limits", "service": "testing", "format": "json"}),
                ("list_methods", {"provider": "mcp_limits", "service": "testing", "resource": "items", "format": "json"}),
            ):
                full = self._extract_rows(client.call("tools/call", {"name": tool_name, "arguments": base_args}))
                assert len(full) >= 2, f"{tool_name} expected >=2 rows without row_limit, got {len(full)}: {full}"
                capped = self._extract_rows(client.call("tools/call", {
                    "name": tool_name,
                    "arguments": dict(base_args, row_limit=1)}))
                assert len(capped) == 1, f"{tool_name} expected 1 row with row_limit=1, got {len(capped)}: {capped}"

    def request_panic_is_contained(self, transport):
        self.release.set()
        marker = "fault-" + uuid.uuid4().hex
        followup = uuid.uuid4().hex
        with self._server(transport, 1, "10s", {"STACKQL_TEST_FAULT_PANIC": marker}) as client:
            for _ in range(2):
                response = self._query(client, marker)
                assert response.get("result", {}).get("isError") or "error" in response, response
                text = json.dumps(response)
                assert "internal error" in text, response
                assert "goroutine" not in text and ".go:" not in text, "panic detail leaked to client: " + text
            self._success(self._query(client, followup), followup)
            assert "result" in client.call("ping"), "session died after a contained panic"

    @contextlib.contextmanager
    def _pgwire(self, extra_flags=(), extra_env=None):
        import psycopg
        run = self.root / uuid.uuid4().hex
        run.mkdir()
        with socket.socket() as reservation:
            reservation.bind(("127.0.0.1", 0))
            port = reservation.getsockname()[1]
        command = [self.binary, "srv", "--pgsrv.address=127.0.0.1", "--pgsrv.port=" + str(port),
                   "--approot", str(run / "app"), "--registry", self.registry,
                   "--auth", json.dumps({"mcp_limits": {"type": "null_auth"}}),
                   "--sqlBackend", json.dumps({"dsn": str(run / "staging.db")})] + list(extra_flags)
        log = open(run / "server.log", "w")
        process = subprocess.Popen(command, cwd=run, env=dict(os.environ, **(extra_env or {})),
                                   stdout=log, stderr=log)

        def connect():
            deadline = time.monotonic() + 15
            while True:
                try:
                    return psycopg.connect(host="127.0.0.1", port=port, user="stackql", dbname="stackql",
                                           sslmode="disable", autocommit=True, connect_timeout=2)
                except psycopg.OperationalError:
                    if process.poll() is not None or time.monotonic() > deadline:
                        log.flush()
                        raise AssertionError((run / "server.log").read_text())
                    time.sleep(0.1)
        try:
            yield connect, process, port
            assert process.poll() is None, "server exited: " + (run / "server.log").read_text()
        finally:
            self.release.set()
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=10)
            log.close()

    def _pg_select(self, connection, region):
        rows = connection.execute("SELECT id FROM mcp_limits.testing.items WHERE region = '" + region + "';").fetchall()
        assert rows == [(region,)], rows

    def pgwire_connection_cap_is_enforced(self):
        import psycopg
        self.release.set()
        with self._pgwire(["--pgsrv.maxconnections=1"]) as (connect, process, port):
            first = connect()
            try:
                try:
                    psycopg.connect(host="127.0.0.1", port=port, user="stackql", dbname="stackql",
                                    sslmode="disable", autocommit=True, connect_timeout=5).close()
                    raise AssertionError("a connection over the cap was accepted")
                except psycopg.OperationalError as error:
                    assert "53300" in str(error) or "too many" in str(error).lower(), str(error)
                self._pg_select(first, uuid.uuid4().hex)
            finally:
                first.close()
            deadline = time.monotonic() + 10
            while True:
                try:
                    fresh = psycopg.connect(host="127.0.0.1", port=port, user="stackql", dbname="stackql",
                                            sslmode="disable", autocommit=True, connect_timeout=5)
                    break
                except psycopg.OperationalError:
                    if time.monotonic() > deadline:
                        raise
                    time.sleep(0.1)
            try:
                self._pg_select(fresh, uuid.uuid4().hex)
            finally:
                fresh.close()

    def pgwire_statement_timeout_cancels_only_the_statement(self):
        import psycopg
        self.release.set()
        with self._pgwire(["--pgsrv.statementtimeout=1s"]) as (connect, process, _):
            connection = connect()
            try:
                started = time.monotonic()
                try:
                    connection.execute("SLEEP 20000;")
                    raise AssertionError("a statement over the timeout completed")
                except psycopg.Error as error:
                    assert error.sqlstate == "57014", (error.sqlstate, str(error))
                elapsed = time.monotonic() - started
                assert elapsed < 10, f"statement timeout took {elapsed:.1f}s"
                self._pg_select(connection, uuid.uuid4().hex)
            finally:
                connection.close()

    def pgwire_debug_notices_are_not_replayed(self):
        self.release.set()
        with self._pgwire(["--pgsrv.debug.enable", "--http.log.enabled"]) as (connect, process, _):
            connection = connect()
            notices = []
            connection.add_notice_handler(lambda diag: notices.append(diag.message_detail or ""))
            try:
                regions = [uuid.uuid4().hex for _ in range(3)]
                for region in regions:
                    notices.clear()
                    self._pg_select(connection, region)
                    text = "\n".join(notices)
                    assert region in text, f"debug notice for {region} missing: {text!r}"
                    for earlier in regions[:regions.index(region)]:
                        assert earlier not in text, f"notice for {earlier} replayed: {text!r}"
            finally:
                connection.close()

    def pgwire_request_panic_discards_only_that_session(self):
        import psycopg
        self.release.set()
        marker = "fault-" + uuid.uuid4().hex
        with self._pgwire(extra_env={"STACKQL_TEST_FAULT_PANIC": marker}) as (connect, process, _):
            bystander = connect()
            try:
                for extended in (False, True):
                    victim = connect()
                    try:
                        if extended:
                            victim.execute("SELECT id FROM mcp_limits.testing.items WHERE region = %s;", (marker,))
                        else:
                            victim.execute("SELECT id FROM mcp_limits.testing.items WHERE region = '" + marker + "';")
                        raise AssertionError("injected panic did not fail the request")
                    except psycopg.Error as error:
                        assert error.sqlstate == "XX000", (error.sqlstate, str(error))
                        assert "goroutine" not in str(error) and ".go:" not in str(error), str(error)
                    assert victim.closed or victim.broken, "the offending session was reused after a panic"
                    victim.close()
                    assert process.poll() is None, "server exited after a contained panic"
                    self._pg_select(bystander, uuid.uuid4().hex)
                fresh = connect()
                self._pg_select(fresh, uuid.uuid4().hex)
                fresh.close()
            finally:
                bystander.close()
