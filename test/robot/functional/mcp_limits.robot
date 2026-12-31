*** Settings ***
Documentation     Issue 828: real native binary, isolated registry/staging files and ephemeral loopback provider/MCP ports.
...               Run only this suite with STACKQL_EXE pointing to a freshly built binary.
Library           MCPLimitsLibrary.py
Suite Setup       Prepare Native MCP Limits
Suite Teardown    Stop MCP Limits

*** Variables ***
${STACKQL_EXE}     ${EXECDIR}${/}build${/}stackql

*** Keywords ***
Prepare Native MCP Limits
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Prepare MCP Limits    ${STACKQL_EXE}

*** Test Cases ***
MCP Stdio Configured Concurrency Bounds Slow Provider Calls
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Configured Concurrency Bounds Provider Requests    stdio

MCP HTTP Configured Concurrency Bounds Slow Provider Calls
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Configured Concurrency Bounds Provider Requests    http

MCP Stdio Deadline Cancels Provider Call And Session Survives
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Configured Deadline Cancels Provider And Session Survives    stdio

MCP HTTP Deadline Cancels Provider Call And Session Survives
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Configured Deadline Cancels Provider And Session Survives    http

MCP Stdio Deadline Between Pages Is An Error Not A Partial Result
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Deadline Mid Read Is Not A Partial Result    stdio

MCP HTTP Deadline Between Pages Is An Error Not A Partial Result
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Deadline Mid Read Is Not A Partial Result    http

MCP Stdio Row Limit Truncates Query And Hierarchy Results
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Row Limit Truncates Query And Hierarchy Results    stdio

MCP HTTP Row Limit Truncates Query And Hierarchy Results
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Row Limit Truncates Query And Hierarchy Results    http

MCP Stdio Request Panic Is Contained To The Request
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Request Panic Is Contained    stdio

MCP HTTP Request Panic Is Contained To The Request
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Request Panic Is Contained    http

PostgreSQL Wire Request Panic Discards Only That Session
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Pgwire Request Panic Discards Only That Session

PostgreSQL Wire Connection Cap Rejects Excess Connections
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Pgwire Connection Cap Is Enforced

PostgreSQL Wire Statement Timeout Cancels Only The Statement
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Pgwire Statement Timeout Cancels Only The Statement

PostgreSQL Wire Debug Notices Are Not Replayed
    Pass Execution If    "%{IS_SKIP_MCP_TEST=false}" == "true"    Some platforms do not have the MCP client available
    Pgwire Debug Notices Are Not Replayed
