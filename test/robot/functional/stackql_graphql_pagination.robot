*** Settings ***
Resource          ${CURDIR}/stackql.resource
Test Teardown     Stackql Per Test Teardown
Documentation     GraphQL acquire path against the no-auth stackql_native_test mock:
...               any-sdk cursor_after pagination and LIMIT push-down (first: N).
...               The mock reflects wire page args into each node (wire_first /
...               wire_after) so wire shape is asserted from STDOUT.

*** Test Cases ***
GraphQL Response Transform Applies Before Selection And Pagination
    [Documentation]    Regression for https://github.com/stackql-labs/omnisdk/issues/37.
    ...    Selection, cursor and termination paths exist only in the transformed reply.
    ...    Assert every row and the cursors sent on pages two and three; the final
    ...    non-empty cursor must terminate via the transformed hasNextPage flag.
    [Timeout]    60 seconds
    Should StackQL Exec Inline Equal
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, rank, wire_after from stackql_native_test.graph.transformed_things order by rank limit 100;
    ...    name,rank,wire_after\nred,1,\ngreen,2,\nblue,3,c1\nyellow,4,c1\npurple,5,c3
    ...    stackql_output=csv

GraphQL Cursor Pagination Returns All Pages
    [Documentation]    The mock serves two things per page; the reader follows endCursor until exhausted.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, rank from stackql_native_test.graph.things order by rank limit 100;
    ...    purple

GraphQL Limit Pushed Into Query First Arg
    [Documentation]    SQL LIMIT 42 renders as `first: 42` in the wire query; the mock reflects it as wire_first.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_first from stackql_native_test.graph.things limit 42;
    ...    42

GraphQL Pagination Follows Cursor In Wire Request
    [Documentation]    Subsequent pages carry the Relay-style after: cursor; the mock reflects it as wire_after.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_after from stackql_native_test.graph.things limit 42;
    ...    c1

GraphQL Omitted Optional Argument Pages Without It
    [Documentation]    Regression for https://github.com/stackql-labs/omnisdk/issues/79.
    ...    Follow both cursors without supplying name_prefix.
    Should StackQL Exec Inline Equal
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, rank, wire_after from stackql_native_test.graph.optional_things order by rank;
    ...    name,rank,wire_after\nred,1,\ngreen,2,\nblue,3,c1\nyellow,4,c1\npurple,5,c3
    ...    stackql_output=csv

GraphQL Declared Limit Argument Omitted Without SQL LIMIT
    [Documentation]    Regression for https://github.com/stackql-labs/omnisdk/issues/80.
    ...    Without SQL LIMIT, every page omits first.
    Should StackQL Exec Inline Equal
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, wire_first from stackql_native_test.graph.optional_things order by rank;
    ...    name,wire_first\nred,0\ngreen,0\nblue,0\nyellow,0\npurple,0
    ...    stackql_output=csv

# ===========================================================================
# Issue #684: pluggable cursor strategies (keyset / offset / page_info); each
# mock endpoint reflects the strategy-specific wire argument into the rows.
# ===========================================================================

GraphQL Keyset Strategy Traverses All Pages
    [Documentation]    keyset injects a rankGt comparator on the last row's sort key;
    ...                termination is an empty row array.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, rank from stackql_native_test.graph.keyset_things order by rank limit 100;
    ...    purple

GraphQL Keyset Strategy Advances Comparator On The Wire
    [Documentation]    The third page's request carried rankGt: 4 (the last rank of page two).
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_native_test.graph.keyset_things where wire_rank_gt \= 4 limit 100;
    ...    purple

GraphQL Offset Strategy Traverses All Pages
    [Documentation]    offset substitutes a client-side running row count; termination is
    ...                an empty row array (or a short page under the configured pageSize).
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, rank from stackql_native_test.graph.offset_things order by rank limit 100;
    ...    purple

GraphQL Offset Strategy Advances Offset On The Wire
    [Documentation]    The third page's request carried offset: 4 (rows already returned).
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_native_test.graph.offset_things where wire_offset \= 4 limit 100;
    ...    purple

GraphQL PageInfo Strategy Terminates On HasNextPage Flag
    [Documentation]    Relay-strict: endCursor stays non-empty on the final page, so
    ...                completing the traversal proves pageInfo.hasNextPage terminated.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, rank from stackql_native_test.graph.pageinfo_things order by rank limit 100;
    ...    purple

GraphQL PageInfo Strategy Follows EndCursor On The Wire
    [Documentation]    The third page's request carried after: "c3" (page two's endCursor).
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_native_test.graph.pageinfo_things where wire_after \= 'c3' limit 100;
    ...    purple
