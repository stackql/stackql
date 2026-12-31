*** Variables ***
${REPOSITORY_ROOT}                     ${CURDIR}${/}..${/}..${/}..
${EXECUTION_PLATFORM}                  native   # to be overridden from command line, eg "docker"
${SQL_BACKEND}                         sqlite_embedded   # to be overridden from command line, eg "postgres_tcp"
${IS_WSL}                              false   # to be overridden from command line, with string "true"
${SHOULD_RUN_DOCKER_EXTERNAL_TESTS}    false   # to be overridden from command line, with string "true"
${CONCURRENCY_LIMIT}                   1       # to be overridden from command line, with integer value, -1 for no limit
${USE_STACKQL_PREINSTALLED}            false   # to be overridden from command line, with string "true"
${SUNDRY_CONFIG}                       {}  # to be overridden from command line, with string value
${CWD_FOR_EXEC}                        ${REPOSITORY_ROOT}  # works for self repository, can be overwritten when shared
${WEB_SERVICE_LIBRARY}                 stackql_test_tooling.web_service_keywords
${OMNISDK_MOCK_URL}                     http://${LOCAL_HOST_ALIAS}:${MOCKSERVER_PORT_OMNISDK}
${STACKQL_INTERFACE_LIBRARY}           stackql_test_tooling.StackQLInterfaces
${CLOUD_INTEGRATION_LIBRARY}           stackql_test_tooling.CloudIntegration

*** Settings ***
Library           Process
Library           OperatingSystem 
Variables         stackql_test_tooling.stackql_context    ${REPOSITORY_ROOT}    ${EXECUTION_PLATFORM}    ${SQL_BACKEND}    ${USE_STACKQL_PREINSTALLED}
...               ${SUNDRY_CONFIG}
Library           Process
Library           OperatingSystem
Library           String
Library           ${STACKQL_INTERFACE_LIBRARY}    ${EXECUTION_PLATFORM}    ${SQL_BACKEND}    ${CONCURRENCY_LIMIT}
Library           ${CLOUD_INTEGRATION_LIBRARY}
Library           ${WEB_SERVICE_LIBRARY}          ${CWD_FOR_EXEC}

*** Keywords ***

Start All Mock Servers
    ${port_dict} =    Create Dictionary
    ...    oauth_client_credentials_token=${MOCKSERVER_PORT_OAUTH_CLIENT_CREDENTIALS_TOKEN}
    ...    github=${MOCKSERVER_PORT_GITHUB}
    ...    google=${MOCKSERVER_PORT_GOOGLE}
    ...    okta=${MOCKSERVER_PORT_OKTA}
    ...    aws=${MOCKSERVER_PORT_AWS}
    ...    stackql_auth_testing=${MOCKSERVER_PORT_STACKQL_AUTH_TESTING}
    ...    googleadmin=${MOCKSERVER_PORT_GOOGLEADMIN}
    ...    k8s=${MOCKSERVER_PORT_K8S}
    ...    registry=${MOCKSERVER_PORT_REGISTRY}
    ...    azure=${MOCKSERVER_PORT_AZURE}
    ...    sumologic=${MOCKSERVER_PORT_SUMOLOGIC}
    ...    digitalocean=${MOCKSERVER_PORT_DIGITALOCEAN}
    ...    retry=${MOCKSERVER_PORT_RETRY}
    ...    otlp=${MOCKSERVER_PORT_OTLP}
    ...    native_test=${MOCKSERVER_PORT_NATIVE_TEST}
    ...    omnisdk=${MOCKSERVER_PORT_OMNISDK}
    Start All Webservers    port_dict=${port_dict}

Reset Retry Mock Counters
    ${reset} =    Run Process    curl    -sf    -X    POST    ${RETRY_MOCK_BASE_URL}/reset
    Should Be Equal As Strings    ${reset.rc}    0
    ...    Reset call to ${RETRY_MOCK_BASE_URL}/reset returned rc=${reset.rc} stdout='${reset.stdout}' stderr='${reset.stderr}'

Assert Retry Mock Attempts
    [Arguments]    ${key}    ${expected}
    ${count} =    Run Process    curl    -sf    ${RETRY_MOCK_BASE_URL}/count/${key}
    Should Be Equal As Strings    ${count.rc}    0
    Should Contain    ${count.stdout}    "attempts":${expected}

Reset OTLP Mock
    ${reset} =    Run Process    curl    -sf    --max-time    30    -X    POST    ${OTLP_MOCK_BASE_URL}/reset
    Should Be Equal As Strings    ${reset.rc}    0
    ...    Reset call to ${OTLP_MOCK_BASE_URL}/reset returned rc=${reset.rc} stdout='${reset.stdout}' stderr='${reset.stderr}'

Get OTLP Mock Requests
    [Documentation]    The export requests the OTLP mock has received since the last reset, oldest first.
    ...                stdout goes to a file: the response exceeds the 4 KB pipe buffer on Windows.
    ${resp} =    Run Process    curl    -sf    --max-time    30    ${OTLP_MOCK_BASE_URL}/requests
    ...    stdout=${CURDIR}${/}tmp${/}otlp-mock-requests.json
    Should Be Equal As Strings    ${resp.rc}    0
    ${requests} =    Evaluate    json.loads($resp.stdout)    json
    RETURN    ${requests}

Assert OTLP Mock Attempts
    [Arguments]    ${key}    ${expected}
    ${count} =    Run Process    curl    -sf    --max-time    30    ${OTLP_MOCK_BASE_URL}/count/${key}
    Should Be Equal As Strings    ${count.rc}    0
    Should Contain    ${count.stdout}    "attempts":${expected}


Prepare StackQL Environment
    Set Environment Variable    OKTA_SECRET_KEY    ${OKTA_SECRET_STR}
    Set Environment Variable    GITHUB_SECRET_KEY    ${GITHUB_SECRET_STR}
    Set Environment Variable    K8S_SECRET_KEY    ${K8S_SECRET_STR}
    Set Environment Variable    AZ_ACCESS_TOKEN    ${AZURE_SECRET_STR}
    Set Environment Variable    SUMO_CREDS    ${SUMOLOGIC_SECRET_STR}
    Set Environment Variable    DIGITALOCEAN_TOKEN    ${DIGITALOCEAN_SECRET_STR}
    Set Environment Variable    DUMMY_DIGITALOCEAN_USERNAME    ${DUMMY_DIGITALOCEAN_USERNAME_STR}
    Set Environment Variable    DUMMY_DIGITALOCEAN_PASSWORD    ${DUMMY_DIGITALOCEAN_PASSWORD_STR}
    Set Environment Variable    DB_SETUP_SRC    ${DB_SETUP_SRC}
    Set Environment Variable    GOOGLE_APPLICATION_CREDENTIALS    ${GOOGLE_APPLICATION_CREDENTIALS}
    Set Environment Variable    DD_API_KEY    %{DD_API_KEY=myusername}
    Set Environment Variable    DD_APPLICATION_KEY    %{DD_APPLICATION_KEY=mypassword}
    Start All Mock Servers
    Start StackQL PG Server mTLS    ${PG_SRV_PORT_MTLS}    ${PG_SRV_MTLS_CFG_STR}    {}    {}    ${SQL_BACKEND_CFG_STR_CANONICAL}    ${PG_SRV_PORT_DOCKER_MTLS}
    Start StackQL PG Server mTLS    ${PG_SRV_PORT_MTLS_WITH_NAMESPACES}    ${PG_SRV_MTLS_CFG_STR}    ${NAMESPACES_TTL_SPECIALCASE_TRANSPARENT}    {}    ${SQL_BACKEND_CFG_STR_CANONICAL}    ${PG_SRV_PORT_DOCKER_MTLS_WITH_NAMESPACES}
    Start StackQL PG Server mTLS    ${PG_SRV_PORT_MTLS_WITH_EAGER_GC}    ${PG_SRV_MTLS_CFG_STR}    {}    ${GC_CFG_EAGER}    ${SQL_BACKEND_CFG_STR_CANONICAL}    ${PG_SRV_PORT_DOCKER_MTLS_WITH_EAGER_GC}
    Start StackQL PG Server unencrypted    ${PG_SRV_PORT_UNENCRYPTED}    {}    ${SQL_BACKEND_CFG_STR_CANONICAL}
    Start StackQL PG Server mTLS Expose Backing DB    ${PG_SRV_PORT_MTLS_EXPORT}    ${PG_SRV_MTLS_CFG_STR}    {}    {}    ${SQL_BACKEND_CFG_STR_CANONICAL}    ${PG_SRV_PORT_DOCKER_MTLS_EXPORT}
    Start Postgres External Source If Viable
    Sleep    50s
    # On macOS this mock can take a further 15s to answer its first connection.
    Wait For Server    http://127.0.0.1:${MOCKSERVER_PORT_NATIVE_TEST}/casing/echo

Start StackQL PG Server mTLS
    [Arguments]    ${_SRV_PORT_MTLS}    ${_MTLS_CFG_STR}    ${_NAMESPACES_CFG}    ${_GC_CFG}    ${_SQL_BACKEND_CFG}    ${_DOCKER_PORT}
    IF    "${EXECUTION_PLATFORM}" == "native"
        ${process} =    Start Process    ${STACKQL_EXE}
                        ...  srv    \-\-registry\=${REGISTRY_NO_VERIFY_CFG_STR.get_config_str('native')}
                        ...  \-\-auth\=${AUTH_CFG_STR}
                        ...  \-\-tls\.allowInsecure\=true
                        ...  \-\-pgsrv\.address\=0.0.0.0 
                        ...  \-\-pgsrv\.port\=${_SRV_PORT_MTLS} 
                        ...  \-\-pgsrv\.debug\.enable\=true
                        ...  \-\-pgsrv\.tls    ${_MTLS_CFG_STR}
                        ...  \-\-namespaces\=${_NAMESPACES_CFG}
                        ...  \-\-gc\=${_GC_CFG}
                        ...  \-\-allow\-remote\-native\-query
                        ...  \-\-execution\.concurrency\.limit\=${CONCURRENCY_LIMIT}
                        ...  \-\-sqlBackend\=${_SQL_BACKEND_CFG}
                        ...  \-\-dbInternal\=${DB_INTERNAL_CFG_LAX}
                        ...  stderr=${CURDIR}/tmp/stdout-stackql-srv-mtls-${_SRV_PORT_MTLS}.txt
                        ...  stdout=${CURDIR}/tmp/stderr-stackql-srv-mtls-${_SRV_PORT_MTLS}.txt
    ELSE IF    "${EXECUTION_PLATFORM}" == "docker"
        ${process} =    Start Process    docker    compose
                        ...  \-p     stackqlpgsrv\-mtls\-${_DOCKER_PORT}
                        ...  run
                        ...  \-\-rm    \-p${_SRV_PORT_MTLS}:${_DOCKER_PORT}/tcp
                        ...  stackqlsrv
                        ...  bash
                        ...  \-c
                        ...  sleep 2 && stackql srv \-\-execution\.concurrency\.limit\=${CONCURRENCY_LIMIT} \-\-registry\='${REGISTRY_NO_VERIFY_CFG_STR.get_config_str('docker')}' \-\-auth\='${AUTH_CFG_STR}' \-\-namespaces\='${_NAMESPACES_CFG}' \-\-gc\='${_GC_CFG}' \-\-allow\-remote\-native\-query \-\-sqlBackend\='${_SQL_BACKEND_CFG}' \-\-dbInternal\='${DB_INTERNAL_CFG_LAX}' \-\-tls\.allowInsecure\=true \-\-pgsrv\.address\='0.0.0.0' \-\-pgsrv\.port\=${_DOCKER_PORT} \-\-pgsrv\.debug\.enable\=true \-\-pgsrv\.tls\='{\"keyFilePath\": \"/opt/stackql/srv/credentials/pg_server_key.pem\", \"certFilePath\": \"/opt/stackql/srv/credentials/pg_server_cert.pem\", \"clientCAs\": [\"'$(base64 -w 0 /opt/stackql/srv/credentials/pg_client_cert.pem)'\"]}'
                        ...  stderr=${CURDIR}/tmp/stdout-stackql-srv-mtls-${_SRV_PORT_MTLS}.txt
                        ...  stdout=${CURDIR}/tmp/stderr-stackql-srv-mtls-${_SRV_PORT_MTLS}.txt
    END
    RETURN    ${process}

Start StackQL PG Server mTLS Expose Backing DB
    [Arguments]    ${_SRV_PORT_MTLS}    ${_MTLS_CFG_STR}    ${_NAMESPACES_CFG}    ${_GC_CFG}    ${_SQL_BACKEND_CFG}    ${_DOCKER_PORT}
    IF    "${EXECUTION_PLATFORM}" == "native"
        ${process} =    Start Process    ${STACKQL_EXE}
                        ...  srv    \-\-registry\=${REGISTRY_NO_VERIFY_CFG_STR.get_config_str('native')}
                        ...  \-\-auth\=${AUTH_CFG_STR}
                        ...  \-\-tls\.allowInsecure\=true
                        ...  \-\-pgsrv\.address\=0.0.0.0 
                        ...  \-\-pgsrv\.port\=${_SRV_PORT_MTLS} 
                        ...  \-\-pgsrv\.debug\.enable\=true
                        ...  \-\-pgsrv\.tls    ${_MTLS_CFG_STR}
                        ...  \-\-namespaces\=${_NAMESPACES_CFG}
                        ...  \-\-gc\=${_GC_CFG}
                        ...  \-\-execution\.concurrency\.limit\=${CONCURRENCY_LIMIT}
                        ...  \-\-sqlBackend\=${_SQL_BACKEND_CFG}
                        ...  \-\-dbInternal\=${DB_INTERNAL_CFG_LAX}
                        ...  \-\-export.alias\=stackql_export
                        ...  stderr=${CURDIR}/tmp/stdout-stackql-srv-mtls-backing-${_SRV_PORT_MTLS}.txt
                        ...  stdout=${CURDIR}/tmp/stderr-stackql-srv-mtls-backing-${_SRV_PORT_MTLS}.txt
    ELSE IF    "${EXECUTION_PLATFORM}" == "docker"
        ${process} =    Start Process    docker    compose
                        ...  \-p     stackqlpgsrv\-mtls\-backing\-${_DOCKER_PORT}
                        ...  \-f    ./docker\-compose\-persist\-postgres.yml
                        ...  run
                        ...  \-\-rm    \-p${_SRV_PORT_MTLS}:${_DOCKER_PORT}/tcp
                        ...  stackqlsrv
                        ...  bash
                        ...  \-c
                        ...  sleep 2 && stackql srv \-\-execution\.concurrency\.limit\=${CONCURRENCY_LIMIT} \-\-registry\='${REGISTRY_NO_VERIFY_CFG_STR.get_config_str('docker')}' \-\-auth\='${AUTH_CFG_STR}' \-\-namespaces\='${_NAMESPACES_CFG}' \-\-gc\='${_GC_CFG}' \-\-sqlBackend\='${_SQL_BACKEND_CFG}' \-\-export.alias\='stackql_export' \-\-dbInternal\='${DB_INTERNAL_CFG_LAX}' \-\-tls\.allowInsecure\=true \-\-pgsrv\.address\='0.0.0.0' \-\-pgsrv\.port\=${_DOCKER_PORT} \-\-pgsrv\.debug\.enable\=true \-\-pgsrv\.tls\='{\"keyFilePath\": \"/opt/stackql/srv/credentials/pg_server_key.pem\", \"certFilePath\": \"/opt/stackql/srv/credentials/pg_server_cert.pem\", \"clientCAs\": [\"'$(base64 -w 0 /opt/stackql/srv/credentials/pg_client_cert.pem)'\"]}'
                        ...  stderr=${CURDIR}/tmp/stdout-stackql-srv-mtls-backing-${_SRV_PORT_MTLS}.txt
                        ...  stdout=${CURDIR}/tmp/stderr-stackql-srv-mtls-backing-${_SRV_PORT_MTLS}.txt
    END
    RETURN    ${process}

Start StackQL PG Server unencrypted
    [Arguments]    ${_SRV_PORT_UNENCRYPTED}    ${_NAMESPACES_CFG}   ${_SQL_BACKEND_CFG}
    IF    "${EXECUTION_PLATFORM}" == "native"
        ${process} =    Start Process    ${STACKQL_EXE}
                        ...  srv    \-\-registry\=${REGISTRY_NO_VERIFY_CFG_STR.get_config_str('native')}
                        ...  \-\-auth\=${AUTH_CFG_STR}
                        ...  \-\-tls\.allowInsecure\=true
                        ...  \-\-pgsrv\.address\=0.0.0.0 
                        ...  \-\-pgsrv\.port\=${_SRV_PORT_UNENCRYPTED}
                        ...  \-\-namespaces\=${_NAMESPACES_CFG}
                        ...  \-\-sqlBackend\=${_SQL_BACKEND_CFG}
                        ...  \-\-dbInternal\=${DB_INTERNAL_CFG_LAX}
                        ...  \-\-execution\.concurrency\.limit\=${CONCURRENCY_LIMIT}
                        ...  stderr=${CURDIR}/tmp/stdout-stackql-srv-unencrypted-${_SRV_PORT_UNENCRYPTED}.txt
                        ...  stdout=${CURDIR}/tmp/stderr-stackql-srv-unencrypted-${_SRV_PORT_UNENCRYPTED}.txt
    ELSE IF    "${EXECUTION_PLATFORM}" == "docker"
        ${process} =    Start Process    docker    compose
                        ...  \-p     stackqlpgsrv\-unencrypted
                        ...  run
                        ...  \-\-rm    \-p${_SRV_PORT_UNENCRYPTED}:${PG_SRV_PORT_DOCKER_UNENCRYPTED}/tcp
                        ...  stackqlsrv
                        ...  bash
                        ...  \-c
                        ...  sleep 2 && stackql srv \-\-execution\.concurrency\.limit\=${CONCURRENCY_LIMIT} \-\-registry\='${REGISTRY_NO_VERIFY_CFG_STR.get_config_str('docker')}' \-\-auth\='${AUTH_CFG_STR}' \-\-namespaces\='${_NAMESPACES_CFG}' \-\-sqlBackend\='${_SQL_BACKEND_CFG}' \-\-dbInternal\='${DB_INTERNAL_CFG_LAX}' \-\-tls\.allowInsecure\=true \-\-pgsrv\.address\=0.0.0.0 \-\-pgsrv\.port\=${PG_SRV_PORT_DOCKER_UNENCRYPTED}
                        ...  stderr=${CURDIR}/tmp/stdout-stackql-srv-unencrypted-${_SRV_PORT_UNENCRYPTED}.txt
                        ...  stdout=${CURDIR}/tmp/stderr-stackql-srv-unencrypted-${_SRV_PORT_UNENCRYPTED}.txt
    END
    RETURN    ${process}

Start Postgres External Source If Viable
    IF    "${SHOULD_RUN_DOCKER_EXTERNAL_TESTS}" == "true"
        ${process} =    Start Process    docker    compose
                        ...  \-p     pg\-data\-external
                        ...  \-f     docker\-compose\-externals.yml
                        ...  up
                        ...  postgres_external_data_source
    END

Stackql Per Test Teardown
    IF    "${EXECUTION_PLATFORM}" == "docker" and "${SQL_BACKEND}" == "postgres_tcp"
        ${result} =    Run Process    docker    compose    \-p    execrun    down    \-\-remove\-orphans
        Log    Execution containers cleaned up
    END

Remove Preview Mock Environment
    [Documentation]    Set Environment Variable is process wide, so the mock
    ...                credentials must not outlive the test that needs them.
    FOR    ${name}    IN
    ...    AWS_ACCESS_KEY_ID    AWS_SECRET_ACCESS_KEY
    ...    AZURE_TENANT_ID    AZURE_CLIENT_ID    AZURE_CLIENT_SECRET
    ...    GOOGLE_APPLICATION_CREDENTIALS
        Remove Environment Variable    ${name}
    END
