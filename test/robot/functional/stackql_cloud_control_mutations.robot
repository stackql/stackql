*** Settings ***
Resource          ${CURDIR}/stackql.resource
Test Teardown     Stackql Per Test Teardown
Documentation     Cloud Control shaped mutations (omnisdk #116, #117) via the no-auth
...               stackql_native_test.cloudctl service. Request and response schemas are
...               reached through components/x-cloud-control-schemas and the resource has
...               no select method, as in awscc. The mock answers with a ProgressEvent
...               whose ResourceModel echoes the received body. The arm service covers
...               an ARM PUT whose response nests provisioningState under properties.

*** Test Cases ***
Delete Binds Required Body Field From Where
    [Documentation]    omnisdk #116: a WHERE equality on a body-only field binds it.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    delete from stackql_native_test.cloudctl.vpcs where Identifier \= 'vpc-116' returning ResourceModel;
    ...    {"Identifier":"vpc-116","TypeName":"AWS::EC2::VPC"}

Delete Binds Data Prefixed Body Field From Where
    [Documentation]    omnisdk #116: data__Identifier resolves to the same body field.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    delete from stackql_native_test.cloudctl.vpcs where data__Identifier \= 'vpc-116' returning ResourceModel;
    ...    {"Identifier":"vpc-116","TypeName":"AWS::EC2::VPC"}

Delete Returning Progress Event Fields
    [Documentation]    omnisdk #117: RETURNING names resolve against the delete response.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    delete from stackql_native_test.cloudctl.vpcs where Identifier \= 'vpc-117' returning Identifier, Operation, OperationStatus;
    ...    | vpc-117${SPACE * 4}| DELETE${SPACE * 4}| IN_PROGRESS${SPACE * 5}|

Insert Returning Progress Event Fields
    [Documentation]    omnisdk #117: RETURNING names resolve against the insert response.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_native_test.cloudctl.vpcs (data__DesiredState) select '{"CidrBlock":"10.0.0.0/16"}' returning Operation, OperationStatus;
    ...    | CREATE${SPACE * 4}| IN_PROGRESS${SPACE * 5}|

Insert Returning Star Expands Progress Event
    [Documentation]    omnisdk #117: RETURNING * expands the insert response columns.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_native_test.cloudctl.vpcs (data__DesiredState) select '{"CidrBlock":"10.0.0.0/16"}' returning *;
    ...    | error_code | identifier | operation | operation_status |

Insert Returning Field Nested In Response
    [Documentation]    omnisdk #117: an ARM PUT nests provisioningState in properties; RETURNING reads it there.
    Should StackQL Exec Inline Contain
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${AUTH_CFG_STR}
    ...    ${SQL_BACKEND_CFG_STR_CANONICAL}
    ...    insert into stackql_native_test.arm.groups (group_name, location) select 'rg-117', 'eastus' returning name, provisioningState;
    ...    | rg-117 | Succeeded${SPACE * 9}|
