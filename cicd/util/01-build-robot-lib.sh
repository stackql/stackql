#!/usr/bin/env bash
set -euo pipefail

repository_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
python -m pip wheel --no-deps --wheel-dir "$repository_root/test/dist" "$repository_root/test"
