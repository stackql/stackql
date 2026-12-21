#!/usr/bin/env python3
"""
check-published.py - read-only assurance that a stackql release is published
to every distribution surface in docs/stackql_release_process.md. Never
publishes, never mutates: every probe is an anonymous HTTPS GET/HEAD against
a public API.

Checks (V = the release version, defaulting to the latest GitHub release):

  release       stackql/stackql release vV carries the 9 build assets, the 6 .mcpb
                bundles and a .sha256 sidecar for each, and is the latest release
  proxy         releases.stackql.io/stackql/V/<bundle> serves the 5 platform bundles
                (what the npm/pypi/SDK wrappers download at runtime), and
                releases.stackql.io/stackql/latest serves V
  oci           Docker Hub stackql/stackql-mcp:V exists with linux/amd64 + linux/arm64;
                :latest points at the same manifest digest
  npm           @stackql/mcp-server@V exists; dist-tag latest == V
  pypi          stackql-mcp-server V exists; latest == V
  cargo         crates.io stackql-mcp V exists and is not yanked; newest == V
  go            stackql/stackql-mcp-go has tag vV; proxy.golang.org resolves vV and @latest
  dotnet        NuGet StackQL.Mcp + StackQL.Mcp.AgentFramework V exist and are the highest
  mcp-registry  Official MCP Registry io.github.stackql/stackql-mcp V exists, is active
                and isLatest, its packages match registry/server.template.json rendered
                for V, and the mcpb fileSha256 pins equal the release .sha256 assets
  github-mcp    GitHub MCP Registry (api.mcp.github.com) lists the server at V. It syncs
                from the Official MCP Registry on an hourly sweep and its read API caches
                the listing for ~20 min, so this row can trail a registry publish by up
                to 2 hours (measured 2026-09-08: published 02:54Z, visible 04:0xZ).
                Two more rows: the entry's server.repository.id equals the pinned GitHub
                repository ID (without it the listing keeps a stale star snapshot), and
                its stored x-github.stargazer_count is within STAR_COUNT_TOLERANCE of the
                live stargazers_count from api.github.com (the count orders the listing)
  choco         Chocolatey stackql V passed moderation (Approved) and is the latest version
  pins          stackql/stackql main carries V in the six manifests the pin PR stamps
  codex         .agents/plugins/marketplace.json on main lists the ChatGPT/Codex plugin,
                and the plugin's server/platforms.json on main pins V with the release
                .sha256 values
  chatgpt-dir   MANUAL: the ChatGPT plugin directory has no public read API
  claude-mirror stackql/stackql-claude-plugin has tag vV and its main is at that tag (the
                Anthropic directory scans main); the tag's files equal packaging/claude-plugin
                on stackql/stackql main; the tag carries plugin version V and pins the
                release .sha256 values
  claude-dir    MANUAL: the Anthropic directory has no public read API

MANUAL rows name what to confirm in the vendor portal; they never fail the run.
The report prints as boxed tables: passes first, then MANUAL rows, then failures last.

Usage:
  scripts/check-published.py                  # latest stackql release
  scripts/check-published.py --version X.Y.Z
  scripts/check-published.py --json           # machine-readable report

GH_TOKEN / GITHUB_TOKEN, when set, authenticate the api.github.com calls
(8 per run) to avoid the anonymous rate limit of 60 an hour; nothing else
needs credentials. Files on main and on the mirror tag are read from
raw.githubusercontent.com, which has no such limit.

Exit status: 0 all checks pass, 1 at least one check failed, 2 usage or
version-resolution error.
"""
import argparse
import http.client
import json
import os
import re
import shutil
import sys
import textwrap
import time
import urllib.error
import urllib.parse
import urllib.request

ROOT_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SERVER_TEMPLATE = os.path.join(ROOT_DIR, "registry", "server.template.json")

UA = "stackql-mcp-packaging-check"
TIMEOUT = 30

STACKQL_REPO = "stackql/stackql"
GO_MIRROR_REPO = "stackql/stackql-mcp-go"
RELEASE_BASE = "https://github.com/stackql/stackql/releases/download"
PROXY_BASE = "https://releases.stackql.io/stackql"
OCI_IMAGE = "stackql/stackql-mcp"
NPM_PACKAGE = "@stackql/mcp-server"
PYPI_PACKAGE = "stackql-mcp-server"
CRATE = "stackql-mcp"
GO_MODULE = "github.com/stackql/stackql-mcp-go"
NUGET_PACKAGES = ("StackQL.Mcp", "StackQL.Mcp.AgentFramework")
MCP_SERVER_NAME = "io.github.stackql/stackql-mcp"
MCP_REGISTRY = "https://registry.modelcontextprotocol.io/v0"
GITHUB_MCP_REGISTRY = "https://api.mcp.github.com/v0"
# GitHub's repository ID for stackql/stackql (gh api repos/stackql/stackql --jq .id),
# pinned as repository.id in registry/server.template.json.
GITHUB_REPO_ID = "443987542"
# Largest accepted gap between the GitHub MCP Registry's stored star count and the
# live repository count.
STAR_COUNT_TOLERANCE = 10

PLATFORM_TARGETS = ("linux-x64", "linux-arm64", "windows-x64", "windows-arm64", "darwin-universal")
BUNDLE_TARGETS = PLATFORM_TARGETS + ("multiplatform",)
# Release assets attached by release doc steps 2 to 4 (verify_release_assets.py checks their bytes).
BUILD_ASSETS = ("stackql_linux_amd64.zip", "stackql_linux_arm64.zip", "amd64-artifact-deb.zip",
                "arm64-artifact-deb.zip", "stackql_windows_amd64.msi", "stackql_windows_amd64.zip",
                "stackql_windows_arm64.msi", "stackql_windows_arm64.zip", "stackql_darwin_multiarch.pkg")

CHOCO_API = "https://community.chocolatey.org/api/v2"
CHOCO_PACKAGE = "stackql"

RAW_BASE = "https://raw.githubusercontent.com"
# Files the pin PR (release doc step 9) stamps with the version on stackql/stackql main.
PIN_MANIFESTS = (
    "packaging/mcpb/npm/package.json",
    "packaging/mcpb/npm/package-lock.json",
    "packaging/mcpb/pypi/pyproject.toml",
    "packaging/openai-plugin/plugins/stackql/plugin.json",
    "packaging/openai-plugin/plugins/stackql/.codex-plugin/plugin.json",
    "packaging/claude-plugin/.claude-plugin/plugin.json",
)
CODEX_MARKETPLACE = ".agents/plugins/marketplace.json"
OPENAI_PLUGIN_DIR = "packaging/openai-plugin/plugins/stackql"
CLAUDE_PLUGIN_DIR = "packaging/claude-plugin"
CLAUDE_MIRROR_REPO = "stackql/stackql-claude-plugin"


class Report:
    """Rows are pass, fail or manual. A manual row names a check that only a
    vendor portal can answer; it never fails the run."""

    def __init__(self):
        self.rows = []

    def add(self, venue, ok, detail):
        self.rows.append({"venue": venue, "status": "pass" if ok else "fail", "ok": bool(ok), "detail": detail})

    def manual(self, venue, detail):
        self.rows.append({"venue": venue, "status": "manual", "ok": None, "detail": detail})

    def count(self, status):
        return sum(1 for r in self.rows if r["status"] == status)

    @property
    def failed(self):
        return [r for r in self.rows if r["status"] == "fail"]


# --- HTTP helpers -------------------------------------------------------------

def _headers(url, accept):
    h = {"User-Agent": UA, "Accept": accept}
    if url.startswith("https://api.github.com/"):
        token = os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN")
        if token:
            h["Authorization"] = "Bearer " + token
    return h


def fetch(url, method="GET", accept="application/json"):
    """Return (status, body_bytes). HTTP errors are returned, not raised;
    transport errors (including a response cut off mid-body, which
    http.client raises as IncompleteRead, not OSError) surface as status 0
    with the error text as body, after one retry."""
    req = urllib.request.Request(url, headers=_headers(url, accept), method=method)
    error = b""
    for attempt in range(2):
        try:
            with urllib.request.urlopen(req, timeout=TIMEOUT) as resp:
                return resp.status, (b"" if method == "HEAD" else resp.read())
        except urllib.error.HTTPError as e:
            return e.code, e.read() if method != "HEAD" else b""
        except (urllib.error.URLError, OSError, http.client.HTTPException) as e:
            error = str(e).encode()
            if attempt == 0:
                time.sleep(2)
    return 0, error


def fetch_json(url):
    status, body = fetch(url)
    if status != 200:
        return status, None
    try:
        return status, json.loads(body.decode("utf-8"))
    except ValueError:
        return status, None


def describe(status, body=b""):
    if status == 0:
        return "unreachable (%s)" % body.decode(errors="replace").strip()
    return "HTTP %d" % status


def fetch_raw(repo, ref, path):
    """(status, text) of a file at a git ref, from raw.githubusercontent.com
    (no API quota); text is None unless the status is 200."""
    status, body = fetch("%s/%s/%s/%s" % (RAW_BASE, repo, ref, path))
    return status, (body.decode("utf-8", errors="replace") if status == 200 else None)


def first_field(body):
    """First whitespace-separated field of a sha256sum-format body, lowercased."""
    fields = body.decode(errors="replace").split()
    return fields[0].lower() if fields else ""


def version_key(v):
    """Sort key for dotted versions with optional pre-release suffixes;
    numeric parts compare numerically, non-numeric parts lexically after."""
    parts = re.split(r"[.\-+]", v.lstrip("v"))
    return tuple((0, int(p)) if p.isdigit() else (1, p) for p in parts)


def manifest_version(path, text):
    """The version a pinned manifest carries: pyproject.toml's [project]
    version line, or the top-level "version" of a JSON manifest."""
    if path.endswith(".toml"):
        m = re.search(r'^version\s*=\s*"([^"]+)"', text, re.M)
        return m.group(1) if m else None
    try:
        return json.loads(text).get("version")
    except (ValueError, AttributeError):
        return None


def platforms_problems(text, version, pins):
    """How a rendered platforms.json differs from release vV: its version and
    the sha256 pin of each platform bundle. Empty when it matches."""
    try:
        data = json.loads(text)
    except ValueError:
        return ["platforms.json is not valid JSON"]
    problems = []
    if data.get("version") != version:
        problems.append("version %s" % data.get("version"))
    platforms = data.get("platforms") or {}
    for t in PLATFORM_TARGETS:
        want = pins.get(t)
        have = ((platforms.get(t) or {}).get("sha256") or "").lower()
        if not want:
            problems.append("%s (no release .sha256 to compare)" % t)
        elif have != want:
            problems.append("%s sha256" % t)
    return problems


# --- version resolution -------------------------------------------------------

def latest_release_tag():
    """(tag, None) for the release GitHub marks as latest, or (None, reason)."""
    status, data = fetch_json("https://api.github.com/repos/%s/releases/latest" % STACKQL_REPO)
    if status != 200 or not data or not data.get("tag_name"):
        return None, describe(status)
    return data["tag_name"], None


# --- checks -------------------------------------------------------------------

def check_release(version, latest_tag, report):
    """The GitHub release must carry every build asset, every bundle and their
    checksum files, and be the latest release. Returns the sha256 pins read
    from the release for the registry and plugin checks."""
    url = "https://api.github.com/repos/%s/releases/tags/v%s" % (STACKQL_REPO, version)
    status, data = fetch_json(url)
    if status != 200 or not data:
        report.add("release", False, "%s release v%s not found (%s)" % (STACKQL_REPO, version, describe(status)))
        return {}
    names = {a["name"] for a in data.get("assets", [])}
    report.add("release", latest_tag == "v" + version,
               "latest %s release is %s" % (STACKQL_REPO, latest_tag or "unknown"))
    expected = [n for a in BUILD_ASSETS for n in (a, a + ".sha256")]
    missing = [n for n in expected if n not in names]
    if missing:
        report.add("release", False, "v%s is missing %d/%d build assets: %s (release doc steps 2 to 4, then 4a)"
                   % (version, len(missing), len(expected), ", ".join(missing)))
    else:
        report.add("release", True, "%s v%s carries all %d build assets and sidecars" % (STACKQL_REPO, version, len(expected)))
    expected = []
    for t in BUNDLE_TARGETS:
        expected += ["stackql-mcp-%s.mcpb" % t, "stackql-mcp-%s.mcpb.sha256" % t]
    missing = [n for n in expected if n not in names]
    if missing:
        report.add("release", False, "v%s is missing %d/%d mcpb assets: %s (mcp-packaging dispatch)"
                   % (version, len(missing), len(expected), ", ".join(missing)))
    else:
        report.add("release", True, "%s v%s carries all %d mcpb assets" % (STACKQL_REPO, version, len(expected)))

    pins = {}
    for t in PLATFORM_TARGETS:
        name = "stackql-mcp-%s.mcpb.sha256" % t
        if name not in names:
            continue
        s, body = fetch("%s/v%s/%s" % (RELEASE_BASE, version, name))
        if s == 200:
            pins[t] = body.decode(errors="replace").split()[0].lower()
    return pins


def check_proxy(version, report):
    """The wrappers download from the releases.stackql.io front door, which
    only serves a version once its tag is pushed to stackql/releases.stackql.io."""
    bad = []
    for t in PLATFORM_TARGETS:
        status, body = fetch("%s/%s/stackql-mcp-%s.mcpb" % (PROXY_BASE, version, t), method="HEAD")
        if status != 200:
            bad.append("%s (%s)" % (t, describe(status, body)))
    if bad:
        report.add("proxy", False, "%s/%s not serving: %s (push tag v%s to stackql/releases.stackql.io)"
                   % (PROXY_BASE, version, "; ".join(bad), version))
    else:
        report.add("proxy", True, "%s/%s serves all %d platform bundles" % (PROXY_BASE, version, len(PLATFORM_TARGETS)))

    # latest is one Cloudflare KV pointer for the whole release, so one checksum file
    # shows where it points (the installers resolve it; release doc step 6).
    name = "stackql-mcp-windows-arm64.mcpb.sha256"
    s_latest, latest = fetch("%s/latest/%s" % (PROXY_BASE, name))
    s_pinned, pinned = fetch("%s/%s/%s" % (PROXY_BASE, version, name))
    if s_latest != 200 or s_pinned != 200:
        report.add("proxy", False, "cannot compare %s/latest with %s (latest %s, %s %s)"
                   % (PROXY_BASE, version, describe(s_latest, latest), version, describe(s_pinned, pinned)))
    elif first_field(latest) != first_field(pinned):
        report.add("proxy", False, "%s/latest serves another release than %s (the tag push runs promote-latest; "
                   "KV takes about a minute to propagate, release doc step 6)" % (PROXY_BASE, version))
    else:
        report.add("proxy", True, "%s/latest serves %s" % (PROXY_BASE, version))


def check_oci(version, report):
    base = "https://hub.docker.com/v2/repositories/%s/tags" % OCI_IMAGE
    status, tag = fetch_json("%s/%s" % (base, version))
    if status != 200 or not tag:
        report.add("oci", False, "docker.io/%s:%s not on Docker Hub (%s) (mcp-packaging oci-publish job, release doc step 5)"
                   % (OCI_IMAGE, version, describe(status)))
        return
    archs = sorted("%s/%s" % (i.get("os"), i.get("architecture")) for i in tag.get("images", []))
    want = ["linux/amd64", "linux/arm64"]
    missing = [a for a in want if a not in archs]
    if missing:
        report.add("oci", False, "docker.io/%s:%s lacks %s (has %s)" % (OCI_IMAGE, version, ", ".join(missing), ", ".join(archs)))
    else:
        report.add("oci", True, "docker.io/%s:%s present (%s)" % (OCI_IMAGE, version, ", ".join(archs)))
    status, latest = fetch_json("%s/latest" % base)
    if status != 200 or not latest:
        report.add("oci", False, "docker.io/%s:latest not resolvable (%s)" % (OCI_IMAGE, describe(status)))
    elif latest.get("digest") != tag.get("digest"):
        report.add("oci", False, "docker.io/%s:latest digest differs from :%s" % (OCI_IMAGE, version))
    else:
        report.add("oci", True, "docker.io/%s:latest matches :%s" % (OCI_IMAGE, version))


def check_npm(version, report):
    status, _ = fetch_json("https://registry.npmjs.org/%s/%s" % (NPM_PACKAGE, version))
    if status != 200:
        report.add("npm", False, "%s@%s not published (%s) (release doc step 7a)" % (NPM_PACKAGE, version, describe(status)))
        return
    report.add("npm", True, "%s@%s published" % (NPM_PACKAGE, version))
    status, meta = fetch_json("https://registry.npmjs.org/%s" % NPM_PACKAGE)
    latest = (meta or {}).get("dist-tags", {}).get("latest")
    report.add("npm", latest == version, "%s dist-tag latest is %s" % (NPM_PACKAGE, latest or "unknown"))


def check_pypi(version, report):
    status, _ = fetch_json("https://pypi.org/pypi/%s/%s/json" % (PYPI_PACKAGE, version))
    if status != 200:
        report.add("pypi", False, "%s %s not published (%s) (release doc step 7b)" % (PYPI_PACKAGE, version, describe(status)))
        return
    report.add("pypi", True, "%s %s published" % (PYPI_PACKAGE, version))
    status, meta = fetch_json("https://pypi.org/pypi/%s/json" % PYPI_PACKAGE)
    latest = ((meta or {}).get("info") or {}).get("version")
    report.add("pypi", latest == version, "%s latest is %s" % (PYPI_PACKAGE, latest or "unknown"))


def check_cargo(version, report):
    status, data = fetch_json("https://crates.io/api/v1/crates/%s/%s" % (CRATE, version))
    if status != 200 or not data:
        report.add("cargo", False, "crates.io %s %s not published (%s) (release doc step 5)" % (CRATE, version, describe(status)))
        return
    yanked = (data.get("version") or {}).get("yanked", False)
    report.add("cargo", not yanked, "crates.io %s %s %s" % (CRATE, version, "is yanked" if yanked else "published"))
    status, meta = fetch_json("https://crates.io/api/v1/crates/%s" % CRATE)
    newest = ((meta or {}).get("crate") or {}).get("newest_version")
    report.add("cargo", newest == version, "crates.io %s newest is %s" % (CRATE, newest or "unknown"))


def check_go(version, report):
    tag = "v" + version
    status, _ = fetch_json("https://api.github.com/repos/%s/git/ref/tags/%s" % (GO_MIRROR_REPO, tag))
    if status != 200:
        report.add("go", False, "%s has no tag %s (%s) (release doc step 5)" % (GO_MIRROR_REPO, tag, describe(status)))
    else:
        report.add("go", True, "%s tagged %s" % (GO_MIRROR_REPO, tag))
    status, info = fetch_json("https://proxy.golang.org/%s/@v/%s.info" % (GO_MODULE, tag))
    if status != 200 or not info:
        report.add("go", False, "proxy.golang.org cannot resolve %s@%s (%s)" % (GO_MODULE, tag, describe(status)))
    else:
        report.add("go", True, "proxy.golang.org resolves %s@%s" % (GO_MODULE, tag))
    status, latest = fetch_json("https://proxy.golang.org/%s/@latest" % GO_MODULE)
    got = (latest or {}).get("Version")
    report.add("go", got == tag, "proxy.golang.org %s@latest is %s" % (GO_MODULE, got or "unknown"))


def check_dotnet(version, report):
    for pkg in NUGET_PACKAGES:
        lower = pkg.lower()
        status, index = fetch_json("https://api.nuget.org/v3-flatcontainer/%s/index.json" % lower)
        versions = (index or {}).get("versions") or []
        if status != 200 or version not in versions:
            have = ", ".join(versions) if versions else "none"
            why = describe(status) if status != 200 else "have: " + have
            report.add("dotnet", False, "NuGet %s %s not published (%s) (release doc step 5)" % (pkg, version, why))
            continue
        highest = max(versions, key=version_key)
        if highest != version:
            report.add("dotnet", False, "NuGet %s %s published but %s is higher" % (pkg, version, highest))
        else:
            report.add("dotnet", True, "NuGet %s %s published and highest" % (pkg, version))


def expected_registry_packages(version):
    """(registryType, identifier, version) triples from server.template.json rendered for V."""
    with open(SERVER_TEMPLATE, encoding="utf-8") as f:
        rendered = json.loads(f.read().replace("__VERSION__", version))
    return {(p.get("registryType"), p.get("identifier"), p.get("version")) for p in rendered.get("packages", [])}


def check_mcp_registry(version, pins, report):
    name = urllib.parse.quote(MCP_SERVER_NAME, safe="")
    status, data = fetch_json("%s/servers/%s/versions/%s" % (MCP_REGISTRY, name, version))
    if status != 200 or not data:
        report.add("mcp-registry", False, "Official MCP Registry has no %s %s (%s) (release doc step 8)"
                   % (MCP_SERVER_NAME, version, describe(status)))
        return
    server = data.get("server", data)
    meta = (data.get("_meta") or {}).get("io.modelcontextprotocol.registry/official") or {}
    active = meta.get("status") == "active"
    is_latest = meta.get("isLatest") is True
    report.add("mcp-registry", active, "Official MCP Registry %s %s status %s" % (MCP_SERVER_NAME, version, meta.get("status", "unknown")))
    report.add("mcp-registry", is_latest, "Official MCP Registry %s %s isLatest=%s" % (MCP_SERVER_NAME, version, meta.get("isLatest")))

    got = {(p.get("registryType"), p.get("identifier"), p.get("version")) for p in server.get("packages", [])}
    try:
        want = expected_registry_packages(version)
    except (OSError, ValueError) as e:
        report.add("mcp-registry", False, "cannot read %s: %s" % (SERVER_TEMPLATE, e))
        want = None
    if want is not None:
        missing = sorted(want - got, key=str)
        extra = sorted(got - want, key=str)
        if missing or extra:
            parts = []
            if missing:
                parts.append("missing " + ", ".join("%s %s" % (t, i) for t, i, _ in missing))
            if extra:
                parts.append("unexpected " + ", ".join("%s %s" % (t, i) for t, i, _ in extra))
            report.add("mcp-registry", False, "registry packages differ from server.template.json for %s: %s" % (version, "; ".join(parts)))
        else:
            report.add("mcp-registry", True, "registry lists all %d packages from server.template.json at %s" % (len(want), version))

    mismatched = []
    for p in server.get("packages", []):
        if p.get("registryType") != "mcpb":
            continue
        m = re.search(r"stackql-mcp-([a-z0-9-]+)\.mcpb$", p.get("identifier", ""))
        target = m.group(1) if m else None
        expected = pins.get(target)
        if not expected:
            mismatched.append("%s (no release .sha256 to compare)" % (target or p.get("identifier")))
        elif (p.get("fileSha256") or "").lower() != expected:
            mismatched.append(target)
    if mismatched:
        report.add("mcp-registry", False, "registry mcpb sha256 pins do not match the release .sha256 assets: %s" % ", ".join(mismatched))
    else:
        report.add("mcp-registry", True, "registry mcpb sha256 pins match the release .sha256 assets")


def check_github_mcp_registry(version, report):
    """api.mcp.github.com ignores ?search= and exposes only a paged listing,
    so walk it (100 per page) until the server name turns up."""
    item = None
    cursor = None
    for _ in range(50):
        url = "%s/servers?limit=100" % GITHUB_MCP_REGISTRY
        if cursor:
            url += "&cursor=" + urllib.parse.quote(cursor, safe="")
        status, data = fetch_json(url)
        if status != 200 or not data:
            report.add("github-mcp", False, "GitHub MCP Registry listing failed (%s)" % describe(status))
            return
        for s in data.get("servers", []):
            # Keep the whole list item: x-github sits next to server, not inside it.
            if s.get("server", s).get("name") == MCP_SERVER_NAME:
                item = s
                break
        if item:
            break
        cursor = (data.get("metadata") or {}).get("next_cursor")
        if not cursor:
            break
    if not item:
        report.add("github-mcp", False, "GitHub MCP Registry does not list %s (ingests from the Official MCP Registry)" % MCP_SERVER_NAME)
        return
    entry = item.get("server", item)
    check_github_mcp_version(entry, version, report)
    check_github_mcp_repo_id(entry, report)
    check_github_mcp_stars(item.get("x-github") or {}, report)


def check_github_mcp_version(entry, version, report):
    got = (entry.get("version_detail") or {}).get("version")
    if got == version:
        report.add("github-mcp", True, "GitHub MCP Registry lists %s at %s" % (MCP_SERVER_NAME, version))
    else:
        report.add("github-mcp", False, "GitHub MCP Registry lists %s at %s, expected %s (syncs from the Official MCP Registry hourly, plus read-side caching: allow up to 2 hours after mcp-registry-publish)"
                   % (MCP_SERVER_NAME, got or "unknown", version))


def check_github_mcp_repo_id(entry, report):
    got = (entry.get("repository") or {}).get("id")
    if got == GITHUB_REPO_ID:
        report.add("github-mcp", True, "GitHub MCP Registry entry carries repository.id %s" % GITHUB_REPO_ID)
    else:
        report.add("github-mcp", False, "GitHub MCP Registry entry has repository.id %r, expected %r: the star count is a stale "
                   "snapshot until a published version carries it (set in registry/server.template.json)" % (got, GITHUB_REPO_ID))


def check_github_mcp_stars(x_github, report):
    stored = x_github.get("stargazer_count")
    status, repo = fetch_json("https://api.github.com/repos/%s" % STACKQL_REPO)
    if status != 200 or not repo:
        report.add("github-mcp", False, "live star count for %s unavailable (%s)" % (STACKQL_REPO, describe(status)))
        return
    live = repo.get("stargazers_count")
    if not isinstance(stored, int) or not isinstance(live, int):
        report.add("github-mcp", False, "GitHub MCP Registry star count %r, live %r: cannot compare" % (stored, live))
        return
    gap = live - stored
    report.add("github-mcp", abs(gap) <= STAR_COUNT_TOLERANCE,
               "GitHub MCP Registry stores %d stars, live repository has %d (gap %d, tolerance %d)"
               % (stored, live, gap, STAR_COUNT_TOLERANCE))


def check_choco(version, report):
    """Chocolatey moderates every push. The package is trusted, so a version is
    approved without a human once the automated checks pass (typically 1 to 2
    hours after the push). The OData feed answers in Atom XML only."""
    url = "%s/Packages(Id='%s',Version='%s')" % (CHOCO_API, CHOCO_PACKAGE, version)
    status, body = fetch(url, accept="application/atom+xml")
    if status == 404:
        report.add("choco", False, "Chocolatey %s %s not pushed (publish-prep.ps1 and push, release doc step 6a)"
                   % (CHOCO_PACKAGE, version))
        return
    if status != 200:
        report.add("choco", False, "Chocolatey %s %s lookup failed (%s)" % (CHOCO_PACKAGE, version, describe(status, body)))
        return
    text = body.decode("utf-8", errors="replace")

    def prop(name):
        m = re.search(r"<d:%s(?:\s[^>]*)?>([^<]*)</d:%s>" % (name, name), text)
        return m.group(1) if m else None

    state = prop("PackageStatus")
    if state != "Approved":
        report.add("choco", False, "Chocolatey %s %s status %s (moderation's automated checks typically pass "
                   "1 to 2 hours after the push)" % (CHOCO_PACKAGE, version, state or "unknown"))
        return
    report.add("choco", True, "Chocolatey %s %s approved" % (CHOCO_PACKAGE, version))
    latest = prop("IsLatestVersion") == "true"
    report.add("choco", latest, "Chocolatey %s %s is %sthe latest version" % (CHOCO_PACKAGE, version, "" if latest else "not "))


def check_pins(version, report):
    """The pin PR (release doc step 9) stamps these manifests on stackql/stackql main."""
    behind = []
    for path in PIN_MANIFESTS:
        status, text = fetch_raw(STACKQL_REPO, "main", path)
        if text is None:
            behind.append("%s %s" % (path, describe(status)))
            continue
        got = manifest_version(path, text)
        if got != version:
            behind.append("%s %s" % (path, got or "has no version"))
    if behind:
        report.add("pins", False, "%s main does not pin %s: %s (merge the pin PR, release doc step 9)"
                   % (STACKQL_REPO, version, "; ".join(behind)))
    else:
        report.add("pins", True, "%s main pins %s in all %d manifests" % (STACKQL_REPO, version, len(PIN_MANIFESTS)))


def check_codex(version, pins, report):
    """The Codex repo marketplace serves the ChatGPT/Codex plugin straight from
    stackql/stackql main, so main's marketplace entry and the plugin's rendered
    platforms.json are what Codex users install."""
    status, text = fetch_raw(STACKQL_REPO, "main", CODEX_MARKETPLACE)
    want_path = "./" + OPENAI_PLUGIN_DIR
    if text is None:
        report.add("codex", False, "%s on %s main unreadable (%s)" % (CODEX_MARKETPLACE, STACKQL_REPO, describe(status)))
    else:
        try:
            plugins = json.loads(text).get("plugins") or []
        except (ValueError, AttributeError):
            plugins = []
        listed = any(((p.get("source") or {}).get("path")) == want_path for p in plugins if isinstance(p, dict))
        report.add("codex", listed, "%s on main %s %s" % (CODEX_MARKETPLACE, "lists" if listed else "does not list", want_path))

    status, text = fetch_raw(STACKQL_REPO, "main", OPENAI_PLUGIN_DIR + "/server/platforms.json")
    problems = platforms_problems(text, version, pins) if text is not None else [describe(status)]
    if problems:
        report.add("codex", False, "%s/server/platforms.json on main differs from release v%s: %s (release doc step 9)"
                   % (OPENAI_PLUGIN_DIR, version, ", ".join(problems)))
    else:
        report.add("codex", True, "%s/server/platforms.json on main pins %s and the release sha256 values"
                   % (OPENAI_PLUGIN_DIR, version))


def blob_map(tree):
    """{path: blob sha} of a recursive git tree. Modes are left out: a mirror
    push from Windows records every file as 100755."""
    return {e["path"]: e["sha"] for e in (tree or {}).get("tree", []) if e.get("type") == "blob"}


def check_claude_mirror(version, pins, report):
    """The Anthropic directory scans the main branch of stackql/stackql-claude-plugin.
    make claude-plugin-mirror (release doc step 11) pushes packaging/claude-plugin
    there and tags vV."""
    tag = "v" + version
    api = "https://api.github.com/repos/%s" % CLAUDE_MIRROR_REPO
    status, tagged = fetch_json("%s/commits/%s" % (api, tag))
    if status != 200 or not tagged:
        report.add("claude-mirror", False, "%s has no tag %s (%s) (make claude-plugin-mirror, release doc step 11)"
                   % (CLAUDE_MIRROR_REPO, tag, describe(status)))
        return
    status, head = fetch_json("%s/commits/main" % api)
    if status != 200 or not head:
        report.add("claude-mirror", False, "%s main unreadable (%s)" % (CLAUDE_MIRROR_REPO, describe(status)))
    else:
        at_tag = head.get("sha") == tagged.get("sha")
        report.add("claude-mirror", at_tag, "%s main is %s %s (the directory scans main)"
                   % (CLAUDE_MIRROR_REPO, "at" if at_tag else "not at", tag))

    tree_sha = ((tagged.get("commit") or {}).get("tree") or {}).get("sha")
    s_mirror, mirror = fetch_json("%s/git/trees/%s?recursive=1" % (api, tree_sha))
    source_ref = urllib.parse.quote("main:" + CLAUDE_PLUGIN_DIR, safe=":")
    s_source, source = fetch_json("https://api.github.com/repos/%s/git/trees/%s?recursive=1" % (STACKQL_REPO, source_ref))
    if s_mirror != 200 or s_source != 200:
        report.add("claude-mirror", False, "cannot compare %s %s with %s on main (mirror %s, source %s)"
                   % (CLAUDE_MIRROR_REPO, tag, CLAUDE_PLUGIN_DIR, describe(s_mirror), describe(s_source)))
    else:
        got, want = blob_map(mirror), blob_map(source)
        differ = sorted(p for p in set(got) | set(want) if got.get(p) != want.get(p))
        if differ:
            report.add("claude-mirror", False, "%s %s differs from %s on %s main: %s (merge the pin PR; if main "
                       "already pins the version, the mirror was pushed from another tree, release doc steps 9 and 11)"
                       % (CLAUDE_MIRROR_REPO, tag, CLAUDE_PLUGIN_DIR, STACKQL_REPO, ", ".join(differ)))
        else:
            report.add("claude-mirror", True, "%s %s matches %s on %s main (%d files)"
                       % (CLAUDE_MIRROR_REPO, tag, CLAUDE_PLUGIN_DIR, STACKQL_REPO, len(want)))

    problems = []
    status, text = fetch_raw(CLAUDE_MIRROR_REPO, tag, ".claude-plugin/plugin.json")
    got = manifest_version("plugin.json", text) if text is not None else None
    if got != version:
        problems.append("plugin.json version %s" % (got or describe(status)))
    status, text = fetch_raw(CLAUDE_MIRROR_REPO, tag, "server/platforms.json")
    problems += platforms_problems(text, version, pins) if text is not None else ["platforms.json %s" % describe(status)]
    if problems:
        report.add("claude-mirror", False, "%s %s differs from release v%s: %s" % (CLAUDE_MIRROR_REPO, tag, version, ", ".join(problems)))
    else:
        report.add("claude-mirror", True, "%s %s carries plugin version %s and the release sha256 values"
                   % (CLAUDE_MIRROR_REPO, tag, version))


def note_chatgpt_directory(version, report):
    report.manual("chatgpt-dir", "confirm stackql-plugin-%s.zip is uploaded, approved and published at "
                  "platform.openai.com/plugins (no public read API; release doc step 10)" % version)


def note_claude_directory(version, report):
    report.manual("claude-dir", "confirm %s shows as published on the plugin's page at claude.ai/directory/manage "
                  "(no public read API; release doc step 11)" % version)


# --- output -------------------------------------------------------------------

# (status, mark, heading) in print order: failures last, where they are seen.
SECTIONS = (
    ("pass", "\u2705", "Passed"),
    ("manual", "\U0001f50d", "Confirm in the vendor portal"),
    ("fail", "\u274c", "Failed"),
)


# Box drawing, light solid lines.
BOX_H, BOX_V = "\u2500", "\u2502"
BOX_TL, BOX_TR, BOX_BL, BOX_BR = "\u250c", "\u2510", "\u2514", "\u2518"
BOX_L, BOX_R, BOX_T, BOX_B, BOX_X = "\u251c", "\u2524", "\u252c", "\u2534", "\u253c"
MARK_WIDTH = 2      # terminal columns an emoji mark occupies
MIN_DETAIL = 30     # narrowest detail column before the table overflows the terminal


def rule(left, mid, right, widths):
    return left + mid.join(BOX_H * (w + 2) for w in widths) + right


def print_table(title, mark, rows, widths):
    """One boxed table: a title row across the top, then a row per check, with
    a rule between venues. Details wrap inside their column."""
    inner = sum(widths) + 3 * (len(widths) - 1)
    print(BOX_TL + BOX_H * (inner + 2) + BOX_TR)
    print("%s %s %s" % (BOX_V, title.ljust(inner), BOX_V))
    print(rule(BOX_L, BOX_T, BOX_R, widths))
    previous = None
    for r in rows:
        if previous is not None and r["venue"] != previous:
            print(rule(BOX_L, BOX_X, BOX_R, widths))
        previous = r["venue"]
        lines = textwrap.wrap(r["detail"], widths[2], break_on_hyphens=False) or [""]
        for i, line in enumerate(lines):
            cells = (mark if i == 0 else " " * widths[0],
                     (r["venue"] if i == 0 else "").ljust(widths[1]),
                     line.ljust(widths[2]))
            print("%s %s %s" % (BOX_V, (" %s " % BOX_V).join(cells), BOX_V))
    print(rule(BOX_BL, BOX_B, BOX_BR, widths))


def print_report(report, version, resolved_latest):
    # The marks and borders are not ASCII; a Windows pipe or file would otherwise encode as cp1252 and fail.
    if (getattr(sys.stdout, "encoding", "") or "").lower().replace("-", "") != "utf8" and hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    print("stackql publication check - v%s%s" % (version, " (latest release)" if resolved_latest else ""))
    if report.rows:
        # One set of column widths for all three tables, so their borders line up. The
        # table stays one column short of the terminal width (some terminals wrap a full line).
        venue_w = max(len(r["venue"]) for r in report.rows)
        longest = max(len(r["detail"]) for r in report.rows)
        columns = shutil.get_terminal_size((120, 24)).columns
        widths = (MARK_WIDTH, venue_w, max(MIN_DETAIL, min(longest, columns - MARK_WIDTH - venue_w - 11)))
        for status, mark, heading in SECTIONS:
            rows = [r for r in report.rows if r["status"] == status]
            if rows:
                print()
                print_table("%s (%d)" % (heading, len(rows)), mark, rows, widths)
    print()
    print("%d checks: %d pass, %d fail, %d manual"
          % (len(report.rows), report.count("pass"), report.count("fail"), report.count("manual")))


# --- main ---------------------------------------------------------------------

def main():
    ap = argparse.ArgumentParser(description="Read-only check that a stackql release is published to every surface.")
    ap.add_argument("--version", help="stackql release version without the leading v (default: latest GitHub release)")
    ap.add_argument("--json", action="store_true", help="emit a JSON report instead of the table")
    args = ap.parse_args()

    resolved_latest = args.version is None
    latest_tag, why = latest_release_tag()
    if resolved_latest and not latest_tag:
        sys.exit("error: could not resolve the latest %s release (%s)" % (STACKQL_REPO, why))
    version = args.version.lstrip("v") if args.version else latest_tag.lstrip("v")

    report = Report()
    pins = check_release(version, latest_tag, report)
    check_proxy(version, report)
    check_oci(version, report)
    check_npm(version, report)
    check_pypi(version, report)
    check_cargo(version, report)
    check_go(version, report)
    check_dotnet(version, report)
    check_choco(version, report)
    check_mcp_registry(version, pins, report)
    check_github_mcp_registry(version, report)
    check_pins(version, report)
    check_codex(version, pins, report)
    note_chatgpt_directory(version, report)
    check_claude_mirror(version, pins, report)
    note_claude_directory(version, report)

    failed = report.failed
    if args.json:
        json.dump({"version": version, "resolved_latest": resolved_latest, "ok": not failed,
                   "checks": report.rows}, sys.stdout, indent=2)
        sys.stdout.write("\n")
    else:
        print_report(report, version, resolved_latest)
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
