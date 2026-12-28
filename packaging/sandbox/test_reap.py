from datetime import datetime, timezone
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch
from reap import reap


class Reap(unittest.TestCase):
    @patch("reap.subprocess.run")
    def test_expiry(self, run):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            policy, operator = root / "policy", root / "operator"
            policy.write_text(json.dumps(dict(sandboxes=dict(lab=dict(expires="2026-01-01T00:00:00Z")),
                directory=dict(principals=[dict(attributes=dict(tenant="lab", sandbox="lab"))]))))
            operator.write_text(json.dumps(dict(type="local_os",
                directory=dict(principals=[dict(attributes=dict(tenant="lab"))]))))
            def check(year, name="lab"):
                return reap("stackql", root, policy, operator, name, datetime(year,1,1,tzinfo=timezone.utc))
            self.assertEqual(check(2025), "active")
            with self.assertRaises(ValueError):
                check(2026, "../other")
            run.assert_not_called()
            run.return_value.returncode = 0
            run.return_value.stdout = b'[{"status":"destroyed"}]'
            self.assertEqual(check(2026), "destroyed")
            self.assertIn("collection = 'lab' AND state = 'lab'", run.call_args.args[0][-1])
            run.return_value.stdout = b"null"
            self.assertEqual(check(2026), "empty")
            run.return_value.stdout = b'[{"status":"outstanding"}]'
            with self.assertRaises(RuntimeError):
                check(2026)
            operator.write_text(operator.read_text().replace("lab","other"))
            with self.assertRaises(ValueError):
                check(2026)
            self.assertEqual(run.call_count, 3)
