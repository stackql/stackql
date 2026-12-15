---
name: add-robot-test
description: Add or update a black-box StackQL Robot Framework scenario for user-visible behavior or a query regression.
---

Robot scenarios exist solely for black-box testing of StackQL. This is a core project principle. Exercise public entry points and assert externally observable behavior.

1. Read the repository's `test/robot/README.md`. Find the closest suite under `test/robot` and reuse its setup, tags, and keywords. For a mocked regression, prefer the existing functional suite for that feature.
2. Exercise the normal StackQL entry point and assert observable results or errors. Keep single-use SQL inline in the `.robot` file. Use `stackql_context.py` only for queries genuinely shared across scenarios.
3. Reuse existing mock fixtures when they cover the expected requests. If a Flask response or route is missing, follow the separate [add-flask-mock skill](../add-flask-mock/SKILL.md).
4. From the repo root, build with `python cicd/python/build.py --build`. Install the test tooling with `python -m pip install ./test` in the active virtual environment. Use the suite's documented setup, then run the focused scenario with `robot --test 'Exact test name' path/to/suite.robot`. Run the affected suite after it passes. The repo's broader mocked runner is `python cicd/python/build.py --robot-test`.
5. Record the exact new test names using `docs/developer/expected_commit_message.md` when drafting the commit message.
