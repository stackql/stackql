*** Settings ***
Documentation     Native workload federation through StackQL with mocked runner and cloud endpoints.
Library           ${CURDIR}/../functional/FederationLibrary.py
Suite Setup       Prepare Session Provider    ${STACKQL_EXE}
Suite Teardown    Stop Session Provider
Test Template     Check Mocked Federation

*** Variables ***
${STACKQL_EXE}    ${EXECDIR}/build/stackql

*** Test Cases ***                              SOURCE        TARGET    REJECT
GitHub OIDC Obtains A Google Access Token       github        gcp       ${False}
GitHub Rejection Prevents The Query             github        gcp       ${True}
GitLab OIDC Obtains An Entra Access Token        gitlab        entra     ${False}
GitLab Rejection Prevents The Query             gitlab        entra     ${True}
Kubernetes Reads A Projected Assertion          kubernetes    gcp       ${False}
Kubernetes Rejection Prevents The Query         kubernetes    gcp       ${True}
Bitbucket OIDC Signs An AWS Request             bitbucket     aws       ${False}
Bitbucket Rejection Prevents The Query          bitbucket     aws       ${True}
GitHub Missing Runner Credential Stops The Query  github      gcp       ${False}    ${True}
Kubernetes Missing Token File Stops The Query     kubernetes  gcp       ${False}    ${True}
