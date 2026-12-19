*** Settings ***
Resource          ${CURDIR}/stackql.resource
Test Teardown     Stackql Per Test Teardown
Test Timeout      130 seconds
Documentation     any-sdk page_number REST pagination (issue 684) via the no-auth
...               stackql_native_test.paged service. The mock serves three pages of
...               two items; each row carries wire_page so traversal is asserted
...               from STDOUT. The unterminated resource omits total_pages.
...               Also: Link-header pagination (any-sdk #123) via the linked service and
...               requestToken.encoding none (any-sdk #121) via the cursor service.

*** Test Cases ***
Page Number Pagination Traverses All Pages
    [Documentation]    paged-item-6 is only served on page 3, so its presence proves
    ...                the reader followed page 1 -> 2 -> 3 and stopped at total_pages.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, idx from stackql_native_test.paged.items order by idx;
    ...    paged-item-6
    ...    timeout=120s
    ...    on_timeout=terminate

Page Number Pagination Requests Successive Pages On The Wire
    [Documentation]    The mock stamps each row with the page it served it on; rows
    ...                with wire_page 3 prove the third wire request carried page=3.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_native_test.paged.items where wire_page \= 3 order by idx;
    ...    paged-item-5
    ...    timeout=120s
    ...    on_timeout=terminate

Page Number Pagination From Zero Reads First Page
    ${output} =    Run Pagination Query
    ...    select name, wire_page from stackql_native_test.paged.items_zero_based order by name;
    Should Contain    ${output.stdout.splitlines()}    zero-item-1,0

Page Number Pagination Missing Terminator Stops After One Page
    [Documentation]    Negative case: no total_pages terminator, so exactly one page
    ...                (2 rows) is fetched - never an infinite loop.
    [Timeout]    130 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select count(*) as unterminated_row_tally from stackql_native_test.paged.items_unterminated;
    ...    |${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}2${SPACE}|
    ...    timeout=120s
    ...    on_timeout=terminate

Link Header Pagination Response Token Only Traverses All Pages
    [Documentation]    any-sdk #123: responseToken {key: link, location: header} alone
    ...                drives traversal; the Link URL replaces the request URL. DB6 is
    ...                only served on page 3 and rows carry the page they came from.
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_page from stackql_native_test.linked.items order by name;
    ...    | DB6${SPACE}${SPACE}|${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}3 |
    ...    timeout=120s
    ...    on_timeout=terminate

Link Header Pagination With Query Request Token Follows Link Verbatim
    [Documentation]    A declared query requestToken (fromName) is ignored for the Link
    ...                scheme: the mock sees ?fromName=DB3 from the Link URL, never a
    ...                percent-encoded URL stuffed into fromName.
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_page, wire_query from stackql_native_test.linked.items_query_token order by name;
    ...    | DB4${SPACE}${SPACE}|${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}2 | fromName\=DB3 |
    ...    timeout=120s
    ...    on_timeout=terminate

Link Header Pagination Algorithm On Differently Named Header Traverses
    [Documentation]    algorithm link_header_next reads the next URL from X-Next-Page.
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_page from stackql_native_test.linked.items_xnext order by name;
    ...    | DB6${SPACE}${SPACE}|${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}3 |
    ...    timeout=120s
    ...    on_timeout=terminate

Link Header Pagination Stops When Final Page Has No Link
    [Documentation]    Negative: page 3 carries no Link, so exactly 6 rows and the run
    ...                completes (the timeout guards against the old worker-goroutine hang).
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select count(*) as linked_row_tally from stackql_native_test.linked.items;
    ...    |${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}6 |
    ...    timeout=120s
    ...    on_timeout=terminate

Link Header Pagination Ignores Prev Only Link
    [Documentation]    Negative: a Link header carrying only rel="prev" yields one page.
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select count(*) as prev_only_row_tally from stackql_native_test.linked.items_prev_only;
    ...    |${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}2 |
    ...    timeout=120s
    ...    on_timeout=terminate

Header Token Pagination Sent Back As Request Header Traverses All Pages
    [Documentation]    The next cursor is a bare token in X-Pagination-Cursor-Next, sent back
    ...                as the X-Pagination-Cursor request header. DB6 is only served on page 3.
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_page from stackql_native_test.linked.items_header_cursor order by name;
    ...    | DB6${SPACE}${SPACE}|${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}3 |
    ...    timeout=120s
    ...    on_timeout=terminate

Header Token Pagination Sent Back As Query Parameter Stops On Empty Header
    [Documentation]    X-Next-Page carries the next page as a bare token, sent back as ?page=,
    ...                and is empty on the last page (the GitLab shape). DB6 is only on page 3.
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_page, wire_query from stackql_native_test.linked.items_header_page order by name;
    ...    | DB6${SPACE}${SPACE}|${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}3 | page\=DB5${SPACE}${SPACE}${SPACE}|
    ...    timeout=120s
    ...    on_timeout=terminate

Cursor Request Token Encoding None Sends Cursor Verbatim
    [Documentation]    any-sdk #121: requestToken.encoding none appends the base64-padded
    ...                cursor as issued (page=page_AAAA==), so all three pages traverse.
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_query from stackql_native_test.cursor.items order by name;
    ...    | C6${SPACE}${SPACE}${SPACE}| page\=page_BBBB\=\= |
    ...    timeout=120s
    ...    on_timeout=terminate

Cursor Request Token Default Encoding Unchanged
    [Documentation]    Negative (default byte-identical): without encoding the cursor is
    ...                percent-escaped, the mock 400s the second page, and only the first
    ...                page of rows returns with the mock's message on stderr.
    [Timeout]    120 seconds
    Should Stackql Exec Inline Contain Both Streams
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select count(*) as default_encoding_row_tally from stackql_native_test.cursor.items_default_encoding;
    ...    |${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}2 |
    ...    The page token is invalid
    ...    timeout=120s
    ...    on_timeout=terminate

Marker Pagination From Last Element Traverses To Empty Page
    ${output} =    Run Pagination Query
    ...    select name, wire_query from stackql_native_test.cursor.items_marker order by name;
    Should Contain    ${output.stdout.splitlines()}    M5,marker\=M4

Next Link Filter Pagination Follows Rel Next
    ${output} =    Run Pagination Query
    ...    select name, wire_query from stackql_native_test.cursor.items_next_link order by name;
    Should Contain    ${output.stdout.splitlines()}    L5,pageToken\=4

Unsupported Token Filter Fails At Plan Time
    ${output} =    Run Pagination Query
    ...    select name from stackql_native_test.cursor.items_bad_filter;
    Should Contain    ${output.stderr}    jsonpath: unsupported filter
    Should Be Empty    ${output.stdout}

JSON Pagination Produces One Projected Document Across Output Batches
    [Documentation]    The first provider page supplies 100 rows and the continuation
    ...                supplies one. JSON stdout must parse once, contain 101 ordered
    ...                rows, and expose only the requested projection.
    [Timeout]    120 seconds
    ${output} =    Run Stackql Exec Command No Errors
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_native_test.cursor.items where group_by \= 'large_result' order by name;
    ...    stackql_output=json
    ...    timeout=120s
    ...    on_timeout=terminate
    ${rows} =    Evaluate    json.loads($output.stdout)    modules=json
    ${expected} =    Evaluate    [{"name": f"large-result-{i:03d}"} for i in range(101)]
    Should Be Equal    ${rows}    ${expected}

JSON Pagination Stream Failure Retains Exact Partial Projection
    [Documentation]    A malformed second page fails after the first page's two rows.
    ...                Stdout remains one parseable JSON array containing only the
    ...                requested name projection, while stderr reports the stream error.
    [Timeout]    120 seconds
    ${output} =    Run Stackql Exec Command No Errors
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_native_test.cursor.items where group_by \= 'stream_error' order by name;
    ...    stackql_output=json
    ...    timeout=120s
    ...    on_timeout=terminate
    ${rows} =    Evaluate    json.loads($output.stdout)    modules=json
    ${expected} =    Evaluate    [{"name": "C1"}, {"name": "C2"}]
    Should Be Equal    ${rows}    ${expected}
    Should Contain    ${output.stderr}    unexpected EOF

CSV Pagination Stream Failure Flushes Completed Rows
    [Documentation]    The first cursor page completes before the mock returns malformed
    ...                JSON for the second page. CSV stdout must retain its header and both
    ...                rows, while stderr still reports the stream failure.
    [Timeout]    120 seconds
    ${output} =    Run Stackql Exec Command No Errors
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_native_test.cursor.items_default_encoding where group_by \= 'stream_error';
    ...    stackql_output=csv
    ...    timeout=120s
    ...    on_timeout=terminate
    ${rows} =    Evaluate    list(csv.reader(io.StringIO($output.stdout)))    modules=csv,io
    Length Should Be    ${rows}    3
    Should Be Equal As Strings    ${rows}[0][0]    name
    Should Be Equal As Strings    ${rows}[1][0]    C1
    Should Be Equal As Strings    ${rows}[2][0]    C2
    Should Contain    ${output.stderr}    unexpected EOF

Cursor Request Token Encoding None Keeps Other Parameters Escaped
    [Documentation]    Only the cursor is verbatim: a second query parameter containing a
    ...                space is still percent-encoded alongside it.
    [Timeout]    120 seconds
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_query from stackql_native_test.cursor.items where group_by \= 'project id' order by name;
    ...    group_by\=project+id&page\=page_AAAA\=\=
    ...    timeout=120s
    ...    on_timeout=terminate

Output Formats Emit A Complete Record Before The Next Page
    [Template]    Output Is Visible Before Page Release
    json     [{"name":"early"}                          ,{"name":"later"}]
    jsonl    {"name":"early"}\n                         {"name":"later"}\n
    csv      name\nearly\n                              later\n
    text     name\nearly\n                              later\n
    pptext   name\nearly\n                              later\n

*** Keywords ***
Run Pagination Query
    [Arguments]    ${query}
    ${output} =    Run Stackql Exec Command No Errors
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    ${query}
    ...    stackql_output=csv
    ...    timeout=120s
    ...    on_timeout=terminate
    RETURN    ${output}

Output Is Visible Before Page Release
    [Arguments]    ${format}    ${prefix}    ${suffix}
    ${gate}=    Evaluate    "eager-" + uuid.uuid4().hex    modules=uuid
    ${result}=    Run Stackql Exec With Gated Output
    ...    http://127.0.0.1:${MOCKSERVER_PORT_NATIVE_TEST}/cursor/release/${gate}
    ...    ${prefix}
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_native_test.cursor.items where group_by \= '${gate}';
    ...    stackql_output=${format}
    ...    stdout=${CURDIR}${/}tmp${/}${gate}.out
    ${expected}=    Set Variable    ${prefix}${suffix}
    ${expected}=    Evaluate    $expected.rstrip(chr(10))
    Should Be Equal    ${result.stdout}    ${expected}
