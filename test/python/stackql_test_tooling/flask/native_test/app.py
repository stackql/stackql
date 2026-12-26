"""Flask mock backing the stackql_native_test provider.

Serves two concerns on a single port (the registry_rewrite default, 1070):

* /casing/echo  - echoes the wire query string / request body so the casing
  suite can assert that snake_case SQL keys were reverse-resolved to the
  PascalCase wire form declared by request.nativeCasing.
* /xml/...      - returns canned XML payloads per AWS protocol archetype
  (ec2 / query / rest-xml) so the schema_driven_xml walker suite can assert
  per-row, schema-typed projection.

Run with:
    flask --app=stackql_test_tooling.flask.native_test.app run --host 0.0.0.0 --port 1070
"""

import base64
import hashlib
import re
import threading
import time

from flask import Flask, Response, jsonify, request


_OCI_POST_SIGNED_HEADERS = "date (request-target) host content-length content-type x-content-sha256"

_OVH_APPLICATION_SECRET = "stackql-ovh-testing-application-secret"
_OVH_CLOCK_OFFSET_SECONDS = 3600


def _ovh_signature_error(req) -> str:
    # Recompute the signature over the URL and body as received, with this server's clock.
    timestamp = req.headers.get("X-Ovh-Timestamp", "")
    if not timestamp.isdigit() or abs(int(timestamp) - (int(time.time()) + _OVH_CLOCK_OFFSET_SECONDS)) > 60:
        return f"timestamp {timestamp!r} is not this server's clock"
    raw_uri = req.environ.get("RAW_URI") or req.environ.get("REQUEST_URI") or req.full_path
    signed = b"+".join([
        _OVH_APPLICATION_SECRET.encode(),
        req.headers.get("X-Ovh-Consumer", "").encode(),
        req.method.encode(),
        f"{req.scheme}://{req.host}{raw_uri}".encode(),
        req.get_data(),
        timestamp.encode(),
    ])
    if req.headers.get("X-Ovh-Signature") != "$1$" + hashlib.sha1(signed).hexdigest():
        return "X-Ovh-Signature mismatch"
    return ""


def _ovh_keys(req) -> dict:
    return {
        "application_key": req.headers.get("X-Ovh-Application", ""),
        "consumer_key": req.headers.get("X-Ovh-Consumer", ""),
    }


_ALTERNATIVES_CREDENTIALS = {
    "bearer stackql-alternatives-testing-token": "bearer",
    "basic " + base64.b64encode(b"stackql-alternatives-testing-user:stackql-alternatives-testing-password").decode(): "basic",
}


def _oci_auth_fields(req) -> dict:
    # Crack the draft-cavage Authorization header into columns the suite can
    # assert on; the signature itself varies per request (date) so it is not echoed.
    auth = req.headers.get("Authorization", "")
    fields = dict(re.findall(r'(\w+)="([^"]*)"', auth))
    # The raw request line target is what (request-target) signs; RAW_URI keeps
    # any dangling '?' that Flask's full_path would mask.
    raw_uri = req.environ.get("RAW_URI") or req.environ.get("REQUEST_URI") or req.path
    return {
        "auth_scheme": auth.split(" ")[0] if auth else "",
        "auth_version": fields.get("version", ""),
        "auth_algorithm": fields.get("algorithm", ""),
        "auth_key_id": fields.get("keyId", ""),
        "auth_signed_headers": fields.get("headers", ""),
        "auth_request_target": f"{req.method.lower()} {raw_uri}",
    }


def _raw_query() -> str:
    # The query string exactly as sent (still percent-encoded).
    return request.query_string.decode("utf-8")


def create_app() -> Flask:
    app = Flask(__name__)

    # ---- casing -------------------------------------------------------------

    @app.get("/casing/echo")
    def casing_echo_get():
        return jsonify(
            {
                "VpcId": request.args.get("VpcId"),
                "SubnetId": request.args.get("SubnetId"),
                "echoed_query": request.query_string.decode("utf-8"),
            }
        )

    @app.post("/casing/echo")
    def casing_echo_post():
        return jsonify(
            {
                "echoed_body": request.get_data(as_text=True),
                "ok": True,
            }
        )

    @app.post("/casing/echo_resolved")
    def casing_echo_resolved_post():
        return jsonify({"model": "jev-1.13.0", "echoed_body": request.get_data(as_text=True)})

    @app.get("/casing/echo_header")
    def casing_echo_header_get():
        # Kebab-case wire header; the SQL side addresses it as openai_organization.
        return jsonify(
            {
                "echoed_org": request.headers.get("openai-organization"),
                "echoed_query": _raw_query(),
            }
        )

    @app.get("/casing/echo_bodyless/<binary_id>")
    def casing_echo_bodyless_get(binary_id):
        return jsonify(
            {
                "BinaryId": binary_id,
                "VpcId": request.args.get("VpcId"),
                "echoed_query": _raw_query(),
            }
        )

    @app.post("/casing/activate/<id>")
    def casing_activate_post(id):
        # Response deliberately omits the id (stackql #705 / #726 shape).
        return jsonify({"status": "ACTIVE", "requestId": "req-activate-1"})

    # ---- request body coercion (any-sdk #129 / stackql #725) ---------------

    def _coerce_echo(service_id):
        return jsonify(
            {
                "serviceId": service_id,
                "echoed_body": request.get_data(as_text=True),
                "ok": True,
            }
        )

    @app.post("/coerce/echo")
    def coerce_echo_post():
        return _coerce_echo("")

    @app.patch("/coerce/echo/<service_id>")
    def coerce_echo_patch(service_id):
        return _coerce_echo(service_id)

    @app.put("/coerce/echo/<service_id>")
    def coerce_echo_put(service_id):
        return _coerce_echo(service_id)

    @app.patch("/coerce/merge/<name>")
    def coerce_merge_patch(name):
        return _coerce_echo(name)

    @app.post("/coerce/purchase")
    def coerce_purchase_post():
        return _coerce_echo("")

    @app.put("/coerce/roles/<role_id>")
    def coerce_roles_put(role_id):
        return _coerce_echo(role_id)

    # ---- Cloud Control shaped mutations (omnisdk #116 / #117) --------------

    def _progress_event(operation):
        body = request.get_json(force=True, silent=True) or {}
        return jsonify(
            {
                "ProgressEvent": {
                    "ErrorCode": "",
                    "Identifier": body.get("Identifier", "vpc-1"),
                    "Operation": operation,
                    "OperationStatus": "IN_PROGRESS",
                    "ResourceModel": request.get_data(as_text=True),
                }
            }
        )

    @app.post("/cloudctl/create")
    def cloudctl_create():
        return _progress_event("CREATE")

    @app.post("/cloudctl/delete")
    def cloudctl_delete():
        return _progress_event("DELETE")

    @app.put("/arm/groups/<group_name>")
    def arm_groups_put(group_name):
        body = request.get_json(force=True, silent=True) or {}
        return jsonify(
            {
                "id": f"/groups/{group_name}",
                "name": group_name,
                "location": body.get("location"),
                "properties": {"provisioningState": "Succeeded"},
            }
        )

    @app.get("/casing/echo_strict")
    def casing_echo_strict_get():
        # Same echo semantics as /casing/echo; the spec-side difference is that
        # VpcId is a REQUIRED wire parameter, so reaching this endpoint at all
        # proves the router satisfied the requirement (via the snake alias when
        # the SQL used vpc_id).
        return jsonify(
            {
                "VpcId": request.args.get("VpcId"),
                "SubnetId": request.args.get("SubnetId"),
                "echoed_query": request.query_string.decode("utf-8"),
            }
        )

    @app.get("/casing/echo_filter")
    def casing_echo_filter_get():
        return jsonify({"echoed_query": request.query_string.decode("utf-8")})

    @app.get("/casing/echo_bracket")
    def casing_echo_bracket_get():
        return jsonify({"echoed_query": _raw_query()})

    @app.get("/casing/access_keys")
    def casing_access_keys():
        return jsonify(items=[
            {"UserName": "alice", "AccessKeyId": "key-recent", "Status": "Active"},
            {"UserName": "alice", "AccessKeyId": "key-never", "Status": "Active"},
            {"UserName": "alice", "AccessKeyId": "key-inactive", "Status": "Inactive"},
        ])

    @app.get("/casing/access_key_last_used")
    def casing_access_key_last_used():
        from datetime import datetime, timezone
        used = None
        if request.args.get("AccessKeyId") == "key-recent":
            used = datetime.now(timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
        return jsonify(LastUsedDate=used, Region="eu-west-1")

    @app.get("/casing/pooler_configs")
    def casing_pooler_configs():
        # Undeclared connectionString aliases onto the declared connection_string.
        return jsonify({"items": [{
            "identifier": "ref-1",
            "pool_mode": "transaction",
            "connection_string": "postgresql://snake",
            "connectionString": "postgresql://camel",
        }]})

    def _agent():
        return {"id": "a1", "group_id": "decent_dropsy", "echoed_query": _raw_query()}

    @app.get("/casing/agents")
    def casing_agents_list():
        return jsonify({"data": {"items": [_agent()]}})

    @app.get("/casing/agents/<agent_id>")
    def casing_agents_get(agent_id):
        return jsonify({"data": _agent()})

    @app.get("/casing/echo_dotted")
    def casing_echo_dotted_get():
        return jsonify({"echoed_query": _raw_query()})

    # ---- OCI request signing (oci_signing_v1) target -----------------------

    @app.get("/oci/buckets")
    def oci_buckets_list():
        return jsonify({"items": [dict(name="bucket-1", **_oci_auth_fields(request))]})

    @app.post("/oci/buckets")
    def oci_buckets_create():
        # Enforce the OCI body-verb signing contract: the six-header signed set
        # and a correct x-content-sha256 digest, else the insert visibly fails.
        fields = _oci_auth_fields(request)
        if fields["auth_signed_headers"] != _OCI_POST_SIGNED_HEADERS:
            return jsonify({"error": f"unexpected signed headers: {fields['auth_signed_headers']}"}), 400
        expected_digest = base64.b64encode(hashlib.sha256(request.get_data()).digest()).decode()
        if request.headers.get("x-content-sha256") != expected_digest:
            return jsonify({"error": "x-content-sha256 mismatch"}), 400
        body = request.get_json(silent=True) or {}
        return jsonify(dict(name=body.get("name", ""), **fields))

    # ---- OVH request signing (ovh_signing_v1) target -----------------------

    @app.get("/1.0/auth/time")
    def ovh_auth_time():
        return str(int(time.time()) + _OVH_CLOCK_OFFSET_SECONDS)

    @app.get("/ovh/things")
    def ovh_things_list():
        if err := _ovh_signature_error(request):
            return jsonify({"error": err}), 401
        return jsonify({"items": [dict(name="thing-1", **_ovh_keys(request))]})

    @app.post("/ovh/things")
    def ovh_things_create():
        if err := _ovh_signature_error(request):
            return jsonify({"error": err}), 401
        body = request.get_json(silent=True) or {}
        return jsonify(dict(name=body.get("name", ""), **_ovh_keys(request)))

    # ---- auth alternatives target -------------------------------------------

    @app.get("/alternatives/things")
    def alternatives_things_list():
        auth = request.headers.get("Authorization", "")
        scheme, _, credential = auth.partition(" ")
        if (method := _ALTERNATIVES_CREDENTIALS.get(f"{scheme.lower()} {credential}")) is None:
            return jsonify({"error": "unexpected credential"}), 401
        return jsonify({"items": [{"scheme": method}]})

    # ---- server variable env resolution target -----------------------------

    @app.get("/srvvar/<deployment>/items")
    def srvvar_items(deployment):
        # Echo the deployment path segment so tests can assert which server
        # variable value (env-resolved vs WHERE-supplied) reached the wire.
        return jsonify({"items": [{"name": "item-1", "deployment": deployment}]})

    # ---- OData push-down target --------------------------------------------

    @app.get("/odata/people")
    def odata_people():
        # Echo the DECODED request query (Flask url-decodes args) so tests can assert
        # which OData options stackql pushed down via any-sdk ApplyPushdown.
        echoed = " ".join(f"{k}={v}" for k, v in request.args.items())
        people = [
            {"name": "Alice", "city": "NYC", "age": 30, "created_at": "2024-03-01", "echoed": echoed},
            {"name": "Acme", "city": "SF", "age": 40, "created_at": "2024-01-15", "echoed": echoed},
            {"name": "Bob", "city": "LA", "age": 25, "created_at": "2024-02-10", "echoed": echoed},
        ]
        # Honour $top server-side so a wrongly-pushed $top is observable as an
        # under-count (the grain-change guard test relies on this).
        top = request.args.get("$top")
        if top is not None and top.isdigit():
            people = people[: int(top)]
        # Honour $select server-side as real OData services do; makes issue
        # #682 observable (an omitted WHERE/ORDER BY column drops every row).
        select = request.args.get("$select")
        if select:
            requested = {f.strip() for f in select.split(",") if f.strip()}
            people = [
                {k: v for k, v in person.items() if k in requested}
                for person in people
            ]
        return jsonify({"value": people, "@odata.count": len(people)})

    @app.post("/graphql/projects")
    @app.patch("/graphql/projects/<project_id>")
    def graphql_project_mutation(project_id=None):
        return jsonify(errors=[{"message": "Project name is not available"}], data=None)

    # ---- GraphQL cursor pagination -----------------------------------------

    _things = [
        {"name": "red", "rank": 1},
        {"name": "green", "rank": 2},
        {"name": "blue", "rank": 3},
        {"name": "yellow", "rank": 4},
        {"name": "purple", "rank": 5},
    ]

    @app.post("/graphql")
    def graphql():
        body = request.get_json(silent=True) or {}
        query = body.get("query", "")
        # Reflect the wire-query page args into each node so tests can assert the
        # pushed LIMIT (first:) and the followed cursor (after:) from STDOUT - the
        # http.log stderr is not portably captured under docker.
        fm = re.search(r"first:\s*(\d+)", query)
        wire_first = int(fm.group(1)) if fm else 0
        am = re.search(r'after:\s*"c(\d+)"', query)
        wire_after = ("c" + am.group(1)) if am else ""
        # Relay cursor: edge cursor is "c<absolute index>"; "after: cN" resumes at N+1.
        start = (int(am.group(1)) + 1) if am else 0
        page = 2
        window = _things[start:start + page]
        edges = []
        for i in range(len(window)):
            idx = start + i
            node = dict(_things[idx])
            node["wire_first"] = wire_first
            node["wire_after"] = wire_after
            edges.append({"node": node, "cursor": "c" + str(idx)})
        has_next = (start + page) < len(_things)
        end_cursor = edges[-1]["cursor"] if edges else None
        return jsonify(
            {
                "data": {
                    "things": {
                        "edges": edges,
                        "pageInfo": {"hasNextPage": has_next, "endCursor": end_cursor},
                    }
                }
            }
        )

    # ---- REST page_number pagination (issue 684) ---------------------------

    _paged_items = [{"name": f"paged-item-{i}", "idx": i} for i in range(1, 7)]

    @app.get("/paged/items")
    def paged_items():
        # page_number strategy: reader requests page N+1 until page == total.
        page_raw = request.args.get("page", "1")
        page = int(page_raw) if page_raw.isdigit() else 1
        size = 2
        window = _paged_items[(page - 1) * size:(page - 1) * size + size]
        rows = [dict(item, wire_page=page) for item in window]
        return jsonify({
            "items": rows,
            "result_info": {"page": page, "total_pages": 3},
        })

    @app.get("/paged/items_unterminated")
    def paged_items_unterminated():
        # Negative case: no total_pages terminator; the reader must stop
        # after the first page, never loop forever.
        page_raw = request.args.get("page", "1")
        page = int(page_raw) if page_raw.isdigit() else 1
        window = _paged_items[(page - 1) * 2:(page - 1) * 2 + 2]
        rows = [dict(item, wire_page=page) for item in window]
        return jsonify({"items": rows, "result_info": {"page": page}})

    @app.get("/paged/items_zero_based")
    def paged_items_zero_based():
        page = request.args.get("page", 0, type=int)
        names = [f"zero-item-{i}" for i in range(1, 6)]
        rows = [{"name": name, "wire_page": page} for name in names[page * 2:page * 2 + 2]]
        return jsonify({
            "items": rows,
            "result_info": {"page": page, "total_pages": 3},
        })

    # ---- Link-header pagination (any-sdk #123) ------------------------------

    _linked_pages = {
        "": (1, ["DB1", "DB2"], "DB3"),
        "DB3": (2, ["DB3", "DB4"], "DB5"),
        "DB5": (3, ["DB5", "DB6"], None),
    }

    def _linked_page(header_name, rel="next"):
        # Three pages of two, keyed by fromName; pages 1-2 carry a next link
        # built from the host the client actually used (docker vs native).
        page, names, next_name = _linked_pages.get(request.args.get("fromName", ""), (0, [], None))
        rows = [{"name": n, "wire_page": page, "wire_query": _raw_query()} for n in names]
        resp = jsonify({"items": rows})
        if next_name is not None:
            resp.headers[header_name] = f'<{request.host_url.rstrip("/")}{request.path}?fromName={next_name}>; rel="{rel}"'
        return resp

    @app.get("/linked/items")
    def linked_items():
        return _linked_page("Link")

    @app.get("/linked/items_xnext")
    def linked_items_xnext():
        return _linked_page("X-Next-Page")

    @app.get("/linked/items_prev_only")
    def linked_items_prev_only():
        return _linked_page("Link", rel="prev")

    def _header_token_page(token):
        # The same three pages, the next one named by a bare token in a response header.
        page, names, next_name = _linked_pages.get(token, (0, [], None))
        rows = [{"name": n, "wire_page": page, "wire_query": _raw_query()} for n in names]
        return jsonify({"items": rows}), next_name

    @app.get("/linked/items_header_cursor")
    def linked_items_header_cursor():
        resp, next_name = _header_token_page(request.headers.get("X-Pagination-Cursor", ""))
        if next_name is not None:
            resp.headers["X-Pagination-Cursor-Next"] = next_name
        return resp

    @app.get("/linked/items_header_page")
    def linked_items_header_page():
        resp, next_name = _header_token_page(request.args.get("page", ""))
        resp.headers["X-Next-Page"] = next_name or ""  # empty on the last page, as GitLab sends it
        return resp

    # ---- cursor pagination, requestToken.encoding (any-sdk #121) ------------

    _cursor_pages = {
        "": (["C1", "C2"], "page_AAAA=="),
        "page_AAAA==": (["C3", "C4"], "page_BBBB=="),
        "page_BBBB==": (["C5", "C6"], None),
    }

    cursor_gates = {}
    cursor_gates_lock = threading.Lock()

    @app.post("/cursor/release/<gate>")
    def release_cursor(gate):
        with cursor_gates_lock:
            event = cursor_gates.get(gate)
            if event is None:
                return "", 404
            event.set()
        return "", 204

    @app.get("/cursor/items")
    def cursor_items():
        group = request.args.get("group_by", "")
        if group.startswith("eager-"):
            if not request.args.get("page"):
                with cursor_gates_lock:
                    cursor_gates[group] = threading.Event()
                return jsonify({"items": [{"name": "early"}], "next_page": "continue"})
            with cursor_gates_lock:
                event = cursor_gates.get(group)
            if event is None:
                return "", 404
            try:
                if not event.wait(timeout=125):
                    return "", 504
                return jsonify({"items": [{"name": "later"}]})
            finally:
                with cursor_gates_lock:
                    cursor_gates.pop(group, None)
        # A percent-escaped cursor is rejected the way strict cursor parsers do.
        raw = _raw_query()
        raw_page = re.search(r"(?:^|&)page=([^&]*)", raw)
        # The regression query gets malformed JSON only on its continuation page.
        if request.args.get("group_by") == "stream_error" and request.args.get("page"):
            return "{", 200, {"Content-Type": "application/json"}
        if request.args.get("group_by") == "large_result":
            if request.args.get("page") == "large_page_2":
                names = ["large-result-100"]
                next_page = None
            else:
                names = [f"large-result-{i:03d}" for i in range(100)]
                next_page = "large_page_2"
            rows = [{"name": n, "wire_query": raw} for n in names]
            body = {"items": rows}
            if next_page is not None:
                body["next_page"] = next_page
            return jsonify(body)
        if raw_page and "%" in raw_page.group(1):
            return jsonify({"error": {"message": "The page token is invalid: percent-escaped cursor"}}), 400
        names, next_page = _cursor_pages.get(request.args.get("page", ""), ([], None))
        rows = [{"name": n, "wire_query": raw} for n in names]
        body = {"items": rows}
        if next_page is not None:
            body["next_page"] = next_page
        return jsonify(body)

    @app.get("/cursor/items_marker")
    def cursor_items_marker():
        names = ["M1", "M2", "M3", "M4", "M5"]
        marker = request.args.get("marker")
        if marker and marker not in names:
            return jsonify({"error": "invalid marker"}), 400
        start = names.index(marker) + 1 if marker else 0
        return jsonify([{"name": name, "wire_query": _raw_query()} for name in names[start:start + 2]])

    @app.get("/cursor/items_next_link")
    def cursor_items_next_link():
        names = ["L1", "L2", "L3", "L4", "L5"]
        start = request.args.get("pageToken", 0, type=int)
        rows = [{"name": name, "wire_query": _raw_query()} for name in names[start:start + 2]]
        links = [{"rel": "self", "href": request.url}]
        if start + 2 < len(names):
            href = f'{request.host_url.rstrip("/")}{request.path}?pageToken={start + 2}'
            links.append({"rel": "next", "href": href})
        return jsonify({"items": rows, "links": links})

    # ---- GraphQL pluggable cursor strategies (issue 684) --------------------

    @app.post("/graphql/keyset")
    def graphql_keyset():
        # keyset: filter comparator on the last row's sort key; empty rows terminate.
        body = request.get_json(silent=True) or {}
        query = body.get("query", "")
        m = re.search(r"rankGt:\s*(\d+)", query)
        after_rank = int(m.group(1)) if m else 0
        window = [t for t in _things if t["rank"] > after_rank][:2]
        nodes = [dict(t, wire_rank_gt=after_rank) for t in window]
        return jsonify({"data": {"kthings": {"nodes": nodes}}})

    @app.post("/graphql/offset")
    def graphql_offset():
        # offset: synthesised running row count; empty rows terminate.
        body = request.get_json(silent=True) or {}
        query = body.get("query", "")
        m = re.search(r"offset:\s*(\d+)", query)
        offset = int(m.group(1)) if m else 0
        window = _things[offset:offset + 2]
        nodes = [dict(t, wire_offset=offset) for t in window]
        return jsonify({"data": {"othings": {"nodes": nodes}}})

    @app.post("/graphql/pageinfo")
    def graphql_pageinfo():
        # page_info: Relay-strict - endCursor stays non-empty on the final
        # page, so only pageInfo.hasNextPage may terminate.
        body = request.get_json(silent=True) or {}
        query = body.get("query", "")
        m = re.search(r'after:\s*"c(\d+)"', query)
        start = (int(m.group(1)) + 1) if m else 0
        window = _things[start:start + 2]
        edges = []
        for i in range(len(window)):
            idx = start + i
            node = dict(_things[idx])
            node["wire_after"] = ("c" + m.group(1)) if m else ""
            edges.append({"node": node, "cursor": "c" + str(idx)})
        has_next = (start + 2) < len(_things)
        end_cursor = edges[-1]["cursor"] if edges else "c-terminal"
        return jsonify(
            {
                "data": {
                    "pthings": {
                        "edges": edges,
                        "pageInfo": {"hasNextPage": has_next, "endCursor": end_cursor},
                    }
                }
            }
        )

    # ---- schema_driven_xml archetypes --------------------------------------

    @app.get("/xml/ec2/volumes")
    def xml_ec2_volumes():
        # `state` is single-word (snake alias == wire) so its value projects; the
        # multi-word `volumeId`/`cidrBlock` exercise snake column-NAME aliasing.
        body = (
            "<DescribeVolumesResponse>"
            "<requestId>req-ec2-1</requestId>"
            "<volumeSet>"
            "<item><volumeId>vol-1</volumeId><size>8</size>"
            "<encrypted>true</encrypted><state>available</state>"
            "<cidrBlock>10.0.0.0/24</cidrBlock></item>"
            "<item><volumeId>vol-2</volumeId><size>16</size>"
            "<encrypted>false</encrypted><state>in-use</state>"
            "<cidrBlock>10.0.1.0/24</cidrBlock></item>"
            "</volumeSet>"
            "</DescribeVolumesResponse>"
        )
        return Response(body, mimetype="text/xml")

    @app.get("/xml/ec2/volumes_alias")
    def xml_ec2_volumes_alias():
        # Wire elements use EC2 locationName casing (volumeId, attachmentSet);
        # the spec's schema keys are the botocore member names (VolumeId,
        # Attachments) with xml: name overrides - the AWS provider shape. The
        # nested <attachmentSet> content exercises JSON stringification of a
        # complex value under a string-typed column.
        body = (
            "<DescribeVolumesResponse>"
            "<requestId>req-ec2-alias-1</requestId>"
            "<volumeSet>"
            "<item><volumeId>vol-a1</volumeId><size>8</size><state>available</state>"
            "<attachmentSet><item><instanceId>i-1</instanceId>"
            "<device>/dev/sda1</device></item></attachmentSet></item>"
            "<item><volumeId>vol-a2</volumeId><size>16</size><state>in-use</state>"
            "<attachmentSet/></item>"
            "</volumeSet>"
            "</DescribeVolumesResponse>"
        )
        return Response(body, mimetype="text/xml")

    @app.get("/xml/ec2/vpc")
    def xml_ec2_vpc():
        # CreateVpc-style singleton: the row lives under a named wrapper member
        # one level below the response root (walker singleton-unwrap regime).
        body = (
            "<CreateVpcResponse>"
            "<requestId>req-ec2-vpc-1</requestId>"
            "<vpc><vpcId>vpc-fixture-1</vpcId>"
            "<cidrBlock>10.99.0.0/16</cidrBlock><state>pending</state></vpc>"
            "</CreateVpcResponse>"
        )
        return Response(body, mimetype="text/xml")

    @app.get("/xml/ec2/volumes_empty_body")
    def xml_ec2_volumes_empty_body():
        # S3 CreateBucket-style: 200 with an empty body. The walker must yield
        # zero rows rather than an mxj EOF error.
        return Response("", mimetype="text/xml")

    @app.get("/xml/ec2/volumes_paged")
    def xml_ec2_volumes_paged():
        # Two-page fixture: page 1 carries a <nextToken> scalar sibling that the
        # schema_driven_xml transform must pass through for pagination to
        # traverse; page 2 is terminal (no token).
        if request.args.get("NextToken") == "xmltok-2":
            body = (
                "<DescribeVolumesResponse>"
                "<requestId>req-ec2-paged-2</requestId>"
                "<volumeSet>"
                "<item><volumeId>vol-p3</volumeId><size>32</size>"
                "<encrypted>true</encrypted><state>available</state>"
                "<cidrBlock>10.7.2.0/24</cidrBlock></item>"
                "</volumeSet>"
                "</DescribeVolumesResponse>"
            )
        else:
            body = (
                "<DescribeVolumesResponse>"
                "<requestId>req-ec2-paged-1</requestId>"
                "<volumeSet>"
                "<item><volumeId>vol-p1</volumeId><size>8</size>"
                "<encrypted>true</encrypted><state>available</state>"
                "<cidrBlock>10.7.0.0/24</cidrBlock></item>"
                "<item><volumeId>vol-p2</volumeId><size>16</size>"
                "<encrypted>false</encrypted><state>in-use</state>"
                "<cidrBlock>10.7.1.0/24</cidrBlock></item>"
                "</volumeSet>"
                "<nextToken>xmltok-2</nextToken>"
                "</DescribeVolumesResponse>"
            )
        return Response(body, mimetype="text/xml")

    @app.get("/xml/query/stacks")
    def xml_query_stacks():
        # `id`/`region` are single-word (value projects); `stackName` is multi-word
        # (column-NAME aliasing only, value null under the known any-sdk gap).
        body = (
            "<DescribeStacksResponse><DescribeStacksResult><Stacks>"
            "<member><id>s1</id><region>us-east-1</region><stackName>prod</stackName></member>"
            "<member><id>s2</id><region>us-west-2</region><stackName>dev</stackName></member>"
            "</Stacks></DescribeStacksResult></DescribeStacksResponse>"
        )
        return Response(body, mimetype="text/xml")

    @app.get("/xml/query/stacks_empty")
    def xml_query_stacks_empty():
        body = (
            "<DescribeStacksResponse><DescribeStacksResult>"
            "<Stacks/>"
            "</DescribeStacksResult></DescribeStacksResponse>"
        )
        return Response(body, mimetype="text/xml")

    @app.get("/xml/restxml/hostedzone")
    def xml_restxml_hostedzone():
        # `id`/`name` are single-word (value projects); `callerReference` is
        # multi-word (column-NAME aliasing only, value null under the known gap).
        body = (
            "<GetHostedZoneResponse>"
            "<id>Z1</id>"
            "<name>example.com</name>"
            "<callerReference>ref-1</callerReference>"
            "</GetHostedZoneResponse>"
        )
        return Response(body, mimetype="text/xml")

    return app


app = create_app()


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser()
    parser.add_argument("--port", type=int, default=1070)
    parser.add_argument("--host", default="0.0.0.0")
    args = parser.parse_args()
    app.run(host=args.host, port=args.port)
