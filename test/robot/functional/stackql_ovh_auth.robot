*** Settings ***
Resource          ${CURDIR}/stackql.resource
Test Teardown     Stackql Per Test Teardown
Documentation     OVH request signing (ovh_signing_v1) via omnisdk, against the local
...               native_test mock. The mock serves its clock an hour ahead at
...               /1.0/auth/time and answers 401 unless X-Ovh-Signature matches the
...               URL, body and timestamp it received, so a returned row or a
...               despatched insert proves the signature. The provider doc names the
...               key env vars, so the Doc Level cases run with no --auth argument.

*** Variables ***
${OVH_TEST_APPLICATION_KEY}       stackql-ovh-testing-application-key
${OVH_TEST_CONSUMER_KEY}          stackql-ovh-testing-consumer-key
${OVH_RUNTIME_APPLICATION_KEY}    stackql-ovh-runtime-application-key
${OVH_AUTH_RUNTIME_KEY}           {"stackql_ovh_testing":{"type":"ovh_signing_v1","application_key":"${OVH_RUNTIME_APPLICATION_KEY}","application_secret_env_var":"STACKQL_OVH_TESTING_APPLICATION_SECRET","consumer_key_env_var":"STACKQL_OVH_TESTING_CONSUMER_KEY"}}
${OVH_AUTH_PARTIAL}               {"stackql_ovh_testing":{"type":"ovh_signing_v1","application_key":"${OVH_RUNTIME_APPLICATION_KEY}"}}

*** Test Cases ***
OVH Signing Doc Level Env Vars GET Signs With The Server Clock
    Set OVH Env Credentials
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${EMPTY}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, application_key, consumer_key from stackql_ovh_testing.signing.things;
    ...    thing-1 | ${OVH_TEST_APPLICATION_KEY} | ${OVH_TEST_CONSUMER_KEY}

OVH Signing Doc Level Env Vars POST Signs The Body Sent
    Set OVH Env Credentials
    Should Stackql Exec Inline Equal Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${EMPTY}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_ovh_testing.signing.things(data__name) values ('thing-new');
    ...    The operation was despatched successfully

OVH Signing Runtime Auth Wins Over Doc Level Env Vars
    Set OVH Env Credentials
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${OVH_AUTH_RUNTIME_KEY}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name, application_key, consumer_key from stackql_ovh_testing.signing.things;
    ...    thing-1 | ${OVH_RUNTIME_APPLICATION_KEY} | ${OVH_TEST_CONSUMER_KEY}

OVH Signing Partial Runtime Keys Fail Fast Naming The Missing Keys
    [Documentation]    An --auth naming ovh_signing_v1 supplies the whole key set; the
    ...                doc's env vars are not mixed in, so the missing keys are named.
    Set OVH Env Credentials
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${OVH_AUTH_PARTIAL}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_ovh_testing.signing.things;
    ...    cannot compose OVH signing credentials: application_secret, consumer_key not set

OVH Signing Doc Level Keys Fail Fast When Consumer Key Env Var Unset
    Set OVH Env Credentials
    Remove Environment Variable    STACKQL_OVH_TESTING_CONSUMER_KEY
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${EMPTY}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select name from stackql_ovh_testing.signing.things;
    ...    cannot compose OVH signing credentials: STACKQL_OVH_TESTING_CONSUMER_KEY not set

*** Keywords ***
Set OVH Env Credentials
    Set Environment Variable    STACKQL_OVH_TESTING_APPLICATION_KEY    ${OVH_TEST_APPLICATION_KEY}
    Set Environment Variable    STACKQL_OVH_TESTING_APPLICATION_SECRET    stackql-ovh-testing-application-secret
    Set Environment Variable    STACKQL_OVH_TESTING_CONSUMER_KEY    ${OVH_TEST_CONSUMER_KEY}
