
# Native AWS IAM Identity Center SSO in Omni

## Goal

Let a StackQL user select an AWS IAM Identity Center profile, approve a browser sign-in, and query AWS with the assigned role. Implement the SSO path in Omni using Go's HTTP and JSON libraries and the existing SigV4 signer. The acceptance environment should run without an AWS CLI executable or a new AWS SDK dependency.

## Omni implementation

1. **Resolve the profile.** Extend the AWS shared-config loader to resolve a named profile's `sso_session`, `sso_account_id`, and `sso_role_name`, and read `sso_start_url` and `sso_region` from its referenced `[sso-session ...]` section. Respect the existing profile selection and `AWS_CONFIG_FILE` behavior. Keep current explicit key, environment credential, static profile, and `credential_process` behavior compatible. Treat legacy inline SSO profiles as out of scope for the first implementation and return an actionable error for them.
2. **Start an explicit login.** Implement the device authorization flow using `RegisterClient`, `StartDeviceAuthorization`, and `CreateToken`. Return the verification URL and user code to the caller. Poll at the server-provided interval, handle `authorization_pending` and `slow_down`, and stop on denial, expiry, or caller cancellation. Resolve the regional endpoints from the SSO region and support test endpoint injection.
3. **Resolve role credentials.** Call `GetRoleCredentials` with the access token and the configured account and role. Pass the returned access key, secret key, and session token to the existing SigV4 signer. Keep the Identity Center region independent of the AWS service region used by the query.
4. **Manage expiry.** Track the OIDC client registration, SSO tokens, and role credentials with their separate expirations. Refresh role credentials before expiry using the current SSO token, and refresh that token when needed and supported. Serialize concurrent refreshes for the same credential scope. Scope cached role credentials by login session, account, and role. Use session-scoped storage for the first implementation. Return a sign-in-required error when the session cannot be refreshed. Keep credentials and tokens out of errors and logs.

StackQL should expose the explicit device flow through its interactive auth entry point, display the verification URL and code, and use the resulting session for later queries. A query that needs sign-in should return an actionable error without initiating a device flow. Omni owns AWS protocol behavior and StackQL owns terminal interaction.

## Mocked StackQL Robot coverage

Use local mock endpoints for Identity Center OIDC, the Identity Center portal, and an AWS API such as EC2. Supply a temporary AWS config, clear competing AWS credential variables, and run with the AWS CLI unavailable. Drive StackQL through its normal login and query entry points. Record calls at the mocks and verify the SigV4 signature with fixture credentials, including the expected session token.

| Scenario | Mock setup and expected result |
| --- | --- |
| Native device login authorizes a query | Return a verification URL and code, then `authorization_pending` followed by a token. Check the login output, account and role sent to the portal, bearer token on the portal request, and signed EC2 request. Use distinct SSO and EC2 regions. |
| A query before login requires sign-in | Load a valid SSO profile with no session. Assert an actionable error and zero OIDC, portal, and EC2 calls. |
| Repeated queries reuse valid credentials | Run two statements after one login. Assert one device login and one role credential exchange. |
| Expiring role credentials are renewed | Return role credentials with a controlled expiry. Assert the next query is signed with the renewed fixture credentials and that the valid SSO token was reused. |
| An expired SSO token refreshes | Supply a refresh token, expire the access token, and require a new role credential exchange. Assert the refresh grant is used, the portal receives the new token, and no new device login occurs. |
| Rejected or expired device authorization stops login | Return a terminal device-flow error. Assert login fails and the portal and EC2 mocks receive no calls. |
| Expired session with a rejected refresh requires sign-in | Reject the refresh grant after successful login. Assert the query reports that sign-in is required and sends no EC2 request. |
| Portal denies access to the configured role | Issue an SSO token, then return a portal access error. Assert the query fails before reaching EC2. |
| Changing profiles uses the selected account and role | Configure two profiles with different account or role values. Assert each exchange uses the selected values and each query uses its own role credentials. |

Use Omni unit tests with a controllable clock for polling intervals, `slow_down`, cancellation, expiry boundaries, and concurrent refresh. Cover malformed profiles and credential-source precedence there as well. For Robot expiry scenarios, use deterministic fixture expirations or a controllable clock. Keep SQL inline in each Robot scenario.

## AWS references

- [RegisterClient](https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_RegisterClient.html)
- [StartDeviceAuthorization](https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_StartDeviceAuthorization.html)
- [CreateToken](https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_CreateToken.html)
- [GetRoleCredentials](https://docs.aws.amazon.com/singlesignon/latest/PortalAPIReference/API_GetRoleCredentials.html)
