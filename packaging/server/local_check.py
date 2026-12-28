"""Exercise a clean CLI profile and a real MCP stdio session."""
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from threading import Thread, Timer

binary = Path(sys.argv[1]).resolve(strict=True)
received = {}


class Collector(BaseHTTPRequestHandler):
    def do_POST(self):
        data = self.rfile.read(int(self.headers["content-length"]))
        received.setdefault(self.path, []).append(json.loads(data))
        self.send_response(200)
        self.end_headers()

    def log_message(self, *args):
        pass


def run(root, collector):
    env = dict(os.environ, HOME=str(root), USERPROFILE=str(root))
    args = [binary, "--local-reader", "--approot", root / "app"]
    sql = "SELECT whoami() AS principal, groups() AS memberships, 42 AS answer;"
    def cli(query, *extra):
        return subprocess.run([*args, "--output", "json", "--otel.config",
            json.dumps({"statement_collector": collector}), *extra, "exec", query],
            cwd=root, env=env, capture_output=True, timeout=15, text=True)
    result = cli(sql)
    assert result.returncode == 0, result.stderr
    principal = json.loads(result.stdout)[0]["principal"]
    if os.name != "nt":
        assert principal == "os-" + str(os.geteuid())
    assert "readers" in result.stdout and "42" in result.stdout
    path = root / "app/local-reader/policy.json"
    policy = path.read_bytes()
    assert cli("delete from example;").returncode != 0
    assert cli("select password as ordinary;").returncode != 0
    result = cli("select 'canary-value' as password, 'canary-value' as private_field;",
                 "--governance.config", '{"protect":["private_field"]}')
    assert result.returncode == 0 and "canary-value" not in result.stdout + result.stderr, result.stderr
    assert path.read_bytes() == policy
    assert set(received) == {"/v1/logs", "/v1/traces", "/v1/metrics"}, received.keys()
    records = json.dumps(received)
    assert "canary-value" not in records and principal in records and "denied" in records
    with subprocess.Popen([*args, "mcp"], cwd=root, env=env, stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True) as server:
        timer = Timer(15, server.kill)
        timer.start()
        try:
            def send(method, params, index=None):
                msg = dict(jsonrpc="2.0", method=method, params=params)
                if index is not None:
                    msg["id"] = index
                print(json.dumps(msg), file=server.stdin, flush=True)
                if index is not None:
                    while line := server.stdout.readline():
                        answer = json.loads(line)
                        if answer.get("id") == index:
                            return answer["result"]
                    raise RuntimeError("unexpected end of MCP session")
            send("initialize", dict(protocolVersion="2025-11-25", capabilities={},
                 clientInfo=dict(name="local-check", version="1")), 1)
            send("notifications/initialized", {})
            result = send("tools/call", dict(name="run_select_query", arguments=dict(sql=sql)), 2)
            assert principal in json.dumps(result) and "readers" in json.dumps(result), result
            tools = send("tools/list", {}, 3)
            assert {t["name"] for t in tools["tools"]} == {"run_select_query"}
        finally:
            timer.cancel()
            server.terminate()
    assert path.read_bytes() == policy
    path.write_text("{")
    assert cli(sql).returncode != 0 and path.read_text() == "{"
    print("verified CLI, stdio, read-only access, masking, telemetry and profile reuse")


with tempfile.TemporaryDirectory() as home, HTTPServer(("127.0.0.1", 0), Collector) as sink:
    worker = Thread(target=sink.serve_forever, daemon=True)
    worker.start()
    try:
        run(Path(home), "http://127.0.0.1:" + str(sink.server_port))
    finally:
        sink.shutdown()
        worker.join()
