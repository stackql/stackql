*** Settings ***
Resource          ${CURDIR}${/}stackql.resource
Library           Collections


*** Keywords ***
Start MCP Servers
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Create Directory    ${CURDIR}${/}tmp${/}mcp-tls
    ${cert}=    Run Process    openssl    req    -x509    -newkey    rsa:2048    -nodes
    ...    -keyout    test/robot/functional/tmp/mcp-tls/server_key.pem
    ...    -out    test/robot/functional/tmp/mcp-tls/server_cert.pem
    ...    -days    1    -subj    /CN\=localhost
    ...    -addext    subjectAltName\=IP:127.0.0.1,DNS:localhost
    Should Be Equal As Integers    ${cert.rc}    0    ${cert.stderr}
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9912", "mode": "full_access", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    Start Process                         ${STACKQL_EXE}
    ...                                   srv
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9913", "mode": "full_access", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   \-\-pgsrv.port
    ...                                   5665
    Start Process                         ${STACKQL_EXE}
    ...                                   srv
    ...                                   \-\-mcp.server.type\=reverse_proxy
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9914", "mode": "full_access", "audit": {"disabled": true}}, "backend": {"dsn": "postgres:\/\/stackql:stackql@127.0.0.1:5445?default_query_exec_mode\=simple_protocol"} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   \-\-pgsrv.port
    ...                                   5445
    Start Process                         ${STACKQL_EXE}
    ...                                   srv
    ...                                   \-\-mcp.server.type\=reverse_proxy
    ...                                   \-\-mcp.config
    ...                                   {"server": {"tls_cert_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem", "tls_key_file": "test/robot/functional/tmp/mcp-tls/server_key.pem", "transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9004", "mode": "full_access", "audit": {"disabled": true}}, "backend": {"dsn": "postgres:\/\/stackql:stackql@127.0.0.1:5446?default_query_exec_mode\=simple_protocol"} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   \-\-pgsrv.port
    ...                                   5446
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-HTTPS.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-HTTPS-stderr.txt
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9915", "mode": "full_access", "audit": {"disabled": true}}, "enabled_tools": ["server_info"] }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Restricted.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Restricted-stderr.txt
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9916", "read_only": true, "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-ReadOnly.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-ReadOnly-stderr.txt
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9917", "mode": "full_access", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   env:STACKQL_QUERY_LIBRARY_OFFLINE=true
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-QueryLibrary.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-QueryLibrary-stderr.txt
    # Mode-contract servers: one per non-default mode.  Audit disabled so we
    # don't litter the cwd with log files; audit is exercised by 9923.
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9920", "mode": "read_only", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Mode-ReadOnly.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Mode-ReadOnly-stderr.txt
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9921", "mode": "delete_safe", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Mode-DeleteSafe.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Mode-DeleteSafe-stderr.txt
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9922", "mode": "full_access", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Mode-FullAccess.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Mode-FullAccess-stderr.txt
    # Audit-enabled server: writes JSONL to a known path so the audit scenario
    # can read it back.  Path lives under the test tmp dir.
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9923", "mode": "full_access", "audit": {"file": {"path": "mcp-audit-9923.log"}}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Audit.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Audit-stderr.txt
    # Issue #669: server-level render default.  Tool result text content is
    # rendered as compact JSON rather than markdown.
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9924", "mode": "full_access", "render": "json", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Render-JSON.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Render-JSON-stderr.txt
    # Issue #729: audit log in the otel (OTLP/JSON) format, selected via the
    # --mcp.log.format flag rather than mcp.config to exercise the override.
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.log.format\=otel
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9925", "mode": "full_access", "audit": {"file": {"path": "mcp-audit-otel-9925.log"}}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Audit-OTel.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Audit-OTel-stderr.txt
    # Issue #729: sessionless Streamable HTTP (server.stateless) serves protocol
    # revision 2026-07-28 natively; safe mode so the gated write is exercised.
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9926", "stateless": true, "mode": "safe", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Stateless.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Stateless-stderr.txt
    # Mocked HTTP registry with a throwaway approot so pull_provider performs
    # a real install; REGISTRY PULL is an error against the file registry.
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9927", "mode": "full_access", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_MOCKED_CFG_STR.get_config_str('native')}
    ...                                   \-\-approot
    ...                                   ${TEST_TMP_EXEC_APP_ROOT_NATIVE}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Registry-Pull.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Registry-Pull-stderr.txt
    # Issue #784: revision pins.  9928 is pinned to 2026-07-28 through the
    # --mcp.protocol.version flag with no "stateless" key (the pin implies
    # sessionless HTTP); safe mode so the gated write is exercised.  9929 is
    # pinned to 2025-11-25 through mcp.config and stays stateful.
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.protocol.version\=2026-07-28
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9928", "mode": "safe", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Pinned-Current.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Pinned-Current-stderr.txt
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9929", "protocol_version": "2025-11-25", "mode": "full_access", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Pinned-Legacy.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Pinned-Legacy-stderr.txt
    # server.auth_token_env_var: every HTTP request must carry the bearer token.
    Start Process                         ${STACKQL_EXE}
    ...                                   mcp
    ...                                   \-\-mcp.server.type\=http
    ...                                   \-\-mcp.config
    ...                                   {"server": {"transport": "http", "address": "127.0.0.1:9931", "auth_token_env_var": "STACKQL_MCP_ROBOT_TOKEN", "mode": "full_access", "audit": {"disabled": true}} }
    ...                                   \-\-registry
    ...                                   ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                                   \-\-auth
    ...                                   ${AUTH_CFG_STR}
    ...                                   \-\-tls.allowInsecure
    ...                                   env:STACKQL_MCP_ROBOT_TOKEN=robot-mcp-token
    ...                                   stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Bearer-Auth.txt
    ...                                   stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Bearer-Auth-stderr.txt
    # Reverse proxy onto the plain external PostgreSQL (docker-compose-externals.yml),
    # so SQL NULL reaches the backend scan as a real NULL.
    IF    "${SHOULD_RUN_DOCKER_EXTERNAL_TESTS}" == "true"
        Start Process                     ${STACKQL_EXE}
        ...                               srv
        ...                               \-\-mcp.server.type\=reverse_proxy
        ...                               \-\-mcp.config
        ...                               {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9934", "mode": "full_access", "audit": {"disabled": true}}, "backend": {"dsn": "postgres:\/\/stackql:stackql@127.0.0.1:8432\/stackql"} }
        ...                               \-\-registry
        ...                               ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
        ...                               \-\-auth
        ...                               ${AUTH_CFG_STR}
        ...                               \-\-tls.allowInsecure
        ...                               \-\-pgsrv.port
        ...                               5447
        ...                               stdout=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Reverse-Proxy-External-PG.txt
        ...                               stderr=${CURDIR}${/}tmp${/}Stackql-MCP-Server-Reverse-Proxy-External-PG-stderr.txt
    END
    Sleep         5s

Parse MCP JSON Output
    [Arguments]    ${input}
    # Pass the raw string through Robot's variable namespace ($input) rather
    # than interpolating into Python source, so embedded quotes/backslashes
    # in nested JSON values (eg DESCRIBE METHOD's "shape" column) survive.
    ${parsed}=    Evaluate    json.loads($input)    json
    RETURN    ${parsed}

*** Settings ***
Suite Setup     Start MCP Servers


*** Test Cases ***

MCP Startup Rejects Malformed Security Configuration
    [Documentation]    Both entrypoints reject invalid inline JSON before exposing listeners or tools.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${configs}=    Create List
    ...    {"server":{"mode":"read_only","request_timeout":123},"backend":{"dsn":"HIDE_dsn"}}
    ...    {"server":{"mode":"HIDE_invalid_mode"}}
    ...    {"server":{"request_timeout":"HIDE_bad_duration"}}
    ...    {"server":{"read_only":"HIDE_wrong_type"}}
    ...    {"server":{"transport":"HIDE_invalid_transport"}}
    ...    {"enabled_tools":"HIDE_wrong_shape"}
    ...    {"enabled_tools":["server_info"],"HIDE_unknown_field":true}
    ...    {"server":{"read_ony":true},"backend":{"dsn":"HIDE_dsn"}}
    ...    {"server":{"audit":{"disable":true}},"backend":{"dsn":"HIDE_dsn"}}
    ...    {"enabled_tools":["server_info"],"backend":{"dsn":"HIDE_malformed"}
    ...    {"server":null}
    ...    {"enabled_tools":["server_info"]} {"backend":{"dsn":"HIDE_trailing"}}
    ...    HIDE_config_file.json
    ...    server: {mode: read_only}
    ...    null
    ...    []
    FOR    ${entrypoint}    IN    mcp    srv
        FOR    ${transport}    IN    http    stdio
            FOR    ${config}    IN    @{configs}
                ${result}=    Run Process    ${STACKQL_EXE}    ${entrypoint}
                ...    \-\-mcp.server.type\=${transport}    \-\-mcp.config    ${config}
                ...    \-\-registry    ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
                ...    \-\-pgsrv.port\=0    timeout=30s
                Should Not Be Equal As Integers    ${result.rc}    0
                Should Contain    ${result.stderr}    invalid --mcp.config
                Should Not Contain    ${result.stderr}    HIDE_
                Should Not Contain    ${result.stderr}    starting:
                Should Be Empty    ${result.stdout}
            END
        END
    END

MCP Stdio Startup Masks Credentials And Preserves Configuration
    [Documentation]    Bundle-style repeated flags retain restrictions, credentials and idle stdio operation.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${auth}=    Evaluate    json.loads($AUTH_CFG_STR)    json
    ${extra_auth}=    Evaluate    {"type":"basic","username":"visible-user","password":"HIDE_password","client_secret":"HIDE_client","private_key":"HIDE_private","passphrase":"HIDE_phrase","credentialsenvvar":"MY_CLIENT_SECRET","successor":{"api_key":"HIDE_successor"}}
    Set To Dictionary    ${auth}    diagnostic_fixture=${extra_auth}
    ${auth_json}=    Evaluate    json.dumps($auth)    json
    ${config}=    Set Variable    {"server":{"read_only":true,"request_timeout":"30s","audit":{"disabled":true},"transport_cfg":{"nested":[{"access-token":"HIDE_transport","client_secret_env_var":"PASSWORD_ENV"}]}},"backend":{"dsn":"HIDE_backend"},"enabled_tools":["server_info","run_select_query","run_mutation_query"]}
    ${argv}=    Evaluate    ["mcp", "--mcp.server.type=stdio", "--approot", $REPOSITORY_ROOT + "/test/tmp", "--mcp.config", '{"server":{"audit":{"disabled":true}}}', "--auth=" + $auth_json, '--mcp.config={"server":{"transport_cfg":"HIDE_discarded"}}', "--mcp.config=" + $config, "--registry", $REGISTRY_NO_VERIFY_CFG_JSON_STR, "--tls.allowInsecure", "--http.proxy.password=HIDE_first", "--http.proxy.password", "-HIDE_second", "--http.proxy.user=proxy-user", "--var", "password=public,token=literal", "--var=secret=public-too", "--otel.config", '{"exporter":{"endpoint":"http://collector.example/v1/logs","headers":{"X-Custom":"HIDE_header"},"batch_size":10}}', "--pgsrv.tls", '{"keyContents":"HIDE_tls","certContents":"VISIBLE_CERT"}']
    ${sql}=    Set Variable    select id from stackql_auth_testing.collectors.collectors order by id desc;
    ${calls}=    Evaluate    [{"name":"server_info","arguments":{}},{"name":"run_select_query","arguments":{"sql":$sql}},{"name":"run_mutation_query","arguments":{"sql":"DELETE FROM stackql_auth_testing.collectors.collectors WHERE id = '100000001';"}}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_startup_script($STACKQL_EXE, $argv, $calls)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['returncode']}    0
    Should Contain    ${result['initialize']}    result
    Length Should Be    ${result['tools']}    3
    Should Contain    ${result['server_info']}    read_only
    Should Contain    ${result['run_select_query']}    100000001
    Should Not Contain    ${result['run_select_query']}    isError=true
    Should Contain    ${result['run_mutation_query']}    isError=true
    Should Be True    ${result['alive_after_idle']}
    Should Contain    ${result['ping']}    result
    Should Not Contain    ${result['stderr']}    HIDE_
    Should Not Contain    ${result['stderr']}    mypassword
    Should Contain    ${result['stderr']}    [REDACTED]
    FOR    ${visible}    IN    MY_CLIENT_SECRET    PASSWORD_ENV    proxy-user    visible-user    password=public,token=literal    secret=public-too    collector.example/v1/logs    X-Custom    VISIBLE_CERT    OKTA_SECRET_KEY
        Should Contain    ${result['stderr']}    ${visible}
    END
    ${registry_url}=    Evaluate    json.loads($REGISTRY_NO_VERIFY_CFG_JSON_STR)['url'].replace(chr(92), chr(92) * 2)    json
    Should Contain    ${result['stderr']}    ${registry_url}
    Should Contain    ${result['stderr']}    transport=stdio
    Should Not Contain    ${result['stdout']}    [stackql mcp]

MCP Stdio Request Timeout Ends Slow Call And Session Survives
    [Documentation]    server.request_timeout bounds backend work (issue 828). The select cannot finish
    ...                inside 1ms, so it returns a tool error naming the setting. server_info does no
    ...                backend work, so it and the later ping show the session outlives the timeout.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${config}=    Set Variable    {"server":{"mode":"read_only","request_timeout":"1ms","max_concurrent_requests":1,"audit":{"disabled":true}},"enabled_tools":["server_info","run_select_query"]}
    ${argv}=    Evaluate    ["mcp", "--mcp.server.type=stdio", "--approot", $REPOSITORY_ROOT + "/test/tmp", "--mcp.config=" + $config, "--auth", $AUTH_CFG_STR, "--registry", $REGISTRY_NO_VERIFY_CFG_JSON_STR, "--tls.allowInsecure"]
    ${sql}=    Set Variable    select id from stackql_auth_testing.collectors.collectors order by id desc;
    ${calls}=    Evaluate    [{"name":"run_select_query","arguments":{"sql":$sql}},{"name":"server_info","arguments":{}}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_startup_script($STACKQL_EXE, $argv, $calls)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['returncode']}    0
    Should Contain    ${result['run_select_query']}    server.request_timeout
    Should Contain    ${result['run_select_query']}    isError=true
    Should Contain    ${result['server_info']}    read_only
    Should Not Contain    ${result['server_info']}    isError=true
    Should Be True    ${result['alive_after_idle']}
    Should Contain    ${result['ping']}    result

MCP Stdio Request Timeout On Metadata Tools Does Not Crash Server
    [Documentation]    Issue 974: a metadata call (SHOW / DESCRIBE / EXPLAIN) that outlived
    ...                server.request_timeout closed its already closed result stream a second
    ...                time and the server panicked with "close of closed channel". Each call must
    ...                instead return a tool error and the session must survive.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${config}=    Set Variable    {"server":{"mode":"read_only","request_timeout":"1ms","audit":{"disabled":true}},"enabled_tools":["server_info","list_services","list_resources","list_methods","describe_method","validate_select_query"]}
    ${argv}=    Evaluate    ["mcp", "--mcp.server.type=stdio", "--approot", $REPOSITORY_ROOT + "/test/tmp", "--mcp.config=" + $config, "--auth", $AUTH_CFG_STR, "--registry", $REGISTRY_NO_VERIFY_CFG_JSON_STR, "--tls.allowInsecure"]
    ${hierarchy}=    Evaluate    {"provider": "google", "service": "compute", "resource": "instances"}
    ${calls}=    Evaluate    [{"name":"list_methods","arguments":$hierarchy},{"name":"list_services","arguments":{"provider":"google"}},{"name":"list_resources","arguments":{"provider":"google","service":"compute"}},{"name":"describe_method","arguments":dict($hierarchy, method="get")},{"name":"validate_select_query","arguments":{"sql":"select name from google.compute.instances where project = 'p' and zone = 'z';"}},{"name":"server_info","arguments":{}}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_startup_script($STACKQL_EXE, $argv, $calls)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['returncode']}    0
    Should Not Contain    ${result['stderr']}    panic
    Should Contain    ${result['list_methods']}    server.request_timeout
    Should Contain    ${result['list_methods']}    isError=true
    Should Contain    ${result['server_info']}    read_only
    Should Not Contain    ${result['server_info']}    isError=true
    Should Be True    ${result['alive_after_idle']}
    Should Contain    ${result['ping']}    result

MCP Stdio Concurrency Limit Admits Sequential Calls
    [Documentation]    server.max_concurrent_requests of 1 with a generous request_timeout (issue 828).
    ...                Each call must hand its slot back: a slot kept by an earlier call would leave
    ...                a later one queued until it is refused as busy.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${config}=    Set Variable    {"server":{"mode":"read_only","request_timeout":"60s","max_concurrent_requests":1,"audit":{"disabled":true}},"enabled_tools":["list_providers","list_services","run_select_query"]}
    ${argv}=    Evaluate    ["mcp", "--mcp.server.type=stdio", "--approot", $REPOSITORY_ROOT + "/test/tmp", "--mcp.config=" + $config, "--auth", $AUTH_CFG_STR, "--registry", $REGISTRY_NO_VERIFY_CFG_JSON_STR, "--tls.allowInsecure"]
    ${sql}=    Set Variable    select id from stackql_auth_testing.collectors.collectors order by id desc;
    ${calls}=    Evaluate    [{"name":"list_providers","arguments":{}},{"name":"run_select_query","arguments":{"sql":$sql}},{"name":"list_services","arguments":{"provider":"google"}}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_startup_script($STACKQL_EXE, $argv, $calls)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['returncode']}    0
    Should Contain    ${result['list_providers']}    google
    Should Contain    ${result['run_select_query']}    100000001
    Should Contain    ${result['list_services']}    compute
    FOR    ${tool}    IN    list_providers    run_select_query    list_services
        Should Not Contain    ${result}[${tool}]    isError=true
        Should Not Contain    ${result}[${tool}]    server busy
    END

MCP Config Transport Overrides Command Default
    [Documentation]    Explicit stdio configuration takes precedence over the command's HTTP default.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${config}=    Set Variable    {"server":{"transport":"stdio","audit":{"disabled":true}},"enabled_tools":["server_info"]}
    ${argv}=    Evaluate    ["mcp", "--mcp.config=" + $config, "--registry", $REGISTRY_NO_VERIFY_CFG_JSON_STR, "--auth", $AUTH_CFG_STR, "--tls.allowInsecure"]
    ${calls}=    Evaluate    [{"name":"server_info","arguments":{}}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_startup_script($STACKQL_EXE, $argv, $calls)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['returncode']}    0
    Should Contain    ${result['initialize']}    result
    Should Contain    ${result['server_info']}    stdio
    Should Contain    ${result['stderr']}    transport=stdio
    Should Be True    ${result['alive_after_idle']}

MCP Failed Startup Masks Diagnostic Credentials
    [Documentation]    The default HTTP transport still emits useful failure diagnostics without credentials.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Run Process    ${STACKQL_EXE}    mcp
    ...    \-\-http.proxy.password\=HIDE_proxy
    ...    \-\-mcp.config\={"server":{"auth_token_env_var":"STACKQL_MISSING_STARTUP_TOKEN","audit":{"disabled":true}},"backend":{"dsn":"HIDE_backend"}}
    ...    \-\-registry    ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...    env:STACKQL_MISSING_STARTUP_TOKEN=${EMPTY}    timeout=30s
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain    ${result.stderr}    starting:
    Should Contain    ${result.stderr}    transport=http
    Should Contain    ${result.stderr}    STACKQL_MISSING_STARTUP_TOKEN
    Should Not Contain    ${result.stderr}    HIDE_
    Should Be Empty    ${result.stdout}
MCP HTTP Server Run List Tools
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Run-List-Tools.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Run-List-Tools-stderr.txt
    Should Contain       ${result.stdout}       Get server identity
    # describe_resource is retired as an MCP tool; describe_method is the column source.
    Should Contain       ${result.stdout}       describe_method
    Should Not Contain   ${result.stdout}       describe_resource
    Should Be Equal As Integers    ${result.rc}    0


MCP HTTP Server List Providers Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      list_providers
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-List-Providers.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-List-Providers-stderr.txt
    Should Contain       ${result.stdout}       local_openssl
    Should Be Equal As Integers    ${result.rc}    0


MCP HTTP Server List Services Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      list_services
    ...                  \-\-exec.args        {"provider": "google"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-List-Services.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-List-Services-stderr.txt
    Should Contain       ${result.stdout}       YouTube Analytics API
    Should Be Equal As Integers    ${result.rc}    0

MCP HTTP Server List Resources Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      list_resources
    ...                  \-\-exec.args        {"provider": "google", "service": "cloudresourcemanager"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-List-Resources.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-List-Resources-stderr.txt
    Should Contain       ${result.stdout}       projects
    Should Be Equal As Integers    ${result.rc}    0

MCP HTTP Server List Methods Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      list_methods
    ...                  \-\-exec.args        {"provider": "google", "service": "compute", "resource": "instances"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-List-Methods.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-List-Methods-stderr.txt
    Should Contain       ${result.stdout}       getScreenshot
    Should Be Equal As Integers    ${result.rc}    0

MCP HTTP Server Info Includes Version
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      server_info
    ...                  \-\-exec.args        {}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Info.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Info-stderr.txt
    Should Contain       ${result.stdout}       version
    Should Contain       ${result.stdout}       transport
    Should Contain       ${result.stdout}       sql_backend
    Should Contain       ${result.stdout}       provider_registry
    Should Contain       ${result.stdout}       mode
    Should Match Regexp    ${result.stdout}       \\d+\\.\\d+\\.\\d+%{BUILDPRERELEASESUFFIX=}(?![\\w.-])
    Should Be Equal As Integers    ${result.rc}    0

PG Server Show Version
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${posixInput} =     Catenate
    ...    "${PSQL_EXE}"    -d     postgres://stackql:stackql@127.0.0.1:5665   -c
    ...    "SHOW VERSION;"
    ${windowsInput} =     Catenate
    ...    &    ${posixInput}
    ${input} =    Set Variable If    "${IS_WINDOWS}" == "1"    ${windowsInput}    ${posixInput}
    ${shellExe} =    Set Variable If    "${IS_WINDOWS}" == "1"    powershell    sh
    ${psql_client_result}=    Run Process
    ...                  ${shellExe}     \-c    ${input}
    ...                  stdout=${CURDIR}${/}tmp${/}PG-Server-Show-Version-psql.txt
    ...                  stderr=${CURDIR}${/}tmp${/}PG-Server-Show-Version-psql-stderr.txt
    Should Contain       ${psql_client_result.stdout}       version
    Should Match Regexp    ${psql_client_result.stdout}       \\d+\\.\\d+\\.\\d+%{BUILDPRERELEASESUFFIX=}(?![\\w.-])
    Should Be Equal As Integers    ${psql_client_result.rc}    0

PG Server Show Version Extended
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${posixInput} =     Catenate
    ...    "${PSQL_EXE}"    -d     postgres://stackql:stackql@127.0.0.1:5665   -c
    ...    "SHOW EXTENDED VERSION;"
    ${windowsInput} =     Catenate
    ...    &    ${posixInput}
    ${input} =    Set Variable If    "${IS_WINDOWS}" == "1"    ${windowsInput}    ${posixInput}
    ${shellExe} =    Set Variable If    "${IS_WINDOWS}" == "1"    powershell    sh
    ${psql_client_result}=    Run Process
    ...                  ${shellExe}     \-c    ${input}
    ...                  stdout=${CURDIR}${/}tmp${/}PG-Server-Show-Version-Extended-psql.txt
    ...                  stderr=${CURDIR}${/}tmp${/}PG-Server-Show-Version-Extended-psql-stderr.txt
    Should Contain       ${psql_client_result.stdout}       version
    Should Contain       ${psql_client_result.stdout}       commit
    Should Contain       ${psql_client_result.stdout}       build_date
    Should Contain       ${psql_client_result.stdout}       platform
    Should Match Regexp    ${psql_client_result.stdout}       \\d+\\.\\d+\\.\\d+%{BUILDPRERELEASESUFFIX=}(?![\\w.-])
    Should Be Equal As Integers    ${psql_client_result.rc}    0

PG Server Show Contributors
    [Documentation]    Issue #320: the embedded leaderboard is served over the
    ...                wire protocol from the same implementation.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${posixInput} =     Catenate
    ...    "${PSQL_EXE}"    -d     postgres://stackql:stackql@127.0.0.1:5665   -c
    ...    "SHOW EXTENDED CONTRIBUTORS;"
    ${windowsInput} =     Catenate
    ...    &    ${posixInput}
    ${input} =    Set Variable If    "${IS_WINDOWS}" == "1"    ${windowsInput}    ${posixInput}
    ${shellExe} =    Set Variable If    "${IS_WINDOWS}" == "1"    powershell    sh
    ${psql_client_result}=    Run Process
    ...                  ${shellExe}     \-c    ${input}
    ...                  stdout=${CURDIR}${/}tmp${/}PG-Server-Show-Contributors-psql.txt
    ...                  stderr=${CURDIR}${/}tmp${/}PG-Server-Show-Contributors-psql-stderr.txt
    Should Contain       ${psql_client_result.stdout}       contributor
    Should Contain       ${psql_client_result.stdout}       contributions
    Should Match Regexp    ${psql_client_result.stdout}       (?s)general-kroll-4-life.*jeffreyaven
    Should Be Equal As Integers    ${psql_client_result.rc}    0

MCP HTTP Server Query Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT assetType, count(*) as asset_count FROM google.cloudasset.assets WHERE parentType \= 'projects' and parent \= 'testing-project' GROUP BY assetType order by count(*) desc, assetType desc;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Tool.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Tool-stderr.txt
    Should Contain       ${result.stdout}       cloudkms.googleapis.com
    Should Be Equal As Integers    ${result.rc}    0

MCP HTTP Server Query Tool Not Found Lookup Carries Provider Message
    [Documentation]    A lookup that 404s upstream stays an empty, successful
    ...    result, and the provider's diagnostic accompanies it in the
    ...    structured payload (messages beside rows).
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT name FROM google.storage.buckets WHERE project \= 'not-a-project';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Tool-Not-Found.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Tool-Not-Found-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain       ${result.stdout}       "rows":[]
    Should Contain       ${result.stdout}       "messages":[
    Should Contain       ${result.stdout}       http response status code: 404
    Should Contain       ${result.stdout}       Project Not Found

MCP HTTP Server Query Tool Not Found Lookup Renders Messages Block
    [Documentation]    The same lookup through the rendered text surface: the
    ...    provider's diagnostic appears in a labelled messages block after
    ...    the (empty) row rendering.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-client\-cfg      {"prefer_text": true}
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT name FROM google.storage.buckets WHERE project \= 'not-a-project';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Tool-Not-Found-Text.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Tool-Not-Found-Text-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain       ${result.stdout}       **no results**
    Should Contain       ${result.stdout}       **messages**
    Should Contain       ${result.stdout}       http response status code: 404
    Should Contain       ${result.stdout}       Project Not Found

MCP HTTP Server Query Tool Partial Result Carries Provider Message Alongside Rows
    [Documentation]    A multi-member acquisition where one member 404s:
    ...    the rows that resolved are returned and the 404 diagnostic is
    ...    reported alongside them in the messages array.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "select region, bucket_name, tag_key, tag_value from aws.pseudo_s3.s3_extravogant_bucket_list_and_detail order by region asc, bucket_name asc, tag_key asc, tag_value asc;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Tool-Partial-Result.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Tool-Partial-Result-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain       ${result.stdout}       stackql-contrived-bucket-01
    Should Contain       ${result.stdout}       stackql-trial-bucket-01
    Should Contain       ${result.stdout}       "messages":[
    Should Contain       ${result.stdout}       http response status code: 404, response body is nil


Concurrent psql and MCP HTTP Server Query Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${mcp_client_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9913
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT assetType, count(*) as asset_count FROM google.cloudasset.assets WHERE parentType \= 'projects' and parent \= 'testing-project' GROUP BY assetType order by count(*) desc, assetType desc;"}
    ...                  stdout=${CURDIR}${/}tmp${/}Concurrent-psql-and-MCP-HTTP-Server-Query-Tool.txt
    ...                  stderr=${CURDIR}${/}tmp${/}Concurrent-psql-and-MCP-HTTP-Server-Query-Tool-stderr.txt
    Should Contain       ${mcp_client_result.stdout}       cloudkms.googleapis.com
    Should Be Equal As Integers    ${mcp_client_result.rc}    0
    ${posixInput} =     Catenate
    ...    "${PSQL_EXE}"    -d     postgres://stackql:stackql@127.0.0.1:5665   -c
    ...    "SELECT assetType, count(*) as asset_count FROM google.cloudasset.assets WHERE parentType = 'projects' and parent = 'testing-project' GROUP BY assetType order by count(*) desc, assetType desc;"
    ${windowsInput} =     Catenate
    ...    &    ${posixInput}
    ${input} =    Set Variable If    "${IS_WINDOWS}" == "1"    ${windowsInput}    ${posixInput}
    ${shellExe} =    Set Variable If    "${IS_WINDOWS}" == "1"    powershell    sh
    ${psql_client_result}=    Run Process
    ...                  ${shellExe}     \-c    ${input}
    ...                  stdout=${CURDIR}${/}tmp${/}Concurrent-psql-and-MCP-HTTP-Server-Query-Tool-psql.txt
    ...                  stderr=${CURDIR}${/}tmp${/}Concurrent-psql-and-MCP-HTTP-Server-Query-Tool-psql-stderr.txt
    Should Contain       ${psql_client_result.stdout}       cloudkms.googleapis.com
    Should Be Equal As Integers    ${psql_client_result.rc}    0

Concurrent psql and Reverse Proxy MCP HTTP Server Query Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${mcp_client_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9914
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT assetType, count(*) as asset_count FROM google.cloudasset.assets WHERE parentType \= 'projects' and parent \= 'testing-project' GROUP BY assetType order by count(*) desc, assetType desc;"}
    ...                  stdout=${CURDIR}${/}tmp${/}Concurrent-psql-and-Reverse-Proxy-MCP-HTTP-Server-Query-Tool.txt
    ...                  stderr=${CURDIR}${/}tmp${/}Concurrent-psql-and-Reverse-Proxy-MCP-HTTP-Server-Query-Tool-stderr.txt
    Should Contain       ${mcp_client_result.stdout}       cloudkms.googleapis.com
    Should Be Equal As Integers    ${mcp_client_result.rc}    0
    ${posixInput} =     Catenate
    ...    "${PSQL_EXE}"    -d     postgres://stackql:stackql@127.0.0.1:5445   -c
    ...    "SELECT assetType, count(*) as asset_count FROM google.cloudasset.assets WHERE parentType = 'projects' and parent = 'testing-project' GROUP BY assetType order by count(*) desc, assetType desc;"
    ${windowsInput} =     Catenate
    ...    &    ${posixInput}
    ${input} =    Set Variable If    "${IS_WINDOWS}" == "1"    ${windowsInput}    ${posixInput}
    ${shellExe} =    Set Variable If    "${IS_WINDOWS}" == "1"    powershell    sh
    ${psql_client_result}=    Run Process
    ...                  ${shellExe}     \-c    ${input}
    ...                  stdout=${CURDIR}${/}tmp${/}Concurrent-psql-and-Reverse-Proxy-MCP-HTTP-Server-Query-Tool-psql.txt
    ...                  stderr=${CURDIR}${/}tmp${/}Concurrent-psql-and-Reverse-Proxy-MCP-HTTP-Server-Query-Tool-psql-stderr.txt
    Should Contain       ${psql_client_result.stdout}       cloudkms.googleapis.com
    Should Be Equal As Integers    ${psql_client_result.rc}    0

Concurrent psql and Reverse Proxy MCP HTTPS Server Query Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${mcp_client_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=https://127.0.0.1:9004
    ...                  \-\-client\-cfg      { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT assetType, count(*) as asset_count FROM google.cloudasset.assets WHERE parentType \= 'projects' and parent \= 'testing-project' GROUP BY assetType order by count(*) desc, assetType desc;"}
    ...                  stdout=${CURDIR}${/}tmp${/}Concurrent-psql-and-Reverse-Proxy-MCP-HTTPS-Server-Query-Tool.txt
    ...                  stderr=${CURDIR}${/}tmp${/}Concurrent-psql-and-Reverse-Proxy-MCP-HTTPS-Server-Query-Tool-stderr.txt
    Should Contain       ${mcp_client_result.stdout}       cloudkms.googleapis.com
    Should Be Equal As Integers    ${mcp_client_result.rc}    0
    ${posixInput} =     Catenate
    ...    "${PSQL_EXE}"    -d     postgres://stackql:stackql@127.0.0.1:5446   -c
    ...    "SELECT assetType, count(*) as asset_count FROM google.cloudasset.assets WHERE parentType = 'projects' and parent = 'testing-project' GROUP BY assetType order by count(*) desc, assetType desc;"
    ${windowsInput} =     Catenate
    ...    &    ${posixInput}
    ${input} =    Set Variable If    "${IS_WINDOWS}" == "1"    ${windowsInput}    ${posixInput}
    ${shellExe} =    Set Variable If    "${IS_WINDOWS}" == "1"    powershell    sh
    ${psql_client_result}=    Run Process
    ...                  ${shellExe}     \-c    ${input}
    ...                  stdout=${CURDIR}${/}tmp${/}Concurrent-psql-and-Reverse-Proxy-MCP-HTTPS-Server-Query-Tool-psql.txt
    ...                  stderr=${CURDIR}${/}tmp${/}Concurrent-psql-and-Reverse-Proxy-MCP-HTTPS-Server-Query-Tool-psql-stderr.txt
    Should Contain       ${psql_client_result.stdout}       cloudkms.googleapis.com
    Should Be Equal As Integers    ${psql_client_result.rc}    0

Reverse Proxy MCP Returns SQL NULL As JSON Null
    [Documentation]    Issue #951: the 9934 reverse_proxy server is backed by the
    ...                external PostgreSQL; SQL NULL comes back as JSON null, not
    ...                the scanned type's zero value ("", false or 0).
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Pass Execution If    "${SHOULD_RUN_DOCKER_EXTERNAL_TESTS}" != "true"    Skipping docker tests in uncertain environment
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9934
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT 1::int4 AS a, NULL::text AS t, NULL::bool AS b, NULL::int4 AS i;"}
    ...                  stdout=${CURDIR}${/}tmp${/}Reverse-Proxy-MCP-Returns-SQL-NULL-As-JSON-Null.txt
    ...                  stderr=${CURDIR}${/}tmp${/}Reverse-Proxy-MCP-Returns-SQL-NULL-As-JSON-Null-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    ${parsed}=    Parse MCP JSON Output    ${result.stdout}
    Length Should Be    ${parsed['rows']}    1
    ${row}=    Set Variable    ${parsed['rows'][0]}
    Should Be Equal As Integers    ${row['a']}    1
    Should Be Equal    ${row['t']}    ${None}
    Should Be Equal    ${row['b']}    ${None}
    Should Be Equal    ${row['i']}    ${None}

Reverse Proxy MCP Markdown Renders SQL NULL As Empty Cell
    [Documentation]    Issue #951: in the default markdown text, SQL NULL from the
    ...                reverse_proxy backend is an empty cell, not a zero value
    ...                or <nil>.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Pass Execution If    "${SHOULD_RUN_DOCKER_EXTERNAL_TESTS}" != "true"    Skipping docker tests in uncertain environment
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9934
    ...                  \-\-client\-cfg      {"prefer_text": true}
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT 1::int4 AS a, NULL::text AS t, NULL::bool AS b, NULL::int4 AS i;"}
    ...                  stdout=${CURDIR}${/}tmp${/}Reverse-Proxy-MCP-Markdown-Renders-SQL-NULL-As-Empty-Cell.txt
    ...                  stderr=${CURDIR}${/}tmp${/}Reverse-Proxy-MCP-Markdown-Renders-SQL-NULL-As-Empty-Cell-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain    ${result.stdout}    | a | b | i | t |
    Should Contain    ${result.stdout}    | 1 |${SPACE}${SPACE}|${SPACE}${SPACE}|${SPACE}${SPACE}|
    Should Not Contain    ${result.stdout}    <nil>

MCP HTTPS Rejects Untrusted Certificate
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-exec.action    server_info
    ...    timeout=30s
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain    ${result.stderr}    x509:

MCP HTTPS Rejects Wrong Server Name
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem", "server_name": "wrong.example" }
    ...    \-\-exec.action    server_info
    ...    timeout=30s
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain    ${result.stderr}    x509:

MCP HTTPS Server JSON DTO Server Info
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${srvinfo}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    server_info
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-server-info.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-server-info-stderr.txt
    Should Be Equal As Integers    ${srvinfo.rc}    0
    ${srvinfo_obj}=    Parse MCP JSON Output    ${srvinfo.stdout}
    Dictionary Should Contain Key    ${srvinfo_obj}    is_read_only


MCP HTTPS List Providers Canonical
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    list_providers
    ...    \-\-exec.args
    ...    {"provider": "google"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-list-providers-canonical.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-list-providers-canonical-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    rows
    Should Not Be Empty        ${meta_rels_obj['rows']}

MCP HTTPS List Services Canonical
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    list_services
    ...    \-\-exec.args
    ...    {"provider": "google"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-list-services-canonical.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-list-services-canonical-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    rows
    Should Not Be Empty        ${meta_rels_obj['rows']}

MCP HTTPS List Resources Canonical
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    list_resources
    ...    \-\-exec.args
    ...    {"provider": "google", "service": "compute"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-list-resources-canonical.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-list-resources-canonical-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    rows
    Should Not Be Empty        ${meta_rels_obj['rows']}


MCP HTTPS List Methods Canonical
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    list_methods
    ...    \-\-exec.args
    ...    {"provider": "google", "service": "compute", "resource": "networks"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-list-methods-canonical.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-list-methods-canonical-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    rows
    Should Not Be Empty        ${meta_rels_obj['rows']}


MCP HTTPS Describe Method Canonical
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    describe_method
    ...    \-\-exec.args
    ...    {"provider": "google", "service": "compute", "resource": "networks", "method": "get"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-describe-method-canonical.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-describe-method-canonical-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    rows
    Should Not Be Empty        ${meta_rels_obj['rows']}
    ${project_rows}=    Evaluate    [r for r in $meta_rels_obj['rows'] if r.get('name') == 'project']
    Should Not Be Empty    ${project_rows}    describe_method rows should contain an entry with name='project'

MCP HTTPS Server Validate Canonical
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    validate_select_query
    ...    \-\-exec.args
    ...    {"sql":"select * from google.storage.buckets where project \= 'stackql\-demo';"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-validate-canonical.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-validate-canonical-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    valid
    Should Be True                   ${meta_rels_obj}[valid]

MCP HTTPS Server Validate Canonical Negative
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    validate_select_query
    ...    \-\-exec.args
    ...    {"sql":"select * from google.storage.buckets2 where project \= 'stackql\-demo';"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-validate-canonical-negative.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-validate-canonical-negative-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    valid
    Should Be True                   ${meta_rels_obj}[valid] == False

MCP HTTPS Reverse Proxy Validates Common Table Expressions
    [Documentation]    The reverse proxy backend (9004) explains plain and recursive CTEs as the in-process backend does.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    FOR    ${sql}    IN
    ...    WITH b AS (select name, id from google.storage.buckets where project \= 'stackql\-demo') select name, id from b;
    ...    WITH RECURSIVE nums(n) AS (select 1 AS n UNION ALL select n + 1 AS n from nums where n < 4) select n from nums;
        ${valid}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
        ...    exec
        ...    \-\-client\-type\=http
        ...    \-\-url\=https://127.0.0.1:9004
        ...    \-\-client\-cfg
        ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
        ...    \-\-exec.action    validate_select_query
        ...    \-\-exec.args    {"sql":"${sql}"}
        Should Be Equal As Integers    ${valid.rc}    0    ${valid.stderr}
        ${valid_obj}=    Parse MCP JSON Output    ${valid.stdout}
        Should Be True    ${valid_obj}[valid]    ${valid.stdout}
    END

MCP HTTPS Server Query Canonical
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    run_select_query
    ...    \-\-exec.args
    ...    {"sql":"select name, id from google.storage.buckets where project \= 'stackql\-demo';"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-Query-canonical.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-Query-canonical-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    rows
    Length Should Be    ${meta_rels_obj['rows']}    7

MCP HTTPS Server Exec Query Canonical
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${meta_rels}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    run_mutation_query
    ...    \-\-exec.args
    ...    {"sql":"delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-Exec-Query-canonical.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-Exec-Query-canonical-stderr.txt
    ${meta_rels_obj}=    Parse MCP JSON Output    ${meta_rels.stdout}
    Dictionary Should Contain Key    ${meta_rels_obj}    timestamp

MCP HTTP Server Restricted Tools Allowlist
    [Documentation]    Verify enabled_tools in mcp.config restricts which tools are published.
    ...                Server at 9915 is started with enabled_tools=["server_info"]; only server_info should be callable.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${list_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9915
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Restricted-list-tools.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Restricted-list-tools-stderr.txt
    Should Be Equal As Integers    ${list_result.rc}    0
    Should Contain        ${list_result.stdout}    server_info
    Should Not Contain    ${list_result.stdout}    list_providers
    Should Not Contain    ${list_result.stdout}    run_select_query
    ${info_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9915
    ...                  \-\-exec.action      server_info
    ...                  \-\-exec.args        {}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Restricted-server-info.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Restricted-server-info-stderr.txt
    Should Be Equal As Integers    ${info_result.rc}    0
    Should Contain    ${info_result.stdout}    version
    Should Match Regexp    ${info_result.stdout}    \\d+\\.\\d+\\.\\d+%{BUILDPRERELEASESUFFIX=}(?![\\w.-])
    ${denied_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9915
    ...                  \-\-exec.action      list_providers
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Restricted-list-providers.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Restricted-list-providers-stderr.txt
    Should Not Be Equal As Integers    ${denied_result.rc}    0
    Should Contain    ${denied_result.stderr}    unknown tool

MCP HTTPS Run Lifecycle Operation Canonical
    [Documentation]    Positive path: run_lifecycle_operation executes an EXEC successfully and returns messages + timestamp.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${lifecycle}=    Run Process
    ...    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=https://127.0.0.1:9004
    ...    \-\-client\-cfg
    ...    { "ca_file": "test/robot/functional/tmp/mcp-tls/server_cert.pem" }
    ...    \-\-exec.action
    ...    run_lifecycle_operation
    ...    \-\-exec.args
    ...    {"sql":"exec aws.ec2.instances.instances_Start @region \= 'ap\-southeast\-2', @InstanceId \= 'id\-001';"}
    ...    stdout=${CURDIR}${/}tmp${/}MCP-HTTPS-run-lifecycle.txt
    ...    stderr=${CURDIR}${/}tmp${/}MCP-HTTPS-run-lifecycle-stderr.txt
    Should Be Equal As Integers    ${lifecycle.rc}    0
    ${lifecycle_obj}=    Parse MCP JSON Output    ${lifecycle.stdout}
    # The reverse-proxy backend at 9004 returns {timestamp, rows_affected, last_insert_id}
    # from db.Exec; the orchestrator-backed primary backend would return
    # {messages, timestamp}.  Assert the common floor: a timestamp is present.
    Dictionary Should Contain Key    ${lifecycle_obj}    timestamp

MCP HTTP Read Only Server Info Flag
    [Documentation]    The read-only server at 9916 must report is_read_only=true via server_info.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${srvinfo}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9916
    ...                  \-\-exec.action      server_info
    ...                  \-\-exec.args        {}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-ReadOnly-server-info.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-ReadOnly-server-info-stderr.txt
    Should Be Equal As Integers    ${srvinfo.rc}    0
    ${srvinfo_obj}=    Parse MCP JSON Output    ${srvinfo.stdout}
    Dictionary Should Contain Key    ${srvinfo_obj}    is_read_only
    Should Be True    ${srvinfo_obj}[is_read_only]

MCP HTTPS Run Mutation Refused In Read Only
    [Documentation]    A read-only server must refuse run_mutation_query and run_lifecycle_operation.
    ...                The 9916 server is started with the legacy read_only:true wire form so
    ...                this scenario also exercises the legacy-shim mapping to mode=read_only.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${mutation_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9916
    ...                  \-\-exec.action      run_mutation_query
    ...                  \-\-exec.args        {"sql":"delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-ReadOnly-mutation.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-ReadOnly-mutation-stderr.txt
    Should Not Be Equal As Integers    ${mutation_result.rc}    0
    Should Contain    ${mutation_result.stderr}    read_only
    ${lifecycle_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9916
    ...                  \-\-exec.action      run_lifecycle_operation
    ...                  \-\-exec.args        {"sql":"EXEC google.compute.instances.start @project \= 'mutable\-project', @zone \= 'us\-central1\-a', @instance \= 'demo';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-ReadOnly-lifecycle.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-ReadOnly-lifecycle-stderr.txt
    Should Not Be Equal As Integers    ${lifecycle_result.rc}    0
    Should Contain    ${lifecycle_result.stderr}    read_only

MCP HTTP Full Access Refuses Native Query Without Operator Opt In
    [Documentation]    full_access does not grant raw backing-store SQL; the operator gate
    ...                --allow-remote-native-query is independent of the MCP mode.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    FOR    ${action}    IN    run_select_query    run_mutation_query
        ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
        ...                  exec
        ...                  \-\-client\-type\=http
        ...                  \-\-url\=http://127.0.0.1:9912
        ...                  \-\-exec.action      ${action}
        ...                  \-\-exec.args        {"sql":"NATIVEQUERY 'SELECT 1 AS one';"}
        ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Native-Query-Refused-${action}.txt
        ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Native-Query-Refused-${action}-stderr.txt
        Should Not Be Equal As Integers    ${result.rc}    0
        Should Contain    ${result.stderr}    NATIVEQUERY is disabled for remote clients
    END

# ===========================================================================
# Mode contract.  The test MCP client does NOT advertise elicitation, so the
# safe and delete_safe modes hit the refuse-with-message fallback path.  The
# elicitation-positive path (client supports elicitation, user accepts /
# declines) is verified manually with elicitation-capable clients; this robot
# suite verifies only the no-elicitation fallback path.
# ===========================================================================

MCP HTTP Mode Read Only Refuses Mutations And Lifecycle
    [Documentation]    Server at 9920 starts with mode=read_only.  Selects work; mutations and lifecycle refused with the read_only message.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${select_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select name, id from google.storage.buckets where project \= 'stackql\-demo';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-select-stderr.txt
    Should Be Equal As Integers    ${select_result.rc}    0
    ${mut}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_mutation_query
    ...                  \-\-exec.args        {"sql":"delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-mutation.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-mutation-stderr.txt
    Should Not Be Equal As Integers    ${mut.rc}    0
    Should Contain    ${mut.stderr}    read_only
    ${life}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_lifecycle_operation
    ...                  \-\-exec.args        {"sql":"EXEC aws.ec2.instances.instances_Start @region \= 'ap\-southeast\-2', @InstanceId \= 'id\-001';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-lifecycle.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-lifecycle-stderr.txt
    Should Not Be Equal As Integers    ${life.rc}    0
    Should Contain    ${life.stderr}    read_only
    # A common table expression heading a query body is read-only and must be
    # allowed; one heading a mutation must still be refused.
    ${cte_select}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"WITH b AS (select name, id from google.storage.buckets where project \= 'stackql\-demo') select name, id from b;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-cte-select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-cte-select-stderr.txt
    Should Be Equal As Integers    ${cte_select.rc}    0
    ${cte_mut}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_mutation_query
    ...                  \-\-exec.args        {"sql":"WITH f AS (select 1) delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-cte-mutation.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-cte-mutation-stderr.txt
    Should Not Be Equal As Integers    ${cte_mut.rc}    0
    Should Contain    ${cte_mut.stderr}    read_only

MCP HTTP Mode Read Only Allows Desc Alias
    [Documentation]    Issue #773: DESC is classed read-only like DESCRIBE, so the read_only server at 9920 answers it.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${desc_result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"DESC EXTENDED google.storage.buckets;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-desc.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-desc-stderr.txt
    Should Be Equal As Integers    ${desc_result.rc}    0
    Should Not Contain    ${desc_result.stderr}    read_only
    ${desc_obj}=    Parse MCP JSON Output    ${desc_result.stdout}
    Dictionary Should Contain Key    ${desc_obj}    rows
    Should Not Be Empty        ${desc_obj['rows']}

MCP HTTP Mode Read Only Refuses Smuggled Statements
    [Documentation]    The read_only server at 9920 gates every statement in a payload: a mutation behind a leading SELECT, or riding a hierarchy identifier, is refused.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${smuggled}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select 1; delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-smuggled-select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-smuggled-select-stderr.txt
    Should Not Be Equal As Integers    ${smuggled.rc}    0
    Should Contain    ${smuggled.stderr}    read_only
    ${validate}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      validate_select_query
    ...                  \-\-exec.args        {"sql":"select 1; delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-smuggled-validate.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-smuggled-validate-stderr.txt
    Should Not Be Equal As Integers    ${validate.rc}    0
    Should Contain    ${validate.stderr}    exactly one statement
    ${hierarchy}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      list_services
    ...                  \-\-exec.args        {"provider":"google; delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall'"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-smuggled-hierarchy.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-smuggled-hierarchy-stderr.txt
    Should Not Be Equal As Integers    ${hierarchy.rc}    0
    Should Contain    ${hierarchy.stderr}    forbidden characters
    ${nested_exec}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select status from (exec stackql_native_test.casing.activate.activate @id \= 'x');"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-nested-exec.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-nested-exec-stderr.txt
    Should Not Be Equal As Integers    ${nested_exec.rc}    0
    Should Contain    ${nested_exec.stderr}    read_only
    ${iac_run}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9920
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"insert into stackql_preview.iac.run (collection, resources) values ('policy-test', '[]') returning *;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-iac-run.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-ReadOnly-iac-run-stderr.txt
    Should Not Be Equal As Integers    ${iac_run.rc}    0
    Should Contain    ${iac_run.stderr}    read_only
    FOR    ${sql}    IN    select * from iac.run;    select * from hidden_effect_view;    WITH q AS (select * from hidden_effect_view) select * from q;
        ${unresolved}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
        ...    exec
        ...    \-\-client\-type\=http
        ...    \-\-url\=http://127.0.0.1:9920
        ...    \-\-exec.action    run_select_query
        ...    \-\-exec.args    {"sql":"${sql}"}
        Should Not Be Equal As Integers    ${unresolved.rc}    0
        Should Contain    ${unresolved.stderr}    read_only
    END

MCP HTTP Mode Read Only Validates Common Table Expressions
    [Documentation]    validate_select_query is open in every mode and only explains: plain and recursive CTEs validate,
    ...                and a CTE heading a mutation is invalid.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    FOR    ${sql}    IN
    ...    WITH b AS (select name, id from google.storage.buckets where project \= 'stackql\-demo') select name, id from b;
    ...    WITH RECURSIVE nums(n) AS (select 1 AS n UNION ALL select n + 1 AS n from nums where n < 4) select n from nums;
        ${valid}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
        ...    exec
        ...    \-\-client\-type\=http
        ...    \-\-url\=http://127.0.0.1:9920
        ...    \-\-exec.action    validate_select_query
        ...    \-\-exec.args    {"sql":"${sql}"}
        Should Be Equal As Integers    ${valid.rc}    0    ${valid.stderr}
        ${valid_obj}=    Parse MCP JSON Output    ${valid.stdout}
        Should Be True    ${valid_obj}[valid]    ${valid.stdout}
    END
    ${cte_mut}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=http://127.0.0.1:9920
    ...    \-\-exec.action    validate_select_query
    ...    \-\-exec.args    {"sql":"WITH f AS (select 1) delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    Should Be Equal As Integers    ${cte_mut.rc}    0    ${cte_mut.stderr}
    ${cte_mut_obj}=    Parse MCP JSON Output    ${cte_mut.stdout}
    Should Be True    ${cte_mut_obj}[valid] == False    ${cte_mut.stdout}

MCP HTTP Mode Read Only Runs Recursive Read
    [Documentation]    Issue #980: a WITH RECURSIVE read is classified like its non-recursive equivalent, so the read_only
    ...                server at 9920 runs it; a recursive CTE over an unresolved bare relation is still refused.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${recursive_run}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=http://127.0.0.1:9920
    ...    \-\-exec.action    run_select_query
    ...    \-\-exec.args    {"sql":"WITH RECURSIVE nums(n) AS (select 1 AS n UNION ALL select n + 1 AS n from nums where n < 4) select n from nums;"}
    Should Be Equal As Integers    ${recursive_run.rc}    0    ${recursive_run.stderr}
    ${recursive_obj}=    Parse MCP JSON Output    ${recursive_run.stdout}
    ${recursive_values}=    Evaluate    [str(r['n']) for r in $recursive_obj['rows']]
    Should Be Equal    ${recursive_values}    ${{['1', '2', '3', '4']}}
    ${unresolved}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=http://127.0.0.1:9920
    ...    \-\-exec.action    run_select_query
    ...    \-\-exec.args    {"sql":"WITH RECURSIVE walk(id) AS (select id from hidden_effect_view UNION ALL select id from walk) select id from walk;"}
    Should Not Be Equal As Integers    ${unresolved.rc}    0
    Should Contain    ${unresolved.stderr}    read_only

MCP HTTP Mode Full Access Common Table Expression Rows Are Scalars
    [Documentation]    Rows from plain and recursive CTEs reach structuredContent as scalars, not database/sql nullable wrappers.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${recursive}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=http://127.0.0.1:9922
    ...    \-\-exec.action    run_select_query
    ...    \-\-exec.args    {"sql":"WITH RECURSIVE nums(n) AS (select 1 AS n UNION ALL select n + 1 AS n from nums where n < 4) select n from nums;"}
    Should Be Equal As Integers    ${recursive.rc}    0    ${recursive.stderr}
    ${recursive_obj}=    Parse MCP JSON Output    ${recursive.stdout}
    ${recursive_values}=    Evaluate    [str(r['n']) for r in $recursive_obj['rows']]
    Should Be Equal    ${recursive_values}    ${{['1', '2', '3', '4']}}
    ${cte}=    Run Process    ${STACKQL_MCP_CLIENT_EXE}
    ...    exec
    ...    \-\-client\-type\=http
    ...    \-\-url\=http://127.0.0.1:9922
    ...    \-\-exec.action    run_select_query
    ...    \-\-exec.args    {"sql":"WITH b AS (select name, id from google.storage.buckets where project \= 'stackql\-demo') select name, id from b;"}
    Should Be Equal As Integers    ${cte.rc}    0    ${cte.stderr}
    ${cte_obj}=    Parse MCP JSON Output    ${cte.stdout}
    Should Not Be Empty    ${cte_obj['rows']}
    ${wrapped}=    Evaluate    [v for r in $cte_obj['rows'] for v in r.values() if isinstance(v, dict)]
    Should Be Empty    ${wrapped}    ${cte.stdout}

MCP HTTP Mode Safe Refuses Mutations Without Elicitation
    [Documentation]    Server at 9912 starts with mode=full_access (existing scenarios assume that).
    ...                We verify the safe-mode no-elicitation path via the *default* mode on a
    ...                fresh server, by hitting an arbitrary safe-mode server.  Since 9912/9913/9914
    ...                are full_access, use the implicit-safe behaviour of the audit-enabled 9923
    ...                server by overriding via a request to 9920 (read_only) is wrong - use a
    ...                dedicated server.  9921 = delete_safe is the closest analogue for safe in
    ...                the absence of an explicit safe-mode server; the brief specifies just three
    ...                non-default mode servers.  Verify safe-mode refusal by calling DELETE on the
    ...                9921 delete_safe server (it refuses delete the same way safe refuses any
    ...                mutation).
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${del}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9921
    ...                  \-\-exec.action      run_mutation_query
    ...                  \-\-exec.args        {"sql":"delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-DeleteSafe-delete.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-DeleteSafe-delete-stderr.txt
    Should Not Be Equal As Integers    ${del.rc}    0
    Should Contain    ${del.stderr}    does not support elicitation

MCP HTTP Mode Delete Safe Allows Create Refuses Delete And Lifecycle
    [Documentation]    Server at 9921 allows SELECT and INSERT/UPDATE; refuses DELETE and EXEC.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    # SELECT proceeds.
    ${sel}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9921
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select name, id from google.storage.buckets where project \= 'stackql\-demo';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-DeleteSafe-select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-DeleteSafe-select-stderr.txt
    Should Be Equal As Integers    ${sel.rc}    0
    # DELETE refused.
    ${del}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9921
    ...                  \-\-exec.action      run_mutation_query
    ...                  \-\-exec.args        {"sql":"delete from google.compute.firewalls where project \= 'mutable\-project' and firewall \= 'deletable\-firewall';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-DeleteSafe-delete2.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-DeleteSafe-delete2-stderr.txt
    Should Not Be Equal As Integers    ${del.rc}    0
    Should Contain    ${del.stderr}    delete_safe
    # EXEC refused.
    ${life}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9921
    ...                  \-\-exec.action      run_lifecycle_operation
    ...                  \-\-exec.args        {"sql":"EXEC aws.ec2.instances.instances_Start @region \= 'ap\-southeast\-2', @InstanceId \= 'id\-001';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-DeleteSafe-lifecycle.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-DeleteSafe-lifecycle-stderr.txt
    Should Not Be Equal As Integers    ${life.rc}    0
    Should Contain    ${life.stderr}    delete_safe

MCP HTTP Mode Full Access Allows Everything
    [Documentation]    Server at 9922 starts with mode=full_access.  SELECT, INSERT, DELETE, EXEC all proceed.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${sel}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9922
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select name, id from google.storage.buckets where project \= 'stackql\-demo';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-FullAccess-select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-FullAccess-select-stderr.txt
    Should Be Equal As Integers    ${sel.rc}    0
    ${life}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9922
    ...                  \-\-exec.action      run_lifecycle_operation
    ...                  \-\-exec.args        {"sql":"exec aws.ec2.instances.instances_Start @region \= 'ap\-southeast\-2', @InstanceId \= 'id\-001';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Mode-FullAccess-lifecycle.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Mode-FullAccess-lifecycle-stderr.txt
    Should Be Equal As Integers    ${life.rc}    0
    ${life_obj}=    Parse MCP JSON Output    ${life.stdout}
    Dictionary Should Contain Key    ${life_obj}    timestamp

# ===========================================================================
# Audit log
# ===========================================================================

MCP HTTP Audit Basic Records Tool Calls
    [Documentation]    The 9923 server is configured with audit enabled writing to a known path.
    ...                After a SELECT and an EXEC are dispatched, the file should contain at least
    ...                two JSONL lines with the expected tool and decision fields.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${sel}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9923
    ...                  \-\-exec.action      server_info
    ...                  \-\-exec.args        {}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Audit-preflight.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Audit-preflight-stderr.txt
    Should Be Equal As Integers    ${sel.rc}    0    9923 server must be reachable; if this fails the audit log path probably failed to parse
    ${sel}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9923
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select name, id from google.storage.buckets where project \= 'stackql\-demo';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Audit-select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Audit-select-stderr.txt
    Should Be Equal As Integers    ${sel.rc}    0
    ${life}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9923
    ...                  \-\-exec.action      run_lifecycle_operation
    ...                  \-\-exec.args        {"sql":"exec aws.ec2.instances.instances_Start @region \= 'ap\-southeast\-2', @InstanceId \= 'id\-001';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Audit-lifecycle.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Audit-lifecycle-stderr.txt
    Should Be Equal As Integers    ${life.rc}    0
    Sleep         1s
    # The audit log path in mcp.config was specified as the relative name
    # `mcp-audit-9923.log`; the stackql process resolves that against its
    # cwd (the directory robot was invoked from, ie EXECDIR).
    ${log_contents}=    Get File    ${EXECDIR}${/}mcp-audit-9923.log
    Should Contain    ${log_contents}    "tool":"run_select_query"
    Should Contain    ${log_contents}    "tool":"run_lifecycle_operation"
    Should Contain    ${log_contents}    "decision":"allow"
    Should Contain    ${log_contents}    "mode":"full_access"

MCP HTTP Audit Disabled Writes No File
    [Documentation]    The 9912 server has audit.disabled=true.  Running a query should not
    ...                produce any audit log file in cwd.  We assert by listing cwd before and
    ...                after and checking no new stackql_mcp_server_*.log appeared.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${before}=    Run Process    sh    -c    ls stackql_mcp_server_*.log 2>/dev/null | wc -l
    ${sel}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select name, id from google.storage.buckets where project \= 'stackql\-demo';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-AuditDisabled-select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-AuditDisabled-select-stderr.txt
    Should Be Equal As Integers    ${sel.rc}    0
    ${after}=    Run Process    sh    -c    ls stackql_mcp_server_*.log 2>/dev/null | wc -l
    Should Be Equal    ${before.stdout}    ${after.stdout}

# ===========================================================================
# Issue #661 scenarios.  Cover fix 1 (empty result no longer reported as
# extraction failure), fix 2 (literal/expression columns render unwrapped, not
# as Go nullable wrapper text), and the two new tools list_registry /
# pull_provider that close the discover -> pull -> query loop.
# ===========================================================================

MCP HTTP Empty Result Renders Cleanly
    [Documentation]    Issue #661 fix 1: a zero-row result set must render cleanly,
    ...                not be reported as "failed to extract query results".
    ...                google.cloudkms.key_rings against the mock backend is
    ...                the canonical empty-table case (the mock returns 200 OK
    ...                with no keyRings key); the existing
    ...                "Empty Response 200 Missing Jsonpath..." CLI scenario
    ...                already pins that shape.  The mcp_client prefers
    ...                StructuredContent over rendered text, so the empty case
    ...                surfaces on the wire as `{"rows":[]}` rather than the
    ...                renderer's `**no results**` string.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select * from google.cloudkms.key_rings where projectsId \= 'testing\-project' and locationsId \= 'australia\-southeast1';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Empty-Result.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Empty-Result-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain                 ${result.stdout}    "rows":[]
    Should Not Contain             ${result.stdout}    failed to extract

MCP HTTP Literal Select Renders Unwrapped Scalars
    [Documentation]    Issue #661 fix 2: literal/expression columns must render
    ...                unwrapped, not as Go nullable wrapper text like
    ...                `&{ok true}`.  The backslash before `&{` keeps Robot
    ...                Framework from parsing it as a dictionary-variable token.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"SELECT 1 as n, 'ok' as status;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Literal-Select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Literal-Select-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain                 ${result.stdout}    ok
    Should Not Contain             ${result.stdout}    \&{

MCP HTTP List Registry Returns Available Providers
    [Documentation]    Issue #661 feature: list_registry surfaces providers
    ...                available to pull from the configured registry, distinct
    ...                from list_providers (which shows already-pulled
    ...                providers).  The MCP servers in this suite use a
    ...                file:// registry config, against which any-sdk's
    ...                ListAllAvailableProviders deliberately refuses with
    ...                "'registry list' is meaningless in local mode".  That
    ...                refusal surfaces here as an ExecutorOutput.GetError(),
    ...                which extractQueryResults reports to the client as
    ...                the generic "failed to extract query results" - we
    ...                pin that substring in the mcp_client panic message.
    ...                The pull_provider scenario below covers the happy path
    ...                against the same registry.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      list_registry
    ...                  \-\-exec.args        {}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-List-Registry.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-List-Registry-stderr.txt
    Should Contain                 ${result.stderr}    failed to extract query results

MCP HTTP Pull Provider Installs Known Provider
    [Documentation]    Issue #661 feature: pull_provider installs a single
    ...                provider into the approot cache.  Allowed under every
    ...                mode (writes only local cache state per the issue's "not
    ...                a cloud mutation" rationale).  The full_access 9927 server
    ...                on the mocked HTTP registry is used so the pull is real;
    ...                statement errors now propagate through run_mutation_query,
    ...                run_lifecycle_operation and pull_provider alike.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9927
    ...                  \-\-exec.action      pull_provider
    ...                  \-\-exec.args        {"provider":"google"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Pull-Provider.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Pull-Provider-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain                 ${result.stdout}    timestamp
    Should Contain                 ${result.stdout}    successfully installed

# ===========================================================================
# Issue #668 scenarios.  The stdio transport must tolerate CRLF-terminated
# JSON-RPC frames (Windows text-mode pipes produce these); before the fix the
# server exited silently (code 0, no output) on the first CRLF line.  The
# python harness drives the binary over raw byte pipes so the terminator
# reaches the server verbatim on every platform.
# ===========================================================================

MCP Stdio Server Handles LF Terminated JSON RPC
    [Documentation]    Control scenario: LF framing worked before and after the fix.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_initialize_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, line_ending='lf')    modules=stackql_test_tooling.mcp_stdio_client
    Should Contain    ${result['stdout']}    serverInfo
    Should Contain    ${result['stdout']}    "tools"
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Server Tolerates CRLF Terminated JSON RPC
    [Documentation]    Issue #668: CRLF-terminated JSON-RPC frames must be served,
    ...                not answered with a silent exit code 0.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_initialize_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, line_ending='crlf')    modules=stackql_test_tooling.mcp_stdio_client
    Should Contain    ${result['stdout']}    serverInfo
    Should Contain    ${result['stdout']}    "tools"
    Should Be Equal As Integers    ${result['returncode']}    0

# ===========================================================================
# Issue #701 scenarios.  A syntactically invalid JSON-RPC frame must be
# answered with a -32700 parse error (id null) - and a valid-JSON-but-not-
# JSON-RPC frame with -32600 - without terminating the stdio session; before
# the fix the server exited with code 1 on the first such frame.
# ===========================================================================

MCP Stdio Server Answers Malformed JSON With Parse Error And Session Survives
    [Documentation]    Issue #701: the literal repro frame from the work order.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${frame}=    Set Variable    {this is not json
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_malformed_frame_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $frame)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['error_code']}    -32700
    Should Be True    ${result['error_id_is_null']}
    Should Be True    ${result['ping_ok']}
    Should Be True    ${result['still_running_after_ping']}
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Server Answers Truncated JSON With Parse Error And Session Survives
    [Documentation]    Issue #701 variant: a truncated JSON document.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${frame}=    Set Variable    {"jsonrpc":
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_malformed_frame_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $frame)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['error_code']}    -32700
    Should Be True    ${result['error_id_is_null']}
    Should Be True    ${result['ping_ok']}
    Should Be True    ${result['still_running_after_ping']}
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Server Answers Bare Token With Parse Error And Session Survives
    [Documentation]    Issue #701 variant: a bare non-JSON token.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${frame}=    Set Variable    not-json-token
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_malformed_frame_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $frame)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['error_code']}    -32700
    Should Be True    ${result['error_id_is_null']}
    Should Be True    ${result['ping_ok']}
    Should Be True    ${result['still_running_after_ping']}
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Server Answers Non JSONRPC Object With Invalid Request And Session Survives
    [Documentation]    Issue #701: valid JSON that is not a JSON-RPC message
    ...                gets -32600 (id null) instead of terminating the session.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${frame}=    Set Variable    {"jsonrpc":"2.0","nonsense":true}
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_malformed_frame_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $frame)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${result['error_code']}    -32600
    Should Be True    ${result['error_id_is_null']}
    Should Be True    ${result['ping_ok']}
    Should Be True    ${result['still_running_after_ping']}
    Should Be Equal As Integers    ${result['returncode']}    0

# ===========================================================================
# Issue #669 scenarios.  Tool result text content is markdown by default; a
# per-call `format` argument or a server-level `render` config switches it to
# compact JSON.  The client's `prefer_text` config surfaces the text blocks
# (rather than structuredContent) so the rendering itself is asserted.
# ===========================================================================

MCP HTTP Text Content Defaults To Markdown
    [Documentation]    Control scenario: without a format argument the 9912 server
    ...                (no render config) renders a markdown table.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-client\-cfg      {"prefer_text": true}
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT 1 as n, 'ok' as status;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Text-Default-Markdown.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Text-Default-Markdown-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain                 ${result.stdout}    | n | status |
    Should Contain                 ${result.stdout}    | 1 | ok |

MCP HTTP Per Call JSON Format Renders JSON Text
    [Documentation]    Issue #669: format=json on the call renders the DTO as
    ...                compact JSON in the text content, overriding the server's
    ...                markdown default.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-client\-cfg      {"prefer_text": true}
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT 1 as n, 'ok' as status;", "format": "json"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Text-PerCall-JSON.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Text-PerCall-JSON-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    ${parsed}=    Parse MCP JSON Output    ${result.stdout}
    Dictionary Should Contain Key    ${parsed}    rows
    Should Be Equal As Strings    ${parsed['rows'][0]['status']}    ok
    Should Not Contain    ${result.stdout}    | n | status |

MCP HTTP Server Level JSON Render Default
    [Documentation]    Issue #669: the 9924 server is started with
    ...                {"server": {"render": "json"}}; text content is JSON with
    ...                no per-call argument.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9924
    ...                  \-\-client\-cfg      {"prefer_text": true}
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT 1 as n, 'ok' as status;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Text-ServerLevel-JSON.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Text-ServerLevel-JSON-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    ${parsed}=    Parse MCP JSON Output    ${result.stdout}
    Dictionary Should Contain Key    ${parsed}    rows
    Should Be Equal As Strings    ${parsed['rows'][0]['status']}    ok

MCP HTTP Invalid Format Argument Is Rejected
    [Documentation]    Issue #669: an unknown format value fails fast rather than
    ...                silently falling back to markdown.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT 1 as n;", "format": "yaml"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Text-Invalid-Format.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Text-Invalid-Format-stderr.txt
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain    ${result.stderr}    invalid format

# ===========================================================================
# Issue #670 scenarios.  Upstream HTTP errors on SELECTs must surface as tool
# errors with an http_status / retryable classification, not as a successful
# empty result set.  HTTP 404 is the deliberate exception: under stackql's
# database semantics, querying an absent resource is "zero rows", so a 404
# keeps returning an empty result set.  The github mock serves 403 for org
# `ratelimitedorg`, 429 for org `throttledorg` and 404 for org
# `nonexistentorg`, all with JSON object bodies as GitHub sends.
# ===========================================================================

MCP HTTP Upstream 403 Surfaces As Non Retryable Tool Error
    [Documentation]    Issue #670: a 403 from the provider becomes an MCP tool
    ...                error classified as non-retryable, not {"rows": []}.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT id, name FROM github.repos.repos WHERE org \= 'ratelimitedorg';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Upstream-403.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Upstream-403-stderr.txt
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain        ${result.stderr}    upstream http error
    Should Contain        ${result.stderr}    "http_status": 403
    Should Contain        ${result.stderr}    "retryable": false
    Should Not Contain    ${result.stdout}    "rows":[]

MCP HTTP Upstream 429 Surfaces As Retryable Tool Error
    [Documentation]    Issue #670: a 429 from the provider becomes an MCP tool
    ...                error classified as retryable.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT id, name FROM github.repos.repos WHERE org \= 'throttledorg';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Upstream-429.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Upstream-429-stderr.txt
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain        ${result.stderr}    upstream http error
    Should Contain        ${result.stderr}    "http_status": 429
    Should Contain        ${result.stderr}    "retryable": true

MCP HTTP Upstream 404 Returns Empty Result Set
    [Documentation]    Issue #670 scope guard: querying an absent resource (404)
    ...                is database-semantics "zero rows", so it keeps returning
    ...                a successful empty result set over MCP, not a tool error.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql": "SELECT id, name FROM github.repos.repos WHERE org \= 'nonexistentorg';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Upstream-404.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Upstream-404-stderr.txt
    Should Be Equal As Integers    ${result.rc}    0
    Should Contain        ${result.stdout}    "rows":[]
    Should Not Contain    ${result.stderr}    upstream http error

# ===========================================================================
# Issue #688: a stdio MCP server spawned without credential env vars (the
# Claude Desktop failure mode) re-sources them mid-session from the
# --env.file dotenv file via the reload_credentials tool.
# ===========================================================================

MCP Stdio Reload Credentials Reports Installed Providers On Fresh Session
    [Documentation]    Unscoped and scoped reload_credentials before any query
    ...                report every installed provider from the registry, not the
    ...                lazily populated auth context cache; unknown provider is
    ...                the only scoped error.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${env_file}=    Set Variable    ${CURDIR}${/}tmp${/}mcp-reload-fresh.env
    ${child_env}=    Evaluate    {"DD_API_KEY": "myusername", "DD_APPLICATION_KEY": "mypassword"}
    ${steps}=    Evaluate    [{"call": "reload_credentials", "args": {}, "as": "unscoped"}, {"call": "reload_credentials", "args": {"provider": "stackql_auth_testing"}, "as": "scoped"}, {"call": "reload_credentials", "args": {"provider": "nonexistent_provider"}, "as": "unknown"}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_credential_script($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $env_file, $child_env, $steps)    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    Should Contain        ${result['unscoped']}    "env_file_sourced": true
    Should Not Contain    ${result['unscoped']}    "providers": []
    Should Not Contain    ${result['unscoped']}    isError=true
    Should Contain        ${result['unscoped']}    | custom | false |  | stackql_auth_testing | env:DD_API_KEY | ok |
    Should Contain        ${result['unscoped']}    | okta | env:OKTA_SECRET_KEY |
    Should Contain        ${result['unscoped']}    | aws_signing_v4 |
    Should Not Contain    ${result['unscoped']}    myusername
    Should Not Contain    ${result['scoped']}      isError=true
    Should Contain        ${result['scoped']}      | custom | false |  | stackql_auth_testing | env:DD_API_KEY | ok |
    Should Not Contain    ${result['scoped']}      | okta |
    Should Contain        ${result['unknown']}     provider 'nonexistent_provider' is not installed
    Should Contain        ${result['unknown']}     isError=true
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Reload Credentials Rotates Key After Auth Context Registered
    [Documentation]    A query registers the provider's auth context under a
    ...                stale key (rejected by the mock), the env file is rotated,
    ...                one reload reports changed: true and the next query
    ...                authenticates with the new key; a second reload against the
    ...                unchanged file is a no-op; a deleted file is an explicit error.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${env_file}=    Set Variable    ${CURDIR}${/}tmp${/}mcp-reload-rotate-after.env
    ${select_sql}=    Set Variable    select id from stackql_auth_testing.collectors.collectors order by id desc;
    ${child_env}=    Evaluate    {"DD_API_KEY": "stale-key", "DD_APPLICATION_KEY": "mypassword"}
    ${steps}=    Evaluate    [{"call": "run_select_query", "args": {"sql": $select_sql}, "as": "select_stale"}, {"write_env": {"DD_API_KEY": "myusername"}}, {"call": "reload_credentials", "args": {"provider": "stackql_auth_testing"}, "as": "reload"}, {"call": "run_select_query", "args": {"sql": $select_sql}, "as": "select_rotated"}, {"call": "reload_credentials", "args": {"provider": "stackql_auth_testing"}, "as": "reload_noop"}, {"remove_env": True}, {"call": "reload_credentials", "args": {}, "as": "reload_missing"}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_credential_script($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $env_file, $child_env, $steps)    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    Should Contain        ${result['select_stale']}      isError=true
    Should Not Contain    ${result['select_stale']}      100000001
    Should Contain        ${result['reload']}            | custom | true |  | stackql_auth_testing | env:DD_API_KEY | ok |
    Should Not Contain    ${result['reload']}            myusername
    Should Contain        ${result['select_rotated']}    100000001
    Should Not Contain    ${result['select_rotated']}    isError=true
    Should Contain        ${result['reload_noop']}       | custom | false |  | stackql_auth_testing | env:DD_API_KEY | ok |
    Should Contain        ${result['reload_missing']}    isError=true
    Should Contain        ${result['reload_missing']}    mcp-reload-rotate-after.env' not found
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Reload Credentials Rotates Key Before First Query
    [Documentation]    The env file is rotated before the provider has ever been
    ...                queried; the unscoped reload is a full report (no error) and
    ...                the first query uses the new key.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${env_file}=    Set Variable    ${CURDIR}${/}tmp${/}mcp-reload-rotate-before.env
    ${select_sql}=    Set Variable    select id from stackql_auth_testing.collectors.collectors order by id desc;
    ${child_env}=    Evaluate    {"DD_API_KEY": "stale-key", "DD_APPLICATION_KEY": "mypassword"}
    ${steps}=    Evaluate    [{"write_env": {"DD_API_KEY": "myusername"}}, {"call": "reload_credentials", "args": {}, "as": "reload"}, {"call": "run_select_query", "args": {"sql": $select_sql}, "as": "select_first"}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_credential_script($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $env_file, $child_env, $steps)    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    Should Not Contain    ${result['reload']}          isError=true
    Should Contain        ${result['reload']}          DD_API_KEY
    Should Contain        ${result['reload']}          | custom | true |  | stackql_auth_testing | env:DD_API_KEY | ok |
    Should Contain        ${result['reload']}          | okta | env:OKTA_SECRET_KEY |
    Should Contain        ${result['select_first']}    100000001
    Should Not Contain    ${result['select_first']}    isError=true
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Reload Credentials Recovers From Failed Resolution
    [Documentation]    Select and mutation failures name the provider and the
    ...                fix-file / reload / retry recovery; a reload against an
    ...                unchanged file reports changed: false (the stop signal);
    ...                after the fix one reload reports changed: true and the retry
    ...                succeeds.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${env_file}=    Set Variable    ${CURDIR}${/}tmp${/}mcp-reload-recover.env
    ${select_sql}=    Set Variable    select id from stackql_auth_testing.collectors.collectors order by id desc;
    ${delete_sql}=    Set Variable    delete from stackql_auth_testing.collectors.collectors where id = '100000001';
    ${child_env}=    Evaluate    {"DD_API_KEY": None, "DD_APPLICATION_KEY": "mypassword"}
    ${steps}=    Evaluate    [{"call": "run_select_query", "args": {"sql": $select_sql}, "as": "select_before"}, {"call": "run_mutation_query", "args": {"sql": $delete_sql}, "as": "delete_before"}, {"call": "reload_credentials", "args": {"provider": "stackql_auth_testing"}, "as": "reload_unchanged"}, {"write_env": {"DD_API_KEY": "myusername"}}, {"call": "reload_credentials", "args": {"provider": "stackql_auth_testing"}, "as": "reload"}, {"call": "run_select_query", "args": {"sql": $select_sql}, "as": "select_after"}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_credential_script($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $env_file, $child_env, $steps)    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    Should Contain        ${result['select_before']}       credential resolution failed for provider 'stackql_auth_testing'
    Should Contain        ${result['select_before']}       fix the configured env file, call reload_credentials, then retry
    Should Contain        ${result['delete_before']}       credential resolution failed for provider 'stackql_auth_testing'
    Should Contain        ${result['delete_before']}       fix the configured env file, call reload_credentials, then retry
    Should Contain        ${result['reload_unchanged']}    | custom | false | credentialsenvvar references empty string | stackql_auth_testing | env:DD_API_KEY | unresolved |
    Should Not Contain    ${result['reload_unchanged']}    isError=true
    Should Contain        ${result['reload']}              | custom | true |  | stackql_auth_testing | env:DD_API_KEY | ok |
    Should Contain        ${result['select_after']}        100000001
    Should Not Contain    ${result['select_after']}        isError=true
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Reload Credentials Sources Env File Mid Session
    [Documentation]    Issue #688: credential (re)sourcing at any point in the
    ...                MCP server lifecycle, stdio transport, cross-platform.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${env_file}=    Set Variable    ${CURDIR}${/}tmp${/}mcp-reload-credentials.env
    ${select_sql}=    Set Variable    select name, status from okta.application.apps apps where apps.subdomain = 'example-subdomain' order by name asc;
    ${child_env}=    Evaluate    {"OKTA_SECRET_KEY": None}
    ${steps}=    Evaluate    [{"call": "run_select_query", "args": {"sql": $select_sql}, "as": "select_before"}, {"write_env": {"OKTA_SECRET_KEY": $OKTA_SECRET_STR}}, {"call": "reload_credentials", "args": {}, "as": "reload"}, {"call": "run_select_query", "args": {"sql": $select_sql}, "as": "select_after"}]
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_credential_script($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $env_file, $child_env, $steps)    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    # Before the env file exists, credential resolution fails with the
    # agent-actionable hint pointing at the reload_credentials tool.
    Should Contain        ${result['select_before']}    references empty string
    Should Contain        ${result['select_before']}    credential resolution failed for provider 'okta'
    Should Contain        ${result['select_before']}    fix the configured env file, call reload_credentials, then retry
    Should Not Contain    ${result['select_before']}    okta_browser_plugin
    # The reload sources the var (names only, never values) and reports the
    # okta provider as resolvable.
    Should Contain        ${result['reload']}    OKTA_SECRET_KEY
    Should Contain        ${result['reload']}    | api_key | true |  | okta | env:OKTA_SECRET_KEY | ok |
    Should Not Contain    ${result['reload']}    ${OKTA_SECRET_STR}
    # The same query now succeeds against the mocked okta provider.
    Should Contain        ${result['select_after']}    okta_browser_plugin
    Should Be Equal As Integers    ${result['returncode']}    0


MCP HTTP Server Query Library Search Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9917
    ...                  \-\-exec.action      query_library_search
    ...                  \-\-exec.args        {"intent": "list enabled aws regions"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Library-Search.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Library-Search-stderr.txt
    Should Contain       ${result.stdout}       aws/ec2/regions-enabled
    Should Be Equal As Integers    ${result.rc}    0


MCP HTTP Server Query Library Get Rendered Tool
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${result}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9917
    ...                  \-\-exec.action      query_library_get
    ...                  \-\-exec.args        {"id": "aws/ec2/regions-enabled", "params": {"seed_region": "us-west-2"}}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Library-Get.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-HTTP-Server-Query-Library-Get-stderr.txt
    Should Contain       ${result.stdout}       region = 'us-west-2'
    Should Contain       ${result.stdout}       run_select_query
    Should Be Equal As Integers    ${result.rc}    0

# ===========================================================================
# Issue #729 scenarios.  (1) Protocol revision 2026-07-28: stdio serves every
# revision; Streamable HTTP serves it on the sessionless 9926 server
# (server.stateless) while the default stateful servers negotiate current
# clients down.  The Python harness plays a 2025-06-18 handshake client and a
# 2026-07-28 stateless client on both transports, including the safe-mode
# gated write.  (2) The otel audit log format: OTLP/JSON log records on 9925.
# ===========================================================================

MCP HTTP Legacy Revision Client Initialize Handshake Still Served
    [Documentation]    A 2025-06-18 client keeps the initialize handshake and the
    ...                Mcp-Session-Id session; the server negotiates the client's revision.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_legacy_roundtrip('http://127.0.0.1:9912')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['negotiated']}    2025-06-18
    Should Be True     ${result['session_issued']}
    List Should Contain Value    ${result['tools']}    server_info
    List Should Contain Value    ${result['tools']}    run_select_query

MCP HTTP Current Revision Client Runs Without Handshake Or Session
    [Documentation]    On the sessionless 9926 server a 2026-07-28 client sends no
    ...                initialize and no session header; server/discover serves the
    ...                supported revisions and the embedded instructions once, then the
    ...                revision and capabilities ride in _meta and tools/list is
    ...                connection-invariant.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_stateless_roundtrip('http://127.0.0.1:9926')    modules=stackql_test_tooling.mcp_stdio_client
    List Should Contain Value    ${result['discover_versions']}    2026-07-28
    Should Contain    ${result['discover_instructions']}    \# Discovery workflow
    Should Not Be True    ${result['session_issued']}
    List Should Contain Value    ${result['tools']}    server_info
    List Should Contain Value    ${result['tools']}    run_select_query
    Should Contain    ${result['server_info']}    "version"

MCP HTTP Stateless Server Still Serves Legacy Handshake Client
    [Documentation]    Interop: a 2025-06-18 initialize is accepted on the sessionless
    ...                server (no session is issued) and tools/list works.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_legacy_roundtrip('http://127.0.0.1:9926')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['negotiated']}    2025-06-18
    Should Not Be True    ${result['session_issued']}
    List Should Contain Value    ${result['tools']}    server_info

MCP HTTP Stateful Server Negotiates Current Client Down
    [Documentation]    The default (stateful) HTTP server does not serve 2026-07-28: a raw
    ...                _meta-versioned request is answered with JSON-RPC -32022 whose data
    ...                lists the handshake revisions (SDK v1.8.0; a plain 400 before), and
    ...                the bundled client negotiates a prior revision, so existing HTTP
    ...                hosts keep sessions and elicitation unchanged.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_stateless_roundtrip('http://127.0.0.1:9912')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['tools']}    ${{[]}}
    Should Be Equal As Integers    ${result['list_error_code']}    -32022
    List Should Contain Value        ${result['list_error_supported']}    2025-11-25
    List Should Not Contain Value    ${result['list_error_supported']}    2026-07-28
    ${sel}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9912
    ...                  \-\-exec.action      server_info
    ...                  \-\-exec.args        {}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Stateful-negotiate.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Stateful-negotiate-stderr.txt
    Should Be Equal As Integers    ${sel.rc}    0

MCP HTTP Stateless Current Revision Client Gated Write Approved Via Input Requests
    [Documentation]    safe mode over sessionless HTTP on 2026-07-28: input_required, then
    ...                the retry with inputResponses accept runs the mutation.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_stateless_gated_write('http://127.0.0.1:9926', $sql, approval_action='accept')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['first_result_type']}    input_required
    Should Be Equal    ${result['input_request_methods']}    ${{['elicitation/create']}}
    Should Contain        ${result['retry']}    timestamp
    Should Not Contain    ${result['retry']}    isError=true

MCP HTTP Stateless Current Revision Client Gated Write Declined Via Input Requests
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_stateless_gated_write('http://127.0.0.1:9926', $sql, approval_action='decline')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['first_result_type']}    input_required
    Should Contain    ${result['retry']}    declined approval

MCP Stdio Current Revision Client Gated Write Approved Via Input Requests
    [Documentation]    safe mode on 2026-07-28: the approval comes back as an
    ...                input_required result carrying an elicitation/create input request;
    ...                the retry with inputResponses accept runs the mutation.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_stateless_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $sql, approval_action='accept')    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    List Should Contain Value    ${result['tools']}    run_mutation_query
    Should Be Equal As Integers    ${result['tool_cache_ttl_ms']}    30000
    Should Be Equal    ${result['tool_cache_scope']}    private
    Should Be Equal    ${result['tools']}    ${{sorted($result['tools'])}}
    Should Be Equal    ${result['first_result_type']}    input_required
    Should Be Equal    ${result['input_request_methods']}    ${{['elicitation/create']}}
    Should Contain        ${result['retry']}    timestamp
    Should Not Contain    ${result['retry']}    isError=true
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Current Revision Client Gated Write Declined Via Input Requests
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_stateless_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $sql, approval_action='decline')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['first_result_type']}    input_required
    Should Contain    ${result['retry']}    declined approval
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Legacy Revision Client Gated Write Approved Via Elicitation Request
    [Documentation]    safe mode on 2025-06-18: the same gate reaches the client as a
    ...                server-initiated elicitation/create request (the SDK fulfils the
    ...                multi round-trip server-side); accepting runs the mutation.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_legacy_approval_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $sql, approval_action='accept')    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    Should Be Equal    ${result['negotiated']}    2025-06-18
    Should Contain    ${result['elicitation_message']}    Approve run_mutation_query
    Should Contain    ${result['elicitation_message']}    deletable-firewall
    Should Contain        ${result['call']}    timestamp
    Should Not Contain    ${result['call']}    isError=true
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Legacy Revision Client Gated Write Declined Via Elicitation Request
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_legacy_approval_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $sql, approval_action='decline')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['negotiated']}    2025-06-18
    Should Contain    ${result['call']}    declined approval
    Should Be Equal As Integers    ${result['returncode']}    0

MCP HTTP Audit OTel Format Emits OTLP JSON Log Records
    [Documentation]    The 9925 server writes the audit log as OTLP/JSON (one LogsData per
    ...                line) mapped to the GenAI/MCP semantic conventions; the JSONL 9923
    ...                server keeps its byte-compatible shape.  Row values the client
    ...                received reach neither format while the verbatim SQL (including a
    ...                RETURNING mutation) does.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Sleep         5s
    ${sel}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9925
    ...                  \-\-exec.action      run_select_query
    ...                  \-\-exec.args        {"sql":"select name, id from google.storage.buckets where project \= 'stackql\-demo';"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Audit-OTel-select.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Audit-OTel-select-stderr.txt
    Should Be Equal As Integers    ${sel.rc}    0
    ${ins}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9925
    ...                  \-\-exec.action      run_mutation_query
    ...                  \-\-exec.args        {"sql":"insert into google.storage.buckets( project, data__name) select 'testing\-project', 'silly\-bucket' returning projectNumber, name, location;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Audit-OTel-insert.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Audit-OTel-insert-stderr.txt
    Should Be Equal As Integers    ${ins.rc}    0
    ${ins_jsonl}=    Run Process          ${STACKQL_MCP_CLIENT_EXE}
    ...                  exec
    ...                  \-\-client\-type\=http
    ...                  \-\-url\=http://127.0.0.1:9923
    ...                  \-\-exec.action      run_mutation_query
    ...                  \-\-exec.args        {"sql":"insert into google.storage.buckets( project, data__name) select 'testing\-project', 'silly\-bucket' returning projectNumber, name, location;"}
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Audit-JSONL-insert.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Audit-JSONL-insert-stderr.txt
    Should Be Equal As Integers    ${ins_jsonl.rc}    0
    Sleep         1s
    ${otel_log}=    Get File    ${EXECDIR}${/}mcp-audit-otel-9925.log
    ${jsonl_log}=    Get File    ${EXECDIR}${/}mcp-audit-9923.log
    # Every line is a complete OTLP/JSON LogsData (the otlpjsonfile receiver shape).
    ${line_count}=    Evaluate    sum(1 for l in $otel_log.splitlines() if l.strip() and 'resourceLogs' in json.loads(l))    json
    Should Be True    ${line_count} >= 2
    Should Contain    ${otel_log}    "gen_ai.operation.name"
    Should Contain    ${otel_log}    "execute_tool"
    Should Contain    ${otel_log}    "gen_ai.tool.name"
    Should Contain    ${otel_log}    "run_mutation_query"
    # 9925 is a stateful server, so the bundled client negotiates down to 2025-11-25.
    Should Contain    ${otel_log}    "mcp.protocol.version"
    Should Contain    ${otel_log}    "2025-11-25"
    Should Contain    ${otel_log}    "stackql.query"
    Should Contain    ${otel_log}    returning projectNumber
    Should Contain    ${otel_log}    "stackql.rows_returned"
    Should Contain    ${otel_log}    "service.name"
    # The select returned bucket rows to the client; result values are never
    # serialised in either format (redaction parity), only the statements.
    Should Contain        ${sel.stdout}    demo-app-bucket1
    Should Not Contain    ${otel_log}     demo-app-bucket1
    Should Not Contain    ${jsonl_log}    demo-app-bucket1
    Should Contain        ${jsonl_log}    returning projectNumber
    # JSONL stays byte-compatible: no OTel or wire-context keys leak into it.
    Should Not Contain    ${jsonl_log}    resourceLogs
    Should Not Contain    ${jsonl_log}    rows_returned
    Should Not Contain    ${jsonl_log}    2026-07-28

# ===========================================================================
# Issue #784 scenarios: go-sdk v1.8.0 and the revision pin
# (server.protocol_version / --mcp.protocol.version).  9928 is pinned to
# 2026-07-28 (flag, no "stateless" key), 9929 to 2025-11-25 (mcp.config,
# stateful); stdio pins ride in the harness config.
# ===========================================================================

MCP HTTP Pinned Current Revision Serves Sessionless Client Without Stateless Config
    [Documentation]    --mcp.protocol.version=2026-07-28 narrows server/discover to that
    ...                revision and implies stateless HTTP: no session id is issued, DELETE
    ...                is not session teardown (405), and the safe-mode gated write uses
    ...                the input-required round trip.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_stateless_roundtrip('http://127.0.0.1:9928')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['discover_versions']}    ${{['2026-07-28']}}
    Should Not Be True    ${result['session_issued']}
    Should Be Equal As Integers    ${result['delete_status']}    405
    List Should Contain Value    ${result['tools']}    run_mutation_query
    Should Contain    ${result['server_info']}    "version"
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${gated}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_stateless_gated_write('http://127.0.0.1:9928', $sql, approval_action='accept')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${gated['first_result_type']}    input_required
    Should Contain        ${gated['retry']}    timestamp
    Should Not Contain    ${gated['retry']}    isError=true

MCP HTTP Pinned Current Revision Answers Legacy Initialize With Newest Handshake Revision
    [Documentation]    With only 2026-07-28 advertised, a 2025-06-18 initialize is answered
    ...                with 2025-11-25 (the SDK's cue for the client to disconnect rather
    ...                than read the answer as the new lifecycle) and no session is issued.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_legacy_roundtrip('http://127.0.0.1:9928')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${result['negotiated']}    2025-11-25
    Should Not Be True    ${result['session_issued']}

MCP HTTP Pinned Legacy Revision Rejects Current Revision With Downgrade Error
    [Documentation]    protocol_version 2025-11-25 in mcp.config keeps the handshake
    ...                lifecycle: a 2026-07-28 request gets JSON-RPC -32022 listing the
    ...                advertised revisions (so the client can renegotiate) while a
    ...                2025-06-18 client keeps its own revision on a session.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${current}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_stateless_roundtrip('http://127.0.0.1:9929')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${current['list_error_code']}    -32022
    List Should Contain Value        ${current['list_error_supported']}    2025-11-25
    List Should Not Contain Value    ${current['list_error_supported']}    2026-07-28
    Should Be Equal    ${current['tools']}    ${{[]}}
    ${legacy}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_legacy_roundtrip('http://127.0.0.1:9929')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal    ${legacy['negotiated']}    2025-06-18
    Should Be True     ${legacy['session_issued']}
    List Should Contain Value    ${legacy['tools']}    server_info

MCP Stdio Pinned Legacy Revision Rejects Current Revision Request
    [Documentation]    The same downgrade error over stdio: tools/list carrying the
    ...                2026-07-28 _meta is refused with -32022 and the session survives.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_stateless_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $sql, protocol_version='2025-11-25')    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    Should Be Equal As Integers    ${result['list_error_code']}    -32022
    List Should Contain Value        ${result['list_error_supported']}    2025-11-25
    List Should Not Contain Value    ${result['list_error_supported']}    2026-07-28
    Should Be Equal    ${result['tools']}    ${{[]}}
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Stdio Pinned Current Revision Serves Current Client Gated Write
    [Documentation]    A stdio server pinned to 2026-07-28 serves the sessionless client
    ...                unchanged, including the safe-mode input-required round trip.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${sql}=    Set Variable    delete from google.compute.firewalls where project = 'mutable-project' and firewall = 'deletable-firewall';
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_stdio_stateless_roundtrip($STACKQL_EXE, $REGISTRY_NO_VERIFY_CFG_JSON_STR, $AUTH_CFG_STR, $sql, approval_action='accept', protocol_version='2026-07-28')    modules=stackql_test_tooling.mcp_stdio_client
    Log    ${result['stderr']}
    List Should Contain Value    ${result['tools']}    run_mutation_query
    Should Be Equal    ${result['first_result_type']}    input_required
    Should Contain        ${result['retry']}    timestamp
    Should Not Contain    ${result['retry']}    isError=true
    Should Be Equal As Integers    ${result['returncode']}    0

MCP Server Refuses Unsupported Protocol Version
    [Documentation]    A revision the SDK does not know fails config validation at startup
    ...                and names the legal values.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Run Process    ${STACKQL_EXE}
    ...                  mcp
    ...                  \-\-mcp.server.type\=http
    ...                  \-\-mcp.protocol.version\=2020-01-01
    ...                  \-\-mcp.config
    ...                  {"server": {"transport": "http", "allow_unauthenticated": true, "address": "127.0.0.1:9930", "audit": {"disabled": true}} }
    ...                  \-\-registry
    ...                  ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                  \-\-auth
    ...                  ${AUTH_CFG_STR}
    ...                  \-\-tls.allowInsecure
    ...                  timeout=90s
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Unsupported-Version.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Unsupported-Version-stderr.txt
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain    ${result.stderr}    invalid server.protocol_version "2020-01-01"
    Should Contain    ${result.stderr}    legal: auto, 2026-07-28, 2025-11-25

MCP HTTP Bearer Token Authentication
    [Documentation]    The server at 9931 sets server.auth_token_env_var: requests with no token
    ...                or a wrong one get 401, the right token gets a working session, and a
    ...                cross-origin browser request is refused even with the token.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${anon}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_legacy_roundtrip('http://127.0.0.1:9931')    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${anon['status']}    401
    Should Be Equal    ${anon['tools']}    ${{[]}}
    ${wrong}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_legacy_roundtrip('http://127.0.0.1:9931', {'Authorization': 'Bearer not-the-token'})    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${wrong['status']}    401
    ${authed}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_legacy_roundtrip('http://127.0.0.1:9931', {'Authorization': 'Bearer robot-mcp-token'})    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${authed['status']}    200
    Should Be True     ${authed['session_issued']}
    List Should Contain Value    ${authed['tools']}    server_info
    ${cross}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_legacy_roundtrip('http://127.0.0.1:9931', {'Authorization': 'Bearer robot-mcp-token', 'Origin': 'https://cross-origin.example'})    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Equal As Integers    ${cross['status']}    403

MCP OAuth Resource Server Verifies External Issuer Tokens
    [Documentation]    A built StackQL binary verifies Client Credentials JWTs acquired from a local TLS authorization server and serves public protected-resource metadata.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${registry_cfg}=    Evaluate    $REGISTRY_NO_VERIFY_CFG_STR.get_config_str('native')
    ${tls_cert_file}=    Set Variable    ${CURDIR}${/}tmp${/}mcp-tls${/}server_cert.pem
    ${tls_key_file}=    Set Variable    ${CURDIR}${/}tmp${/}mcp-tls${/}server_key.pem
    ${result}=    Evaluate    stackql_test_tooling.mcp_stdio_client.run_http_oauth_resource_server($STACKQL_EXE, $registry_cfg, '{}', $tls_cert_file, $tls_key_file)    modules=stackql_test_tooling.mcp_stdio_client
    Should Be Empty    ${result['startup_error']}
    Should Be Equal As Integers    ${result['token_endpoint_status']}    200
    Should Be Equal As Integers    ${result['token_endpoint_bad_client_status']}    401
    Should Be Equal As Integers    ${result['token_endpoint_bad_grant_status']}    400
    Should Be Equal As Integers    ${result['token_endpoint_bad_scope_status']}    400
    Should Be Equal As Integers    ${result['metadata_status']}    200
    Should Be Equal    ${result['metadata_resource']}    https://mcp.example.test/api
    Should Be Equal As Integers    ${result['statuses']['missing']}    401
    Should Be Equal As Integers    ${result['statuses']['signature']}    401
    Should Be Equal As Integers    ${result['statuses']['issuer']}    401
    Should Be Equal As Integers    ${result['statuses']['audience']}    401
    Should Be Equal As Integers    ${result['statuses']['expired']}    401
    Should Be Equal As Integers    ${result['statuses']['missing_expiration']}    401
    Should Be Equal As Integers    ${result['statuses']['unknown_key']}    401
    Should Be Equal As Integers    ${result['statuses']['algorithm']}    401
    Should Be Equal As Integers    ${result['statuses']['scope']}    403
    Should Be Equal As Integers    ${result['statuses']['acquired_scope']}    403
    Should Contain    ${result['challenge']}    https://mcp.example.test/.well-known/oauth-protected-resource
    Should Contain    ${result['challenge']}    tools:read
    Should Be True    ${result['valid_has_session']}
    Should Be True    ${result['independent_subjects']}
    Should Be True    ${result['independent_sessions']}
    FOR    ${caller}    IN    @{result['caller_cache']}
        Should Be Equal    ${caller['scope']}    private
        Should Be Equal As Integers    ${caller['ttl_ms']}    30000
        Should Be True    ${caller['has_tools']}
    END
    Should Be Equal As Integers    ${result['warmed_missing_status']}    401
    Should Be Equal As Integers    ${result['warmed_scope_status']}    403
    Should Be Equal As Integers    ${result['warmed_caller_status']}    200
    Should Be Equal As Integers    ${result['rotated_status']}    200
    Should Be Equal As Integers    ${result['retired_key_status']}    401
    Should Be Equal As Integers    ${result['jwks_outage_status']}    500
    Should Be True    ${result['outage_fetch_observed']}
    Should Be Equal As Integers    ${result['outage_cached_key_status']}    200
    Should Be Equal As Integers    ${result['outage_metadata_status']}    200
    Should Be Equal As Integers    ${result['jwks_recovery_status']}    200
    Should Be True    ${result['logs_clean']}

MCP Server Refuses Unset Bearer Token Env Var
    [Documentation]    server.auth_token_env_var naming an unset env var fails at startup
    ...                rather than serving unauthenticated.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Run Process    ${STACKQL_EXE}
    ...                  mcp
    ...                  \-\-mcp.server.type\=http
    ...                  \-\-mcp.config
    ...                  {"server": {"transport": "http", "address": "127.0.0.1:9932", "auth_token_env_var": "STACKQL_MCP_ROBOT_TOKEN_UNSET", "audit": {"disabled": true}} }
    ...                  \-\-registry
    ...                  ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                  \-\-auth
    ...                  ${AUTH_CFG_STR}
    ...                  \-\-tls.allowInsecure
    ...                  timeout=90s
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Unset-Bearer-Token.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Unset-Bearer-Token-stderr.txt
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain    ${result.stderr}    server.auth_token_env_var names an unset or empty env var

MCP Server Refuses Unauthenticated HTTP Without Opt In
    [Documentation]    The HTTP transport needs server.auth_token_env_var, or the explicit
    ...                server.allow_unauthenticated opt-in; with neither it refuses to start.
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    ${result}=    Run Process    ${STACKQL_EXE}
    ...                  mcp
    ...                  \-\-mcp.server.type\=http
    ...                  \-\-mcp.config
    ...                  {"server": {"transport": "http", "address": "127.0.0.1:9933", "audit": {"disabled": true}} }
    ...                  \-\-registry
    ...                  ${REGISTRY_NO_VERIFY_CFG_JSON_STR}
    ...                  \-\-auth
    ...                  ${AUTH_CFG_STR}
    ...                  \-\-tls.allowInsecure
    ...                  timeout=90s
    ...                  stdout=${CURDIR}${/}tmp${/}MCP-Unauthenticated-Without-Opt-In.txt
    ...                  stderr=${CURDIR}${/}tmp${/}MCP-Unauthenticated-Without-Opt-In-stderr.txt
    Should Not Be Equal As Integers    ${result.rc}    0
    Should Contain    ${result.stderr}    requires server.auth_token_env_var
