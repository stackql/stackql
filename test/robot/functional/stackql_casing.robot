*** Settings ***
Resource          ${CURDIR}/stackql.resource
Test Teardown     Stackql Per Test Teardown
Documentation     Functional coverage for the any-sdk casing engine, exercised through the
...               no-auth stackql_native_test provider against the local native_test flask
...               echo mock. Three behaviours are wired end-to-end: (1) config.snake_case_aliases
...               renames response columns to snake_case and the multi-word column VALUE
...               projects via any-sdk GetWireName (issue 108); (2) a snake_case WHERE key is
...               reverse-resolved to its PascalCase wire parameter via the native-casing param
...               set (issue 109); (3) PascalCase wire request parameters are transmitted as
...               declared. Both snake and wire WHERE forms are accepted. The tail of the
...               suite covers any-sdk #131 / #119 surface parity: hyphenated and
...               acronym-headed wire names, snake body keys, presentation under
...               SHOW, body-less EXEC, wire-spelled projections and the wire-spelling
...               backward-compatibility block.

*** Test Cases ***
Snake Case Join Source Projects Native Response Field
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select target.echoed_query from stackql_native_test.casing.echo source inner join stackql_native_test.casing.echo_strict target on target.vpc_id \= source.vpc_id where source.vpc_id \= 'vpc-join';
    ...    VpcId\=vpc-join

Snake Case Join Retains Request Only Destination Column
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select target.vpc_id, target.echoed_query from stackql_native_test.casing.echo source inner join stackql_native_test.casing.echo_request_only target on target.vpc_id \= source.vpc_id where source.vpc_id \= 'vpc-request-only';
    ...    VpcId\=vpc-request-only

Single Word Native Parameter Has One SQL Column
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo_filter where filter \= 'SERVICE_CONTROL_POLICY';
    ...    Filter\=SERVICE_CONTROL_POLICY

Bracketed Query Parameter Sends Where Value
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo_bracket where "statuses[]" \= 'resolved';
    ...    statuses%5B%5D\=resolved

Bracketed Member Query Parameter Sends Where Value
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo_bracket where "filter[name]" \= 'web';
    ...    filter%5Bname%5D\=web

Query Parameter Name That Cannot Form A Placeholder Fails
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo_bracket where "@id" \= 'x';
    ...    cannot form a placeholder

Snake Case Aliases Multi Word Response Column Projects Value
    [Documentation]    Wire field VpcId is exposed as snake_case column vpc_id and its VALUE
    ...    (echoed back by the mock) now projects via GetWireName (issue 108) instead of NULL.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select vpc_id from stackql_native_test.casing.echo where VpcId \= 'vpc-77';
    ...    vpc-77

Snake Case Aliases Single Word Column Projects Value
    [Documentation]    echoed_query (snake alias == wire name) projects its value normally.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo where VpcId \= 'abc123';
    ...    abc123

Snake Case Where Key Resolves To Wire Parameter
    [Documentation]    A snake_case WHERE key (vpc_id) reaches the wire as its PascalCase
    ...    parameter VpcId (issue 109), reverse-resolved via the native-casing param set.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo where vpc_id \= 'v1';
    ...    VpcId\=v1

Snake Case Multiple Where Keys Resolve To Wire
    [Documentation]    Two snake_case WHERE keys both reverse-resolve to their wire parameters.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo where vpc_id \= 'v1' and subnet_id \= 's9';
    ...    SubnetId\=s9

Pascal Case Wire Parameter Transmitted As Declared
    [Documentation]    The VpcId query parameter reaches the wire with its declared PascalCase name.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo where VpcId \= 'abc123';
    ...    VpcId\=abc123

Multiple Pascal Case Wire Parameters Transmitted
    [Documentation]    Two PascalCase wire parameters in one WHERE both reach the wire.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo where VpcId \= 'abc123' and SubnetId \= 'sub-9';
    ...    SubnetId\=sub-9

Describe Extended Shows Snake Case Aliases
    [Documentation]    DESCRIBE surfaces the same snake aliases as SELECT: wire VpcId
    ...    renders as vpc_id (any-sdk ToDescriptionMap parity fix).
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    describe extended stackql_native_test.casing.echo;
    ...    vpc_id

Describe Extended Snake Case Aliases Carry Descriptions
    [Documentation]    DESCRIBE EXTENDED lists each response property's description
    ...    against its snake alias column (stackql#993).
    Should StackQL Exec Inline Equal
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    describe extended stackql_native_test.casing.access_keys;
    ...    name,type,description\naccess_key_id,string,Access key identifier\nstatus,string,Key status\nuser_name,string,IAM user that owns the key
    ...    stackql_output=csv

Select Star Projects Snake Aliased Values
    [Documentation]    SELECT * expands to snake-aliased columns (any-sdk GetAllColumns
    ...    parity fix). Before the fix the wire-cased identifiers resolved as string
    ...    literals on a case-sensitive backend and every value projected as its own
    ...    column name; the assertion checks the echoed VALUE, not the header.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select * from stackql_native_test.casing.echo where VpcId \= 'star-val-1';
    ...    star-val-1

Snake Case Where Key Satisfies Required Wire Parameter
    [Documentation]    Method routing accepts a snake key for a REQUIRED wire param
    ...    (any-sdk parameterMatch reverse-casing fix): echo_strict requires VpcId and
    ...    the SQL supplies vpc_id; the echoed wire query proves both routing and
    ...    request construction re-keyed it.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo_strict where vpc_id \= 'req-9';
    ...    VpcId\=req-9

Base Fallback Body Sent When No Body Params
    [Documentation]    A method with request.base '{}' and no SQL-supplied body fields
    ...    sends the base bytes verbatim (the aws-json no-input pattern); the mock
    ...    echoes the received body.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_body, ok from stackql_native_test.casing.echo_post;
    ...    {}

Select Body Input Is Not Reapplied As Row Filter
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select model, echoed_body from stackql_native_test.casing.echo_resolved where model \= 'jev-latest' and state \= 'open';
    ...    jev-1.13.0

Select Data Prefixed Body Input Is Not Reapplied As Row Filter
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select model, echoed_body from stackql_native_test.casing.echo_resolved where data__model \= 'jev-latest' and data__state \= 'open';
    ...    jev-1.13.0

Boolean Column Compares Equal To One And True
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_body, ok from stackql_native_test.casing.echo_post where ok \= 1 and ok \= true;
    ...    {}

Snake Case Alias Keeps Declared Field Over Undeclared Duplicate
    Should StackQL Exec Inline Equal
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select identifier, pool_mode, connection_string from stackql_native_test.casing.pooler_configs;
    ...    identifier,pool_mode,connection_string\nref-1,transaction,postgresql://snake
    ...    stackql_output=csv

Snake Case Query Parameter Alias Pushed Down With Detail Method First
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select id, echoed_query from stackql_native_test.casing.agents where group_id \= 'decent_dropsy';
    ...    groupId\=decent_dropsy

Snake Case Alias Of Dotted Query Parameter Sends Wire Name
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo_dotted where date_from \= '2026-01-01';
    ...    date.from\=2026-01-01

Hyphenated Wire Header Resolves From Snake Where Key
    [Documentation]    any-sdk #119: ToSnake treats '-' as a word boundary, so the
    ...    kebab-case wire header openai-organization is addressable as
    ...    openai_organization (method nativeCasing kebab); the mock echoes the header.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_org from stackql_native_test.casing.echo_header where openai_organization \= 'org-x';
    ...    org-x

Hyphenated Wire Header Quoted Wire Spelling Unchanged
    [Documentation]    The quoted wire spelling keeps working alongside the snake alias.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_org from stackql_native_test.casing.echo_header where "openai-organization" \= 'org-y';
    ...    org-y

Hyphenated Wire Header Misspelt Snake Key Rejected
    [Documentation]    Negative: a near-miss snake key is not fuzzily matched to the header.
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_org from stackql_native_test.casing.echo_header where openai_organizatoin \= 'x';
    ...    could not locate symbol

Acronym Headed Wire Parameter Resolves From Snake Where Key
    [Documentation]    any-sdk #131: ip_protocol resolves through the declared wire
    ...    name IPProtocol (the mechanical FromSnake form IpProtocol does not exist).
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select echoed_query from stackql_native_test.casing.echo where ip_protocol \= 'tcp';
    ...    IPProtocol\=tcp

Exec Required Path Parameter Satisfied By Snake Alias
    [Documentation]    @binary_id satisfies the REQUIRED wire path parameter BinaryId
    ...    (required exec args are now resolved via the method, like optional ones);
    ...    the echoed row proves the path and query both reached the wire.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select binary_id, echoed_query from (exec stackql_native_test.casing.echo_bodyless.exec_by_id @binary_id \= 'b3', @vpc_id \= 'v3');
    ...    | b3${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}| VpcId\=v3${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}|

Insert Snake Body Key Maps To Camel Wire Property
    [Documentation]    data__storage_class maps to the declared wire property
    ...    storageClass under nativeCasing pascal (declared-name resolution, not
    ...    the mechanical StorageClass); RETURNING surfaces the echoed body.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_native_test.casing.echo (data__storage_class) values ('NEARLINE') returning echoed_body;
    ...    {"storageClass":"NEARLINE"}

Insert Wire Body Key Sends Wire Property Unchanged
    [Documentation]    data__storageClass sends the same wire body as the snake form.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_native_test.casing.echo (data__storageClass) values ('NEARLINE') returning echoed_body;
    ...    {"storageClass":"NEARLINE"}

Show Methods Presents Snake Names For Native Casing Method
    [Documentation]    SHOW METHODS renders the required wire parameter VpcId as vpc_id
    ...    when the method declares nativeCasing and the provider enables snake aliases.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    show methods in stackql_native_test.casing.echo_strict;
    ...    | select${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}| vpc_id${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}| SELECT${SPACE}${SPACE}|

Show Methods Keeps Wire Names Without Native Casing
    [Documentation]    A method with no request.nativeCasing still presents wire names.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    show methods in stackql_native_test.casing.echo_wire;
    ...    | select${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}| VpcId${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}${SPACE}| SELECT${SPACE}${SPACE}|

Show Insert Renders Snake Body Keys
    [Documentation]    SHOW INSERT presents the camelCase wire body key storageClass as
    ...    data__storage_class for a nativeCasing method.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    show insert into stackql_native_test.casing.echo;
    ...    data__storage_class

Show Insert Uses Root Template Values
    [Documentation]    SHOW INSERT references values at the root of its declaration block.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    show insert into stackql_native_test.casing.echo;
    ...    {{ .data__storage_class }}
    ...    stackql_H=True

Bodyless Exec With Metadata Only Request Block Dispatches Wire Args
    [Documentation]    A body-less method carrying request.nativeCasing (no schema)
    ...    dispatches: GetRequestBodySchema reports nil, nil rather than an error.
    Should Stackql Exec Inline Equal Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec stackql_native_test.casing.echo_bodyless.exec_by_id @BinaryId \= 'b1', @VpcId \= 'v1';
    ...    The operation was despatched successfully

Bodyless Exec With Metadata Only Request Block Dispatches Snake Args
    Should Stackql Exec Inline Equal Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec stackql_native_test.casing.echo_bodyless.exec_by_id @binary_id \= 'b2', @vpc_id \= 'v2';
    ...    The operation was despatched successfully

Exec Show Results Hint Returns Response Rows
    [Documentation]    EXEC /*+ SHOWRESULTS */ returns the response rows instead of
    ...    only the despatch message (stackql#992).
    Should StackQL Exec Inline Equal
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec /*+ SHOWRESULTS */ stackql_native_test.casing.activate.activate @id \= 'a1';
    ...    request_id,status\nreq-activate-1,ACTIVE
    ...    stackql_output=csv

Exec Show Results Hint Returns A Scalar Selection As A Row
    [Documentation]    An objectKey that lands on a bare value gives one row with a column
    ...    named after it, not an empty result (stackql#992).
    Should StackQL Exec Inline Equal
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec /*+ SHOWRESULTS */ stackql_native_test.casing.activate.activate_status @id \= 'a1';
    ...    status\nACTIVE
    ...    stackql_output=csv

Bodyless Exec Rejects Payload Without Panic
    [Documentation]    Negative: supplying @@json to a method with no request body
    ...    schema errors cleanly (the nil schema is guarded) instead of dereferencing nil.
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    exec stackql_native_test.casing.echo_bodyless.exec_by_id @BinaryId \= 'b4' @@json \= '{"a": 1}';
    ...    has no request body schema

Wire Spelled Projection Selects Snake Display Column
    [Documentation]    SELECT VpcId under snake_case_aliases selects the vpc_id backend
    ...    column (the descriptor is re-keyed to the display name) and keeps the
    ...    wire spelling as the output header.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select VpcId from stackql_native_test.casing.echo where VpcId \= 'vpc-77';
    ...    | vpc-77 |

Wire Spelled Order By Sorts Snake Display Column
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select VpcId from stackql_native_test.casing.echo where VpcId \= 'vpc-78' order by VpcId;
    ...    | vpc-78 |

Unknown Snake Projection Still Rejected
    [Documentation]    Negative: a column absent from the schema is not conjured by the
    ...    display-name re-keying; Omni rejects the unknown column before backend execution.
    ${expected} =    Set Variable    no such column: vpc_idz
    Should Stackql Exec Inline Contain Stderr
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select vpc_idz from stackql_native_test.casing.echo where VpcId \= 'vpc-77';
    ...    ${expected}

Backward Compat Wire Parameter In Where And Wire Column In Projection
    [Documentation]    any-sdk #131 compatibility block: wire spellings in WHERE,
    ...    projection and ORDER BY produce the same echoed wire shape as the snake forms.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select VpcId, echoed_query from stackql_native_test.casing.echo where IPProtocol \= 'udp' and VpcId \= 'bc-1' order by VpcId;
    ...    IPProtocol\=udp&VpcId\=bc-1

Backward Compat Wire Body Key In Insert
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_native_test.casing.echo (data__DisplayName) values ('wire-name') returning echoed_body;
    ...    {"DisplayName":"wire-name"}

Backward Compat Wire Exec Argument
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select binary_id, echoed_query from (exec stackql_native_test.casing.echo_bodyless.exec_by_id @BinaryId \= 'bw', @VpcId \= 'vw');
    ...    VpcId\=vw

Access Key Audit Join Keeps Request Region Separate From Response Region
    ${query} =    Catenate
    ...    SELECT strftime('%Y-%m-%dT%H:%M:%SZ', 'now') AS observed_at, 'aws_access_key_unused' AS check_id,
    ...    'aws' AS provider, '111111111111' AS tenant, 'global' AS region,
    ...    k.user_name || '/' || k.access_key_id AS asset, 'access key last used' AS attribute,
    ...    COALESCE(l.last_used_date, 'never') AS observed,
    ...    CASE WHEN l.last_used_date >= datetime('now', '-90 days') THEN 'pass' ELSE 'fail' END AS result
    ...    FROM stackql_native_test.casing.access_keys k
    ...    INNER JOIN stackql_native_test.casing.access_key_last_useds l
    ...    ON l.AccessKeyId = k.AccessKeyId AND l.region = 'us-east-1'
    ...    WHERE k.region = 'us-east-1' AND k.status = 'Active';
    IF    "${SQL_BACKEND}" == "postgres_tcp"
        ${query} =    Replace String    ${query}
        ...    strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
        ...    to_char(now(), 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
        ${query} =    Replace String    ${query}
        ...    datetime('now', '-90 days')
        ...    to_char(to_timestamp(date_part('epoch', now()) - 7776000), 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
        # Evaluate PostgreSQL date arithmetic in the host SQL stage.
        ${query} =    Replace String    ${query}    ;    ${SPACE}ORDER BY asset;
    END
    ${output} =    Run Stackql Exec Command No Errors
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    ${query}    stackql_output=csv
    ${stderr} =    Application Stderr    ${output.stderr}
    Should Be Empty    ${stderr}
    ${rows} =    Evaluate    list(csv.DictReader(io.StringIO($output.stdout)))    modules=csv,io
    Length Should Be    ${rows}    2
    ${results} =    Evaluate    {row['asset']: row['result'] for row in $rows}
    ${expected} =    Evaluate    {'alice/key-recent': 'pass', 'alice/key-never': 'fail'}
    Should Be Equal    ${results}    ${expected}
    ${unused} =    Evaluate    next(row for row in $rows if row['asset'] == 'alice/key-never')
    Should Be Equal    ${unused}[observed]    never
    FOR    ${row}    IN    @{rows}
        Should Be Equal    ${row}[region]    global
        Should Match Regexp    ${row}[observed_at]    ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$
    END
    Should Stackql Exec Inline Contain
    ...    ${STACKQL_EXE}    ${OKTA_SECRET_STR}    ${GITHUB_SECRET_STR}    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}    ${AUTH_CFG_STR}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    select Region, region from stackql_native_test.casing.access_key_last_useds where region \= 'us-east-1' and AccessKeyId \= 'key-recent';
    ...    eu-west-1
