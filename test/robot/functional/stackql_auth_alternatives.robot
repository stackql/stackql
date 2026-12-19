*** Settings ***
Resource          ${CURDIR}/stackql.resource
Test Teardown     Stackql Per Test Teardown
Documentation     config.auth.alternatives via omnisdk, against the local native_test
...               mock. The provider doc declares basic, then bearer, with
...               selection: exclusive. The mock answers 401 unless the request
...               carries a fixture credential, and echoes the scheme it accepted.

*** Variables ***
${ALTERNATIVES_SELECT}          select scheme from stackql_auth_alternatives_testing.alternatives.things;
${ALTERNATIVES_AUTH_RUNTIME}     {"stackql_auth_alternatives_testing":{"type":"bearer","credentialsenvvar":"STACKQL_ALTERNATIVES_TESTING_TOKEN"}}

*** Test Cases ***
Auth Alternatives Use The Alternative Whose Credentials Are Set
    Set Alternatives Env Credentials    token=${True}
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${EMPTY}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    ${ALTERNATIVES_SELECT}
    ...    | bearer |

Auth Alternatives Partial Primary Fails Naming The Missing Variable
    Set Alternatives Env Credentials    username=${True}    token=${True}
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${EMPTY}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    ${ALTERNATIVES_SELECT}
    ...    basic credentials are incomplete: STACKQL_ALTERNATIVES_TESTING_PASSWORD not set

Auth Alternatives Exclusive Rejects Two Complete Sets Unless Runtime Auth Is Given
    Set Alternatives Env Credentials    username=${True}    password=${True}    token=${True}
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${EMPTY}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    ${ALTERNATIVES_SELECT}
    ...    takes one auth method, but credentials for basic, bearer are all set
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${ALTERNATIVES_AUTH_RUNTIME}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    ${ALTERNATIVES_SELECT}
    ...    | bearer |

Auth Alternatives Show Extended Providers Reports The Selected Method
    Set Alternatives Env Credentials    token=${True}
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${EMPTY}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    show extended providers;
    ...    stackql_auth_alternatives_testing,v0.1.0,bearer
    ...    stackql_output=csv

Auth Alternatives MCP Reload Credentials Reports The Selected Method
    [Documentation]    The env file supplies only the alternative's token; the reload
    ...                reports the method omnisdk selects, and the query uses it.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${env_file}=    Set Variable    ${CURDIR}${/}tmp${/}mcp-reload-alternatives.env
    ${child_env}=    Evaluate    {"STACKQL_ALTERNATIVES_TESTING_USERNAME": None, "STACKQL_ALTERNATIVES_TESTING_PASSWORD": None, "STACKQL_ALTERNATIVES_TESTING_TOKEN": None}
    ${steps}=    Evaluate    [{"write_env": {"STACKQL_ALTERNATIVES_TESTING_TOKEN": "stackql-alternatives-testing-token"}}, {"call": "reload_credentials", "args": {"provider": "stackql_auth_alternatives_testing"}, "as": "reload"}, {"call": "run_select_query", "args": {"sql": $ALTERNATIVES_SELECT}, "as": "select"}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_credential_script($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $env_file, $child_env, $steps)    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    Should Contain        ${result['reload']}    | bearer | false |  | stackql_auth_alternatives_testing | document | ok |
    Should Not Contain    ${result['reload']}    stackql-alternatives-testing-token
    Should Contain        ${result['select']}    bearer
    Should Not Contain    ${result['select']}    isError=true
    Should Be Equal As Integers    ${result['returncode']}    0

*** Keywords ***
Set Alternatives Env Credentials
    [Arguments]    ${username}=${False}    ${password}=${False}    ${token}=${False}
    Set Or Remove Environment Variable    STACKQL_ALTERNATIVES_TESTING_USERNAME    ${username}    stackql-alternatives-testing-user
    Set Or Remove Environment Variable    STACKQL_ALTERNATIVES_TESTING_PASSWORD    ${password}    stackql-alternatives-testing-password
    Set Or Remove Environment Variable    STACKQL_ALTERNATIVES_TESTING_TOKEN    ${token}    stackql-alternatives-testing-token

Set Or Remove Environment Variable
    [Arguments]    ${name}    ${present}    ${value}
    IF    ${present}
        Set Environment Variable    ${name}    ${value}
    ELSE
        Remove Environment Variable    ${name}
    END
