*** Settings ***
Documentation     StackQL interactive OAuth against real Keycloak with PKCE.
Library           ${CURDIR}/../functional/KeycloakOAuthLibrary.py
Suite Setup       Start Keycloak OAuth    ${STACKQL_EXE}
Suite Teardown    Stop Keycloak OAuth
Test Tags         keycloak

*** Variables ***
${STACKQL_EXE}    ${EXECDIR}/build/stackql

*** Test Cases ***
Login And Query Keycloak UserInfo
    Login And Query

Refresh Before The Next Query
    Query After Access Token Expires

Reject A Callback With Incorrect State
    Reject Wrong Callback State

Keycloak Workload Assertion Authorizes A Query
    Check Keycloak Federation    ${False}

Keycloak Workload Rejection Prevents The Query
    Check Keycloak Federation    ${True}
