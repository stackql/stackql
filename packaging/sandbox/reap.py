"""Run periodically as a dedicated local OS operator for one sandbox."""
import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import subprocess
import sys


def reap(binary, root, policy, operator, name, now):
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}", name):
        raise ValueError("invalid sandbox name")
    config = json.loads(policy.read_text())
    box = config["sandboxes"][name]
    identities = config["directory"]["principals"]
    if not any(p.get("attributes", {}).get("sandbox") == name for p in identities):
        raise ValueError("no matching sandbox")
    for p in identities:
        attrs = p.get("attributes", {})
        if (attrs.get("tenant") == name) != (attrs.get("sandbox") == name):
            raise ValueError("sandbox requires a dedicated tenant")
    cleanup = json.loads(operator.read_text())
    principals = cleanup["directory"]["principals"]
    if (cleanup["type"] != "local_os" or len(principals) != 1 or
            principals[0]["attributes"] != {"tenant": name}):
        raise ValueError("expected a dedicated local cleanup principal")
    expiry = datetime.fromisoformat(box["expires"].replace("Z", "+00:00"))
    if now < expiry:
        return "active"
    # The target is a dedicated collection. Never execute operator-supplied SQL.
    query = ("DELETE FROM stackql_preview.iac.run WHERE collection = '" + name +
             "' AND state = '" + name + "' RETURNING *;")
    result = subprocess.run([binary, "--approot", root, "--access.config", operator,
                             "--preview", '{"unstable":true}', "--output", "json", "exec", query], stdin=subprocess.DEVNULL,
                            capture_output=True, timeout=300)
    if result.returncode != 0:
        raise RuntimeError("destroy failed, inspect the protected journal")
    rows = json.loads(result.stdout)
    if rows is None:  # Empty successful results are JSON null.
        return "empty"
    if not isinstance(rows, list) or any(row.get("status") != "destroyed" for row in rows):
        raise RuntimeError("uncertain teardown, reconcile before retry")
    return "destroyed" if rows else "empty"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("name")
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--approot", type=Path, required=True)
    parser.add_argument("--policy", type=Path, required=True)
    parser.add_argument("--operator", type=Path, required=True)
    args = parser.parse_args()
    try:
        print(reap(args.binary.resolve(strict=True), args.approot.resolve(strict=True),
                   args.policy, args.operator, args.name, datetime.now(timezone.utc)))
    except (OSError, KeyError, ValueError, TypeError, RuntimeError, subprocess.SubprocessError):
        sys.exit("sandbox teardown failed, inspect configuration and protected state")
