# Preview functionality

> 🚨 **Preview functionality is not stable.** Behaviour, syntax and output may change or break between releases without notice. Do not rely on it in production.

Bleeding edge `stackql` functionality can be exposed using the `--preview` CLI argument.


```bash
./build/stackql shell --preview='{"unstable":true}'
```

For any provider you wish to consume, you will need to pull it, for example in support of what follows:

```sql
registry pull aws v26.08.00444;
registry pull azure v26.07.00420;
registry pull google v26.08.00446;
```

## Relevant preview functionality

Streaming high volume queries at low latency has relevance for audit and related use cases.

The examples below use `--output jsonl`; replace it with `--output otel` to emit one OpenTelemetry log record per row instead.

Every relation named `stackql_unstable_<provider>.<service>.<resource>` is resolved and run by `omnisdk` straight from the provider documents: which method each relation runs, which conditions become request parameters, which become edges between relations, and which become row filters. Rows are streamed to the output as they are produced; nothing is staged in the SQL backend.

```bash
_googleProject="stackql-demo" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select name, location, storageClass, timeCreated
   from stackql_unstable_google.storage.buckets
   where project = '${_googleProject}';"
```

### What streams, and what does not

- Use `--output jsonl` or `--output otel`. Each row is written and flushed as it arrives. The default table output holds every row until the query completes.
- `ORDER BY`, `GROUP BY`, `HAVING`, `DISTINCT` and aggregates are refused on these relations, since each needs every row before it can emit one, unless [staging](#staging) is enabled.
- `LIMIT` without `ORDER BY` is pushed down and stops the requests early.
- Supported joins are `INNER JOIN` and `LEFT JOIN` with `ON`. A condition in `ON` that feeds a required input of the joined relation becomes a request per row of the left side.

### Credentials

`omnisdk` takes one credential per query, so each query below stays within one cloud.

| Provider | Credential |
|----------|------------|
| `aws` | `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` (and `AWS_SESSION_TOKEN` if temporary) |
| `azure` | service principal: `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET` |
| `google` | service account key JSON in `GOOGLE_CREDENTIALS`, or its path in `GOOGLE_APPLICATION_CREDENTIALS` |

## Audit queries

Each query below has been run against live accounts with the provider versions pinned above. Each is a single statement, so any number of them can be run concurrently, each streaming into its own sink.

### AWS

IAM users and their access keys (a user without one comes back without `AccessKeyId`):

```bash
_awsRegion="us-east-1" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select u.UserName, k.AccessKeyId, k.Status, k.CreateDate
from stackql_unstable_aws.iam.users u
left join stackql_unstable_aws.iam.access_keys k on k.UserName = u.UserName
where region = '${_awsRegion}';"
```

IAM users and their MFA devices (a user without one comes back without `SerialNumber`):

> **Under investigation:** against a live account every user has come back without `SerialNumber`; not yet confirmed whether that reflects the account or the join not passing `UserName`.

```bash
_awsRegion="us-east-1" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select u.UserName, m.SerialNumber, m.EnableDate
from stackql_unstable_aws.iam.users u
left join stackql_unstable_aws.iam.mfa_devices m on m.UserName = u.UserName
where region = '${_awsRegion}';"
```

Managed policies attached to each IAM user, and to each IAM role:

```bash
_awsRegion="us-east-1" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select u.UserName, u.PasswordLastUsed, p.PolicyName, p.PolicyArn
from stackql_unstable_aws.iam.users u
inner join stackql_unstable_aws.iam.attached_user_policies p on p.UserName = u.UserName
where region = '${_awsRegion}';"
```

```bash
_awsRegion="us-east-1" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select r.RoleName, r.AssumeRolePolicyDocument, p.PolicyName
from stackql_unstable_aws.iam.roles r
inner join stackql_unstable_aws.iam.attached_role_policies p on p.RoleName = r.RoleName
where region = '${_awsRegion}';"
```

### Azure

Role assignments in a subscription:

```bash
_azureSubscriptionId="$(az account show --query id -o tsv)" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select principalId, principalType, roleDefinitionId, scope, createdOn
from stackql_unstable_azure.authorization.role_assignments
where subscription_id = '${_azureSubscriptionId}';"
```

### Google

Bucket hardening:

```bash
_googleProject="stackql-demo" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select name, location, iamConfiguration, encryption, logging, versioning, retentionPolicy
from stackql_unstable_google.storage.buckets
where project = '${_googleProject}';"
```

IAM bindings on every bucket, one request per bucket:

```bash
_googleProject="stackql-demo" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select b.name as bucket, i.role, i.members
from stackql_unstable_google.storage.buckets b
inner join stackql_unstable_google.storage.buckets_iam_policies i on i.bucket = b.name
where b.project = '${_googleProject}';"
```

Project IAM bindings:

```bash
_googleProject="stackql-demo" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select role, members, condition
from stackql_unstable_google.cloudresourcemanager.projects_iam_policies
where projectsId = '${_googleProject}';"
```

Service account keys and their validity windows:

```bash
_googleProject="stackql-demo" && \
./build/stackql exec --preview='{"unstable":true}' --output jsonl \
"select s.email, s.disabled, k.name as key_name, k.keyType, k.validAfterTime, k.validBeforeTime
from stackql_unstable_google.iam.service_accounts s
inner join stackql_unstable_google.iam.service_account_keys k on k.serviceAccountsId = s.email
where s.projectsId = '${_googleProject}' and k.projectsId = '${_googleProject}';"
```

## Staging

Add `"staging":true` to `--preview` to run `ORDER BY`, `GROUP BY`, `HAVING`, `DISTINCT`, aggregates and `OFFSET` over `stackql_unstable_*` relations.  `omnisdk` still runs the joins and filters; its final result is staged in one query-owned table in the SQL backend, which evaluates the rest of the statement.  Queries without those clauses stream as before and stage nothing.  See [the staging design note](/docs/technical/omnisdk_staging.md).

Staged results are not streamed: the final result is read in full before it is returned.  `SELECT *` and subqueries are refused when staging applies.

### Live test

Each query below has been run against the live GitHub API.

```bash
./build/stackql exec "registry pull github v26.08.00448;"

## Chuck these in ./cicd/vol/vendor-secrets/secrets.sh
## export STACKQL_GITHUB_USERNAME='<github username>'
## export STACKQL_GITHUB_PASSWORD='<github personal access token>'

source ./cicd/vol/vendor-secrets/secrets.sh

## Ordering, LIMIT and OFFSET prior and preview
./build/stackql exec --auth '{ "github": { "credentialsenvvar": "STACKQL_GITHUB_TOKEN", "type": "api_key", "valuePrefix": "Bearer " } }' --output csv \
"select name, stargazers_count
   from github.repos.repos
   where org = 'stackql'
   order by stargazers_count desc limit 5 offset 1;"


./build/stackql exec --preview='{"unstable":true,"staging":true}' --auth '{ "github": { "credentialsenvvar": "STACKQL_GITHUB_TOKEN", "type": "api_key", "valuePrefix": "Bearer " } }' --output csv \
"select name, stargazers_count
   from stackql_unstable_github.repos.repos
   where org = 'stackql'
   order by stargazers_count desc limit 5 offset 1;"

./build/stackql exec --preview='{"omni":"all","staging":true}' --auth '{ "github": { "credentialsenvvar": "STACKQL_GITHUB_TOKEN", "type": "api_key", "valuePrefix": "Bearer " } }' --output csv \
"select name, stargazers_count
   from github.repos.repos
   where org = 'stackql'
   order by stargazers_count desc limit 5 offset 1;"


## Grouping and aggregation.
./build/stackql exec --preview='{"unstable":true,"staging":true}' --output csv \
"select language, count(*) as repo_count
   from stackql_unstable_github.repos.repos
   where org = 'stackql'
   group by language order by repo_count desc;"

## Aggregate with no column references.
./build/stackql exec --preview='{"unstable":true,"staging":true}' --output csv \
"select count(*) as member_count
   from stackql_unstable_github.orgs.members
   where org = 'stackql';"
```

Without `"staging":true` the same queries are refused, for example with `ORDER BY cannot be applied to stackql_unstable_* relations`.

Staged tables are dropped as soon as each result has been read.  To confirm, add `--sqlBackend='{"dsn":"file:/tmp/stackql-staging.db"}'` to the commands above, then:

```bash
sqlite3 /tmp/stackql-staging.db "select name from sqlite_master where name like '__iql__.queries.%';"
```

An empty result means every staged table was released.


## Nice one off audit queries


```bash

source cicd/vol/vendor-secrets/secrets.sh

./build/stackql exec \
  --registry '{"url":"file://'"$PWD"'/test/registry","localDocRoot":"'"$PWD"'/test/registry","verifyConfig":{"nopVerify":true}}' \
  --auth '{ "github": { "credentialsenvvar": "STACKQL_GITHUB_TOKEN", "type": "api_key", "valuePrefix": "Bearer " } }' \
  --preview '{"unstable":true,"staging":true,"omni":"all"}' \
  -o jsonl \
  "select created_at, actor, action, repo, actor_location
   from github.orgs.audit_log_events
   where org = 'stackql'
     and phrase = 'created:>=2026-09-01'
     and action in (
       'repo.destroy', 'repo.access', 'repo.transfer',
       'protected_branch.destroy', 'protected_branch.policy_override',
       'org.remove_member', 'org.disable_two_factor_requirement',
       'oauth_application.create', 'personal_access_token.access_granted'
     );" | perl -MTime::HiRes=time -pe 'printf "%.3f ", time'

```

## Recursive CTEs over provider queries

Use `WITH RECURSIVE` with an anchor and one recursive term joined by
`UNION` or `UNION ALL`. The recursive term must reference its own CTE once.
`UNION` removes duplicate rows across iterations. `UNION ALL` retains them.
Multiple recursive definitions can appear alongside ordinary CTEs. Definitions
can read earlier CTEs. Mutual recursion is unsupported.

```sql
WITH RECURSIVE nums(n) AS (
  SELECT 1 AS n
  UNION ALL
  SELECT n + 1 AS n FROM nums WHERE n < 4
)
SELECT n FROM nums;
```

A run allows up to 1,024 recursive iterations and examines at most 100,000
candidate rows, including duplicates. A single scan streams by default.
Queries that require replay materialize the CTE. Set the session option
below to wait for successful recursion before starting the main query.

```sql
SELECT $recursive_materialize AS enabled;
SET recursive_materialize = true;
UNSET recursive_materialize;
```

For streaming recursive queries, `--preview '{"recursiveRowsAhead": 4}'`
sets per-stage read-ahead to four rows. The default is one row per stage.
The existing `batchSize` setting controls result batching and also defaults
to one row for recursive statements.

### Traverse Google folders and list buckets by project

Install the Google provider and use a credential with permission to list
folders, projects, and buckets in the target scope. Replace
`organizations/123` with your organization resource name. Use
`folders/123` as the seed to restrict the same query to a folder subtree.
The result includes buckets in projects directly under the seed and under
every reachable subfolder.

```sql
set orgId = '<your GCP org ID>';

WITH RECURSIVE containers(parent_name) AS (
  SELECT 'organizations/' || $orgId AS parent_name
  UNION
  SELECT f.name
  FROM containers AS c
  JOIN google.cloudresourcemanager.folders AS f ON f.parent = c.parent_name
), project_inventory AS (
  SELECT c.parent_name, p.projectId
  FROM containers AS c
  JOIN google.cloudresourcemanager.projects AS p ON p.parent = c.parent_name
)
SELECT p.parent_name, p.projectId, b.name AS bucket_name
FROM project_inventory AS p
JOIN google.storage.buckets AS b ON b.project = p.projectId;
```

For example it may be useful to use environment variables and command line tools to generalise and boost effect:


```bash

## Confidential or private details can be taken from env
stackql exec --output jsonl "
SET orgId = '${_MY_GCP_ORG_ID:?Set _MY_GCP_ORG_ID first}';

WITH RECURSIVE containers(parent_name) AS (
  SELECT 'organizations/' || \$orgId AS parent_name
  UNION
  SELECT f.name
  FROM containers AS c
  JOIN google.cloudresourcemanager.folders AS f ON f.parent = c.parent_name
), project_inventory AS (
  SELECT c.parent_name, p.projectId
  FROM containers AS c
  JOIN google.cloudresourcemanager.projects AS p ON p.parent = c.parent_name
)
SELECT p.parent_name, p.projectId, b.name AS bucket_name
FROM project_inventory AS p
JOIN google.storage.buckets AS b ON b.project = p.projectId;
"


## We can silence notices and pretty print output
stackql exec --output jsonl --errfile=/dev/null "
SET orgId = '${_MY_GCP_ORG_ID:?Set _MY_GCP_ORG_ID first}';

WITH RECURSIVE containers(parent_name) AS (
  SELECT 'organizations/' || \$orgId AS parent_name
  UNION
  SELECT f.name
  FROM containers AS c
  JOIN google.cloudresourcemanager.folders AS f ON f.parent = c.parent_name
), project_inventory AS (
  SELECT c.parent_name, p.projectId
  FROM containers AS c
  JOIN google.cloudresourcemanager.projects AS p ON p.parent = c.parent_name
)
SELECT p.parent_name, p.projectId, b.name AS bucket_name,
       b.location AS bucket_location
FROM project_inventory AS p
JOIN google.storage.buckets AS b ON b.project = p.projectId;
" | jq .

```


For AWS Organizations, configure a provider alias for each organization
used for account discovery. Configure an alias or role for each account
used for bucket listing. A SQL row containing an account ID does not
dynamically select a provider alias. Queries can combine explicitly named
account aliases with `UNION ALL`.


Here is a noce composite adit query for blob storage, you must pre set the referenced env vars, including `_MY_ORG_ID`:


```bash

command time -l \
stackql exec --errfile=/dev/null --env.file "cicd/vol/vendor-secrets/secrets.yaml" \
  --union.concurrency.limit=8 --output jsonl "$(cat <<SQL
SET orgId = '${_MY_ORG_ID:?Set _MY_ORG_ID first}';

SET "$.providers.stackql" = '{
  "provider": "aws",
  "tenancy": "stackql",
  "auth": {
    "type": "aws_signing_v4",
    "access_key_id_env_var": "AWS_ACCESS_KEY_ID",
    "secret_access_key_env_var": "AWS_SECRET_ACCESS_KEY"
  }
}';

SET "$.providers.ryuk" = '{
  "provider": "aws",
  "tenancy": "ryuk",
  "auth": {
    "type": "aws_signing_v4",
    "access_key_id_env_var": "RYUK_AWS_ACCESS_KEY_ID",
    "secret_access_key_env_var": "RYUK_AWS_SECRET_ACCESS_KEY"
  }
}';

WITH RECURSIVE containers(parent_name) AS (
  SELECT 'organizations/' || \$orgId AS parent_name
  UNION
  SELECT f.name
  FROM containers AS c
  JOIN google.cloudresourcemanager.folders AS f
    ON f.parent = c.parent_name
), project_inventory AS (
  SELECT p.projectId
  FROM containers AS c
  JOIN google.cloudresourcemanager.projects AS p
    ON p.parent = c.parent_name
)
SELECT 'google' AS account, p.projectId AS scope, b.name AS bucket_name
FROM project_inventory AS p
JOIN google.storage.buckets AS b ON b.project = p.projectId
UNION ALL
SELECT 'stackql', 'ap-southeast-2', name
FROM stackql.s3.buckets
WHERE region = 'ap-southeast-2' AND bucket_region = 'ap-southeast-2'
UNION ALL
SELECT 'ryuk', 'ap-southeast-2', name
FROM ryuk.s3.buckets
WHERE region = 'ap-southeast-2' AND bucket_region = 'ap-southeast-2';
SQL
)"

```

### Inventory buckets across two AWS organizations

Configure `org_a` and `org_b` with each organization's discovery credentials
and the Organizations request region. Configure `member_a` and `member_b`
with credentials for the two member accounts being inventoried. Substitute
the real root IDs and account IDs below. This example traverses all OUs in
each organization and lists buckets for the two explicitly bound accounts.
To cover more accounts, add a member alias and bucket branch for each one.

```sql
WITH RECURSIVE office_a(parent_id) AS (
  SELECT 'r-aaaa' AS parent_id
  UNION
  SELECT u.Id FROM office_a AS p
  JOIN org_a.organizations.organizational_units_for_parents AS u ON u.ParentId = p.parent_id
), office_b(parent_id) AS (
  SELECT 'r-bbbb' AS parent_id
  UNION
  SELECT u.Id FROM office_b AS p
  JOIN org_b.organizations.organizational_units_for_parents AS u ON u.ParentId = p.parent_id
), accounts_a AS (
  SELECT a.Id AS account_id FROM office_a AS p
  JOIN org_a.organizations.accounts_for_parents AS a ON a.ParentId = p.parent_id
), accounts_b AS (
  SELECT a.Id AS account_id FROM office_b AS p
  JOIN org_b.organizations.accounts_for_parents AS a ON a.ParentId = p.parent_id
)
SELECT 'org_a' AS org_alias, a.account_id, b.name AS bucket_name
FROM accounts_a AS a CROSS JOIN member_a.s3.buckets AS b
WHERE a.account_id = '111111111111' AND b.region = 'us-east-1'
UNION ALL
SELECT 'org_b' AS org_alias, a.account_id, b.name AS bucket_name
FROM accounts_b AS a CROSS JOIN member_b.s3.buckets AS b
WHERE a.account_id = '222222222222' AND b.region = 'us-east-1';
```
