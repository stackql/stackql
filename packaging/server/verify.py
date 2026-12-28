"""Validate both chart modes and reject incomplete installations."""
import json
import os
from pathlib import Path
import subprocess
import yaml

chart = Path(__file__).resolve().parent
helm = os.environ.get("HELM", "helm")
base = ["--set-string", "image=example.org/stackql@sha256:" + "a"*64, "--set", "storageClass=encrypted"]
secure = ["-f", str(chart / "hardened.yaml")]
bindings = ["--set", "secretProviderClass=iam,clientNamespace=apps,collectorNamespace=logs,collector=https://collector.logs:4318"]


def render(options, valid):
    cmd = [helm, "template", "example", str(chart), *options]
    result = subprocess.run(cmd, capture_output=True, text=True)
    if (result.returncode == 0) != valid:
        raise RuntimeError(result.stderr or "accepted invalid chart")
    if valid:
        return {doc["kind"]: doc["spec"] for doc in yaml.safe_load_all(result.stdout) if doc}


for invalid in ([], base, base + secure, base + secure + ["--set", "secretName=local"]):
    render(invalid, False)
for hardened in (True, False):
    options = base + (secure + bindings if hardened else ["--set", "secretName=local"])
    docs = render(options, True)
    state = docs["StatefulSet"]
    pod = state["template"]["spec"]
    container, = pod["containers"]
    assert state["replicas"] == 1 and state["volumeClaimTemplates"][0]["spec"]["accessModes"] == ["ReadWriteOncePod"]
    assert pod["securityContext"]["runAsNonRoot"] and not pod["automountServiceAccountToken"]
    assert container["securityContext"]["readOnlyRootFilesystem"] and not container["securityContext"]["allowPrivilegeEscalation"]
    assert "--require-mtls" in container["args"] and docs["Service"]["clusterIP"] == "None"
    assert {port["port"] for port in docs["Service"]["ports"]} == {5432, 8443}
    args = dict(arg.split("=", 1) for arg in container["args"] if "=" in arg)
    assert json.loads(args["--governance.config"])["host"] == 32
    assert json.loads(args["--mcp.config"])["server"]["tls_key_file"] == json.loads(args["--pgsrv.tls"])["keyFilePath"]
    if hardened:
        assert docs["NetworkPolicy"]["policyTypes"] == ["Ingress", "Egress"]
        assert "csi" in pod["volumes"][-1] and "--otel.config" in args
    print("verified", "hardened" if hardened else "enterprise")

standby = ["--set", "standbyClaim=shared"]
render(base + standby + ["--set", "secretName=local"], False)
for options in (secure + bindings, ["--set", "secretName=local,collector=https://collector.logs:4318"]):
    state = render(base + standby + options, True)["StatefulSet"]
    assert state["replicas"] == 2 and state["podManagementPolicy"] == "Parallel"
    assert "volumeClaimTemplates" not in state and state["updateStrategy"]["type"] == "OnDelete"
    pod = state["template"]["spec"]
    assert pod["volumes"][0]["persistentVolumeClaim"]["claimName"] == "shared"
    assert "requiredDuringSchedulingIgnoredDuringExecution" in pod["affinity"]["podAntiAffinity"]
    server, = pod["containers"]
    assert "stackql-standby" not in server["readinessProbe"]["exec"]["command"][-1]
    assert "stackql-standby" in server["livenessProbe"]["exec"]["command"][-1]
    args = dict(arg.split("=", 1) for arg in server["args"] if "=" in arg)
    assert json.loads(args["--otel.config"])["audit_queue"] == "/state/statement-audit.db"
    print("verified active and standby configuration")
    assert json.loads(args["--otel.config"])["audit_standby"] is True
