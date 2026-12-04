---
name: add-flask-mock
description: Add or update a Flask mock route or response fixture for StackQL provider regression tests.
---

1. Read `test/python/stackql_test_tooling/flask/README.md`. Find the provider app or the suite's dedicated mock under `test/python/stackql_test_tooling/flask`. Reuse its route registration, fixture format, and startup pattern.
2. Match the request the provider document produces, including relevant method, path, and query or body parameters. Return a deterministic fixture with the status, headers, and response shape the provider expects. Use fixture credentials and local endpoints.
3. Scope the change to the new scenario. Preserve existing responses and isolate any request history or mutable fixture state through the suite's setup and teardown.
4. Run the consuming Robot scenario with its documented mock setup. For mutations or workflows where request order matters, verify the recorded calls as well as the SQL result.
