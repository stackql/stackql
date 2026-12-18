*** Settings ***
Resource          ${CURDIR}/stackql.resource
Suite Setup       Wait For Server    http://127.0.0.1:${MOCKSERVER_PORT_NATIVE_TEST}/casing/echo
Test Teardown     Stackql Per Test Teardown
Documentation     EXEC plan building against methods whose 2xx response schema lacks a
...               property matching an exec parameter (stackql #705 / #726, any-sdk #132).
...               Before the any-sdk fix the parameter-only projected column carried a
...               nil schema wrapped into a non-nil interface, so plan build dereferenced
...               nil in GenerateSelectDML (SIGSEGV). A clean despatch is the assertion.

*** Test Cases ***
Exec Method Whose Response Omits The Exec Parameter Dispatches
    [Documentation]    The activate response is {status, requestId} with no id property;
    ...    the @id exec argument is admitted as a parameter-only projection.
    Should Stackql Exec Inline Equal Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec stackql_native_test.casing.activate.activate @id \= 'x';
    ...    The operation was despatched successfully

Exec Method Whose Response Omits The Exec Parameter Dispatches With Json Payload
    [Documentation]    stackql #726 shape: the same method with an @@json body.
    Should Stackql Exec Inline Equal Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec stackql_native_test.casing.activate.activate @id \= 'x' @@json \= '{"reason": "test"}';
    ...    The operation was despatched successfully

Exec Method Whose Response Omits The Exec Parameter Projects Response Row
    [Documentation]    The response body projects; the schema-less id column no longer
    ...    poisons the select tabulation.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select status, request_id from (exec stackql_native_test.casing.activate.activate @id \= 'x');
    ...    | ACTIVE | req-activate-1 |

Show Methods Lists Required Fields Of Referenced Request Body
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    show methods in stackql_native_test.coerce.purchases;
    ...    data__consent, data__domain

Show Insert Templates Referenced Request Body
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    show insert into stackql_native_test.coerce.purchases;
    ...    data__domain

Insert Sends Referenced Request Body
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_native_test.coerce.purchases(data__domain, data__consent) select 'new.example', '{"agreedBy":"203.0.113.5"}' returning echoed_body;
    ...    {"consent":{"agreedBy":"203.0.113.5"},"domain":"new.example"}

Insert Fails With Response Transform API Message
    Mutation Should Report Project Error
    ...    insert into stackql_native_test.graph.projects(data__name) select 'trigger-error';

Update Fails With Response Transform API Message
    Mutation Should Report Project Error
    ...    update stackql_native_test.graph.projects set data__name \= 'trigger-error' where id \= 'p1';

Show Insert Accepts Get Method Whose Name Contains Listings
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    show insert into stackql_native_test.coerce.listings;
    ...    INSERT INTO stackql_native_test.coerce.listings
    ...    stackql_output=csv

Show Methods Reports Why A Method Does Not Resolve
    Exec Error Should Include And Exclude
    ...    show methods in stackql_native_test.coerce.unread;
    ...    self_read_returns_data needs a get/select detail method
    ...    declares no method

*** Keywords ***
Mutation Should Report Project Error
    [Arguments]    ${query}
    Exec Error Should Include And Exclude
    ...    ${query}
    ...    no match found for pattern "^(no_graphql_errors)$" in input "graphql error: Project name is not available"
    ...    The operation was despatched successfully

Exec Error Should Include And Exclude
    [Arguments]    ${query}    ${expected}    ${unexpected}
    Should StackQL Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    ${query}
    ...    ${expected}
    ...    stderr=${OUTPUT DIR}/${TEST NAME}.stderr
    ${stderr} =    Get File    ${OUTPUT DIR}/${TEST NAME}.stderr
    Should Not Contain    ${stderr}    ${unexpected}
