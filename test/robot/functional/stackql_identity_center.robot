*** Settings ***
Documentation     Native AWS Identity Center login and SigV4 against local AWS mocks.
Library           IdentityCenterLibrary.py
Test Setup        Prepare Identity Center    ${STACKQL_EXE}    ${EXECUTION_PLATFORM}
Test Teardown     Stop Identity Center

*** Variables ***
${STACKQL_EXE}          ${EXECDIR}/build/stackql
${EXECUTION_PLATFORM}    native

*** Test Cases ***
Native Device Login Authorizes A Query
    Identity Center Mode    pending
    ${output}=    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Should Contain    ${output}    https://example.awsapps.com/verify
    Should Contain    ${output}    TEST-CODE
    Identity Center Calls    register    authorize    poll    poll    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY1

Query Before Login Requires Sign In
    Identity Center SQL    SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';    error=sign-in required
    Identity Center Calls

Repeated Queries Reuse Valid Role Credentials
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2'; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Identity Center Calls    register    authorize    poll    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY1    ec2:FIXTURE_KEY1

Expiring Role Credentials Renew With The Same Access Token
    Identity Center Mode    role expiry
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2'; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Identity Center Calls    register    authorize    poll    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY1    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY2

Expired Access Token Refreshes Before The Next Role Exchange
    Identity Center Mode    refresh
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2'; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Identity Center Calls    register    authorize    poll    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY1    refresh    portal:123456789012:Viewer:FIXTURE_REFRESHED_ACCESS    ec2:FIXTURE_KEY2

Rejected Device Authorization Stops Login
    Identity Center Mode    access_denied
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE;    error=access denied
    Identity Center Calls    register    authorize    poll

Expired Device Authorization Stops Login
    Identity Center Mode    expired_token
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE;    error=device authorization expired
    Identity Center Calls    register    authorize    poll

Rejected Refresh Requires Sign In
    Identity Center Mode    rejected refresh
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2'; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';    error=sign-in required
    Identity Center Calls    register    authorize    poll    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY1    refresh

Portal Role Denial Prevents The EC2 Request
    Identity Center Mode    portal denial
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';    error=credentials for the configured account and role
    Identity Center Portal Denied

Different Profiles In The Same Session Use Their Own Role Credentials
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2'; SET "$.auth.awsfixture.aws_profile" = 'operator'; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2'; SET "$.auth.awsfixture.aws_profile" = 'viewer'; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Identity Center Calls    register    authorize    poll    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY1    portal:210987654321:Operator:FIXTURE_ACCESS    ec2:FIXTURE_KEY2    ec2:FIXTURE_KEY1

Fresh Process Reuses And Can Revoke A Saved Login
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE;    query=${False}
    Identity Center Cache Is Private
    Identity Center SQL    SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Identity Center SQL    AUTH REVOKE awsfixture;    query=${False}
    Identity Center SQL    SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';    error=sign-in required
    Identity Center Calls    register    authorize    poll    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY1

Fresh Processes Refresh And Reuse The Updated Login
    Identity Center Mode    refresh
    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Identity Center SQL    SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Identity Center SQL    SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Identity Center Calls    register    authorize    poll    portal:123456789012:Viewer:FIXTURE_ACCESS    ec2:FIXTURE_KEY1    refresh    portal:123456789012:Viewer:FIXTURE_REFRESHED_ACCESS    ec2:FIXTURE_KEY2    portal:123456789012:Viewer:FIXTURE_REFRESHED_ACCESS    ec2:FIXTURE_KEY3

Opt In Opens The Browser And Prints The Verification Prompt
    Enable Mock Default Browser
    ${output}=    Identity Center SQL    AUTH LOGIN awsfixture INTERACTIVE; SELECT id FROM awsfixture.ec2.instances WHERE region = 'ap-southeast-2';
    Should Contain    ${output}    https://example.awsapps.com/verify
    Should Contain    ${output}    TEST-CODE
    Default Browser Received Verification Url
