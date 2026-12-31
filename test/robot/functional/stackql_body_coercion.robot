*** Settings ***
Resource          ${CURDIR}/stackql.resource
Test Teardown     Stackql Per Test Teardown
Documentation     Schema-driven request body coercion (any-sdk #129, stackql #725) via the
...               no-auth stackql_native_test.coerce service. Body values are converted to
...               the schema-declared type at marshal time: string -> number / integer /
...               boolean, numeric -> string for string-typed properties. The mock echoes
...               the raw received body, surfaced through RETURNING, so each case asserts
...               the exact wire bytes. Unparseable or fractional-for-integer values fail
...               before any request is sent.

*** Test Cases ***
Update Set String Literals Coerced To Number And Boolean
    [Documentation]    SET values arrive as strings on the update path; the schema types
    ...    number / boolean make them unquoted on the wire (the stackql #725 repro).
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    update stackql_native_test.coerce.settings set data__backup_period_in_hours \= '24', data__enabled \= 'true' where service_id \= 'svc-1' returning echoed_body;
    ...    {"backupPeriodInHours":24,"enabled":true}

Update Pinned Merge Patch Sends Object Body
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    update stackql_native_test.coerce.config_maps set data__data \= '{"k2":"v2"}' where name \= 'it-cm' returning echoed_body;
    ...    {"data":{"k2":"v2"}}

Replace Set String Literals Coerced To Number And Boolean
    [Documentation]    The PUT (REPLACE) path sends the same coerced shape.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    replace stackql_native_test.coerce.settings set data__backup_period_in_hours \= '24', data__enabled \= 'true' where service_id \= 'svc-2' returning echoed_body;
    ...    {"backupPeriodInHours":24,"enabled":true}

Update Numeric Literal For String Property Sent Quoted
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    update stackql_native_test.coerce.settings set data__label \= 12 where service_id \= 'svc-1' returning echoed_body;
    ...    {"label":"12"}

Insert Typed Literals Unchanged
    [Documentation]    INSERT already carried typed values; coercion is a no-op on them.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_native_test.coerce.settings (data__backup_period_in_hours, data__enabled, data__label, data__retry_count) select 24, true, 'x', 3 returning echoed_body;
    ...    {"backupPeriodInHours":24,"enabled":true,"label":"x","retryCount":3}

Exec Json Payload Number Property Validates
    [Documentation]    IsFloat accepts OpenAPI type number, so a JSON number no longer
    ...    fails validation as "expected float64 but is float64".
    Should Stackql Exec Inline Equal Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec stackql_native_test.coerce.settings.update @serviceId \= 'svc-3' @@json \= '{"backupPeriodInHours": 24}';
    ...    The operation was despatched successfully

Exec Json Payload Integral Value For Integer Property Validates
    [Documentation]    stackql #725 follow-through: JSON numbers unmarshal as float64, so
    ...    an integral value must satisfy a type integer property.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_body from (exec stackql_native_test.coerce.settings.update @serviceId \= 'svc-3' @@json \= '{"backupPeriodInHours": 24, "retryCount": 3}');
    ...    {"backupPeriodInHours":24,"retryCount":3}

Exec Bare Boolean Literal Argument Sent As JSON Boolean
    [Documentation]    stackql #924: a bare true is an EXEC argument value, as it is in SET and
    ...    INSERT; it reaches the wire as a JSON boolean, the same as the quoted form.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_body from (exec stackql_native_test.coerce.settings.update @serviceId \= 'svc-3', @enabled \= true, @label \= 'on');
    ...    {"enabled":true,"label":"on"}

Exec Bare False Literal Argument Sent As JSON Boolean
    [Documentation]    stackql #924: a bare FALSE (any case) is an EXEC argument value.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_body from (exec stackql_native_test.coerce.settings.update @serviceId \= 'svc-3', @enabled \= FALSE);
    ...    {"enabled":false}

Exec Json Payload Fractional Value For Integer Property Rejected
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec stackql_native_test.coerce.settings.update @serviceId \= 'svc-3' @@json \= '{"retryCount": 3.5}';
    ...    request body key 'retryCount': value '3.5' cannot be coerced to schema type 'integer'

Update Unparseable String For Number Property Fails Before Request
    [Documentation]    Negative: the coercion error names the wire key and schema type;
    ...    no request reaches the mock.
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    update stackql_native_test.coerce.settings set data__backup_period_in_hours \= 'abc' where service_id \= 'svc-1' returning echoed_body;
    ...    request body key 'backupPeriodInHours': value 'abc' cannot be coerced to schema type 'number'

Update Fractional String For Integer Property Fails Before Request
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    update stackql_native_test.coerce.settings set data__retry_count \= '1.5' where service_id \= 'svc-1' returning echoed_body;
    ...    request body key 'retryCount': value '1.5' cannot be coerced to schema type 'integer'

Update String Literal Escaped Quote Round Trips
    [Documentation]    stackql #1019: backslashes in string literals survive translation and
    ...    wire serialisation; the mock echoes the exact bytes received.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    update stackql_native_test.coerce.settings set data__label \= 'a\x5c\x5c"b' where service_id \= 'svc-1' returning echoed_body;
    ...    {"label":"a\x5c\x5c\x5c"b"}

Replace Empty String Satisfies Required Body Field
    [Documentation]    omnisdk #115: an explicit '' on a required body field counts as
    ...    supplied and is sent as "".
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    replace stackql_native_test.coerce.roles set data__name \= 'n', data__filter_predicate \= '' where id \= 'r1' returning echoed_body;
    ...    {"filterPredicate":"","name":"n"}

Replace Empty Path Parameter Reported Empty
    [Documentation]    omnisdk #115: an empty path parameter cannot form the URL; the
    ...    error says it is empty.
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    replace stackql_native_test.coerce.roles set data__name \= 'n', data__filter_predicate \= 'x' where id \= '' returning echoed_body;
    ...    id is empty
