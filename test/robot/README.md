
## Distributed testing

It is convenient for development- and release-critical robot tests to reside in this repository, because it accelerates the 
delivery cycle.  Other repositories, including dependencies, can re-use much of this functionality:

- [`omnisdk`](https://github.com/stackql-labs/omnisdk).
- [`stackql-provider-registry`](https://github.com/stackql/stackql-provider-registry).

These may consume entire testing modules, or more nuanced [tag-based](https://robotframework.org/robotframework/latest/RobotFrameworkUserGuide.html#tagging-test-cases) approaches, with [include](https://robotframework.org/robotframework/latest/RobotFrameworkUserGuide.html#by-tag-names) and [skip](https://robotframework.org/robotframework/latest/RobotFrameworkUserGuide.html#skip) capabilities.


## Running locally

### Install the test tooling

From the repository root, create a Python 3.12 virtual environment and install the test package.

```sh
python3.12 -m venv .venv
source .venv/bin/activate
python -m pip install ./test
```

On Windows, create the environment with `py -3.12 -m venv .venv` and activate it in PowerShell with `.venv\Scripts\Activate.ps1`.

The package installs the Robot libraries, Flask mocks and their response fixtures, and the Python dependencies. Reinstall with `python -m pip install ./test` after editing the tooling, or use `python -m pip install -e ./test` while developing it. CI builds and tests a wheel and installs the tooling in the Python environment used by each test job.

Run the Python tooling unit tests with `python -m unittest discover -s test/python`.

### Running mocked provider tests

From the repository root:

```sh
robot -d test/robot/reports test/robot/functional
```

### Running actual integration tests

From the repository root:

```sh
robot -d test/robot/integration \
  -v OKTA_CREDENTIALS:"$(cat /path/to/okta/credentials)" \
  -v GCP_CREDENTIALS:"$(cat /path/to/gcp/credentials)" \
  -v AWS_CREDENTIALS:"$(cat /path/to/aws/credentials)" \
  -v AZURE_CREDENTIALS:"$(cat /path/to/azure/credentials)" \
  test/robot/integration
```

For example:

```sh
robot -d test/robot/integration \
  -v OKTA_CREDENTIALS:"$(cat /path/to/okta/credentials)" \
  -v GCP_CREDENTIALS:"$(cat ${HOME}/stack/stackql-devel/cicd/keys/integration/stackql-dev-01-07d91f4abacf.json)" \
  -v AWS_CREDENTIALS:"$(cat ${HOME}/stack/stackql-devel/cicd/keys/integration/aws-auth-val.txt)" \
  -v AZURE_CREDENTIALS:"$(cat /path/to/azure/credentials)" \
  test/robot/integration
```

For the vanilla traffic lights, eg (after sourcing requisite env vars):

```bash
# source cicd/vol/vendor-secrets/secrets.sh

robot --outputdir test/robot/reports-integration-traffic-lights test/robot/integration-traffic-lights
```

In particular, for the foreign auth integration tests, some tests may be unstable in some cloud and CI environments, so you may want to check locally, eg (after sourcing requisite env vars):

```bash
# source cicd/vol/vendor-secrets/foreign_to_stackql_user.sh

robot --outputdir test/robot/reports-foreign-integration-traffic-lights test/robot/foreign-integration-traffic-lights
```


### Known Queries to add to functional tests

```sql

EXEC github.apps.apps.create_from_manifest ... -- tests allOf in response

SELECT name, ssh_url from github.repos.repos where org = 'stackql' ; -- tests straight to array response

exec /*+ SHOWRESULTS */ github.users.users.get_by_username @username='general-kroll-4-life'; -- was previously busted


```

### Unknown Queries to add to functional tests

- oneOf in response body.
- anyOf in response body.
- allOf in request body.
- oneOf in request body.
- anyOf in request body.


### Other aspects to add to functional tests

- Complete migration of python test script.
- Verify all tables created as expected on document read.
- Verification of GC columns post query.
- Verification of GC.

## Detail

### Example query executed by the functional tests

```bash
/Users/admin/stackql/stackql-devel/build/stackql exec "--registry={\"url\": \"file://${HOME}/stackql/stackql-devel/test/registry\", \"localDocRoot\": \"${HOME}/stackql/stackql-devel/test/registry\", \"useEmbedded\": false, \"verifyConfig\": {\"nopVerify\": true}}" "--auth={\"google\": {\"credentialsfilepath\": \"${HOME}/stackql/stackql-devel/test/assets/credentials/dummy/google/functional-test-dummy-sa-key.json\", \"type\": \"service_account\"}, \"okta\": {\"credentialsenvvar\": \"OKTA_SECRET_KEY\", \"type\": \"api_key\"}}" --tls.allowInsecure=true "select ipCidrRange, sum(5) cc  from  google.container.\`projects.aggregated.usableSubnetworks\` where projectsId = 'testing-project' group by \"ipCidrRange\" having sum(5) >= 5 order by ipCidrRange desc;"


/Users/admin/stackql/stackql-devel/build/stackql exec "--registry={\"url\": \"file://${HOME}/stackql/stackql-devel/test/empty\", \"localDocRoot\": \"${HOME}/stackql/stackql-devel/test/empty\", \"useEmbedded\": false, \"verifyConfig\": {\"nopVerify\": true}}" "--auth={\"google\": {\"credentialsfilepath\": \"${HOME}/stackql/stackql-devel/test/assets/credentials/dummy/google/functional-test-dummy-sa-key.json\", \"type\": \"service_account\"}, \"okta\": {\"credentialsenvvar\": \"OKTA_SECRET_KEY\", \"type\": \"api_key\"}}" --tls.allowInsecure=true "show providers;"
```

## Windows issues

This somehow works:

```ps1
$v1="SELECT i.zone, i.name, i.machineType, i.deletionProtection, '[{""""""subnetwork"""""":""""""' || JSON_EXTRACT(i.networkInterfaces, '$[0].subnetwork') || '""""""}]', '[{""""""boot"""""": true, """"""initializeParams"""""": { """"""diskSizeGb"""""": """"""' || JSON_EXTRACT(i.disks, '$[0].diskSizeGb') || '"""""", """"""sourceImage"""""": """"""' || d.sourceImage || '""""""}}]', i.labels FROM google.compute.instances i INNER JOIN google.compute.disks d ON i.name = d.name WHERE i.project = 'testing-project' AND i.zone = 'australia-southeast1-a' AND d.project = 'testing-project' AND d.zone = 'australia-southeast1-a' AND i.name LIKE '%' order by i.name DESC;"

.\build\stackql.exe --auth="${AUTH_STR}" --registry="${REG_CFG_MOCKED}" --tls.allowInsecure=true exec "$v1"
```

## Session testing for Server and Shell

**NOTE**: This is deprecated; robot is the way formward.  Do **not** add new tests with this pattern.

Basic idea is have python start a session, run commands with result verification and then terminate.  Probably custom library(ies).

Library would do something like the below adaptation of [this example from stack overflow](https://stackoverflow.com/questions/19880190/interactive-input-output-using-python):

```py
import os
import subprocess
import sys


def start(cmd_arg_list):
  command = [item.encode(sys.getdefaultencoding()) for item in cmd_arg_list]
  return subprocess.Popen(
    command,
    stdin=subprocess.PIPE,
    stdout=subprocess.PIPE,
    stderr=subprocess.PIPE
  )


def read(process):
    return process.stdout.readline().decode("utf-8").strip()


def write(process, message):
    process.stdin.write(f"{message.strip()}\n".encode("utf-8"))
    process.stdin.flush()


def terminate(process):
    process.stdin.close()
    process.terminate()
    process.wait(timeout=0.2)


process = start(
  [ "./stackql",
    f"--registry={os.environ.get('REG_TEST')}",
    f"--auth={os.environ.get('AUTH_STR_INT')}",
    "shell"
  ]
)



write(process, "show providers;")

response_01 = read(process)

print(response_01)

terminate(process)

```


### Keycloak OAuth

The Keycloak suite starts `quay.io/keycloak/keycloak:26.8.2` with a disposable realm and
an S256 PKCE public client. It runs the native StackQL CLI, completes the browser callback
with a cookie-aware HTTP client, queries Keycloak UserInfo, queries again after access token
expiry, and checks that an invalid callback state blocks authentication. Docker must be
available to Robot and the StackQL CLI runs on the host.

From the repository root, after building `build/stackql`, run

```sh
robot --outputdir /tmp/stackql-keycloak test/robot/keycloak/stackql_keycloak_oauth.robot
```

The same directory covers workload federation through the StackQL CLI. The mock suite tests
GitHub, GitLab, Kubernetes, and Bitbucket assertions, checks the AWS STS, Google STS, and Entra
requests, and verifies that rejected exchanges block the dependent query. The Keycloak suite
also exercises a real workload issuer against a mocked Google STS endpoint. To run both suites,
pass `test/robot/keycloak` to Robot.

See the [StackQL OAuth walkthrough](../../docs/auth.md#interactive-oauth-authorization-code)
for configuring a provider and signing in from the shell.
