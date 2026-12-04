*** Settings ***
Documentation     StackQL exec retains decoded rows when a later row fails output decoding.
Resource          ${CURDIR}/stackql.resource
Test Teardown     Stackql Per Test Teardown
Test Template     Exec Retains Row Before Decode Failure

*** Test Cases ***                            OUTPUT FORMAT
Table Retains Rows Before A Decode Failure    table
CSV Retains Rows Before A Decode Failure      csv
Text Retains Rows Before A Decode Failure     text
Pretty Text Retains Rows Before A Decode Failure    pptext

*** Keywords ***
Exec Retains Row Before Decode Failure
    [Arguments]    ${format}
    # SQLite's numeric affinity permits the invalid text value to reach the output writer.
    ${sql}=    Catenate
    ...    CREATE TABLE output_decode_fixture (label TEXT, amount NUMERIC);
    ...    INSERT INTO output_decode_fixture VALUES ('first-row', 17), ('second-row', 'invalid');
    ...    SELECT label, amount FROM output_decode_fixture ORDER BY label;
    ${result}=    Run Stackql Exec Command No Errors
    ...    ${STACKQL_EXE}
    ...    ${OKTA_SECRET_STR}
    ...    ${GITHUB_SECRET_STR}
    ...    ${K8S_SECRET_STR}
    ...    ${REGISTRY_NO_VERIFY_CFG_STR}
    ...    ${EMPTY}
    ...    {}
    ...    ${sql}
    ...    stackql_output=${format}
    ...    timeout=30s    on_timeout=terminate
    IF    $format == 'table'
        Should Match Regexp    ${result.stdout}    (?m)^\\| +label +\\| +amount +\\|$
        Should Match Regexp    ${result.stdout}    (?m)^\\| +first-row +\\| +17 +\\|$
        Should Not Contain    ${result.stdout}    second-row
    ELSE
        Should Be Equal    ${result.stdout}    label,amount\nfirst-row,17
    END
    Should Contain    ${result.stderr}    cannot convert
    Should Contain    ${result.stderr}    to Numeric
