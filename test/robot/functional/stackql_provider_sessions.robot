*** Settings ***
Documentation     Explicit provider sessions, credential rotation and UNSET through the CLI against loopback mocks.
Resource          ${CURDIR}/stackql.resource
Library           ProviderSessionLibrary.py
Suite Setup       Prepare Session Provider    ${STACKQL_EXE}    ${EXECUTION_PLATFORM}    ${SQL_BACKEND_CFG_STR_CANONICAL}
Suite Teardown    Stop Session Provider

*** Test Cases ***
Provider Aliases Keep Their Credentials And Scope Across Session Edits
    Provider Aliases Survive Session Edits

HTTP Settings Follow Provider And Alias Precedence
    HTTP Settings Follow Provider Alias Precedence

Structured Config And Env Files Accept Only Scalars
    Structured Config And Env Files

AWS Aliases Union Buckets With Independent Signing Credentials
    AWS Aliases Union Buckets With Independent Signing Credentials

OS Secrets Rotate Without Recreating The Session
    Secret Credentials Rotate And Reset

Auth Dto Fields Can Be Set And Unset In Memory
    Auth Dto Changes And Unsets

Unset Alias Auth Fails Before Any Provider Request
    Unset Alias Auth Fails Before Request

Explicit Session Scope Supports Set And Unset
    Explicit Session Scope

Global Configuration Scope Fails Before Provider Execution
    Unsupported Configuration Scope

Hostile Provider Archives Are Contained
    Hostile Provider Archives Are Contained

Dollar Targets Configure Runtime And Plain Targets Store Variables
    Dollar Targets Configure Runtime And Plain Targets Store Variables

Scalar Variables Preserve Functions Operators And Types
    Scalar Variables Preserve Sql Expressions

Variable Predicates Resolve Before Provider Dispatch
    Variable Predicate Resolves Before Provider Dispatch

Missing Unset And Secret Variables Fail Before Dispatch
    Variable Errors Prevent Provider Dispatch

Secret Dereferencing Requires Trusted Runtime Opt In
    Secret Variables Require Runtime Opt In

Persistent Secret Stores Require Operator Opt In
    Persistent Secret Stores Require Operator Opt In

Flat File Secret Stores Are Rejected Even With Opt In
    Flat File Secret Stores Are Rejected Even With Opt In

OS Secrets Survive New Sessions And Namespaces Are Isolated
    OS Secrets Survive New Sessions And Namespaces Are Isolated

In Memory Auth Values Support SQL With Explicit Opt In
    In Memory Auth Values Support SQL With Explicit Opt In

Structured OS Secret Fields Support SQL With Explicit Opt In
    Structured OS Secret Fields Support SQL With Explicit Opt In

Scalar Variables Support Conversion Concatenation And Digest Chains
    Scalar Variables Support Conversion Concatenation And Digest Chains

Conversion And Digest Chains Bind Provider Parameters
    Conversion And Digest Chains Bind Provider Parameters

Variables Resolve Relation Column Alias Order And Limit Identifiers
    Variables Resolve Relation Column Alias Order And Limit Identifiers

Quoted Variables And Identifier Values Cannot Inject SQL
    Quoted Variables And Identifier Values Cannot Inject SQL

Memory Secrets Rotate Delete And Expire With Session
    Memory Secrets Rotate Delete And Expire With Session

Independent SQL Sessions Isolate Variables Secrets And Runtime Config
    Independent SQL Sessions Isolate Variables Secrets And Runtime Config

Variable Identifiers Work In DDL And Table Mutations
    Variable Identifiers Work In DDL And Table Mutations

Variable Identifiers Work In CTEs Joins And Subqueries
    Variable Identifiers Work In CTEs Joins And Subqueries

String Boolean Integer And Null Variables Filter Provider Rows
    String Boolean Integer And Null Variables Filter Provider Rows

Document Merge Supports Inline JSON File Input And Reset
    Document Merge Inline File And Reset

IaC Inputs File Errors Precede Provider Dispatch
    Iac Inputs File Errors Precede Provider Dispatch

IaC Plan Select And Insert Round Trip
    ${preview} =    Set Variable    SELECT resource_key, action, change_set FROM stackql_preview.iac.plan WHERE collection \= 'robot-plan' AND resources \= '[{"key":"widget","provider":"widgets","address":"things.iac_widget","identity":"id","addressed_by":"id","desired":{"color":"COLOR_PLACEHOLDER"}}]';
    ${apply} =    Set Variable    INSERT INTO stackql_preview.iac.plan (collection, change_set) VALUES ('robot-plan', 'CHANGE_SET_PLACEHOLDER') RETURNING status;
    IaC Plan Select Insert Round Trip    ${preview}    ${apply}
    ...    DESCRIBE stackql_preview.iac.plan;
    ...    SHOW METHODS IN stackql_preview.iac.plan;

IaC Plan Previews A Multi-Level Dependency Tree
    ${preview} =    Set Variable    SELECT resource_key, action, depends_on, change_set FROM stackql_preview.iac.plan WHERE collection \= 'robot-plan-dependencies' AND resources \= 'RESOURCES_PLACEHOLDER';
    IaC Plan Checks Dependency Tree    ${preview}

Ledger Query Is Read Only And Collection Scoped
    Ledger Query Is Read Only And Collection Scoped

Recover Verified Absent Create Without Provider Calls
    Recover Verified Absent Create Without Provider Calls

Provider View Declared Bare Inputs Override Placeholder Defaults
    Provider View Declared Inputs Override Placeholders

IaC Insert Prunes Omitted Resources
    ${expand} =    Set Variable    INSERT INTO stackql_preview.iac.run (collection, resources) VALUES ('robot-prune', '[{"key":"keep","provider":"widgets","address":"things.iac_widget","identity":"id","addressed_by":"id","desired":{"color":"keep"}},{"key":"drop","provider":"widgets","address":"things.iac_widget","identity":"id","addressed_by":"id","desired":{"color":"drop"}}]');
    ${shrink} =    Set Variable    INSERT INTO stackql_preview.iac.run (collection, resources, prune) VALUES ('robot-prune', '[{"key":"keep","provider":"widgets","address":"things.iac_widget","identity":"id","addressed_by":"id","desired":{"color":"keep"}}]', 1) RETURNING status;
    IaC Insert Prunes Omitted Resources    ${expand}    ${shrink}

Recursive Provider CTE Follows A Cycle With Concurrent Requests
    Recursive Provider CTE    WITH RECURSIVE asset_walk(id) AS (SELECT 'root' AS id UNION SELECT f.id FROM asset_walk t JOIN widgets.things.folders f ON f.parent = t.id), inventory AS (SELECT id FROM asset_walk) SELECT id FROM inventory;

Recursive Provider CTE Finishes Within The Request Limit
    Recursive Provider Walks Chain    WITH RECURSIVE walk(id) AS (SELECT f.id FROM widgets.things.folders f WHERE f.parent = 'chain-8-0' UNION ALL SELECT f.id FROM walk w JOIN widgets.things.folders f ON f.parent = w.id) SELECT id FROM walk;    --execution.recursive.maxRequests    9

Recursive Provider CTE Over The Request Limit Fails Before Sending More
    Recursive Provider Stops At Request Limit    WITH RECURSIVE walk(id) AS (SELECT f.id FROM widgets.things.folders f WHERE f.parent = 'chain-8-0' UNION ALL SELECT f.id FROM walk w JOIN widgets.things.folders f ON f.parent = w.id) SELECT id FROM walk;    5

Recursive Provider CTE Runs Inside A FROM Subquery
    Recursive Provider Walks Chain    SELECT id FROM (WITH RECURSIVE walk(id) AS (SELECT f.id FROM widgets.things.folders f WHERE f.parent = 'chain-8-0' UNION ALL SELECT f.id FROM walk w JOIN widgets.things.folders f ON f.parent = w.id) SELECT id FROM walk) AS chain;

Recursive Main Work Option Is Readable And Resettable
    Recursive Option Round Trips    SELECT $recursive_materialize AS enabled; SET recursive_materialize = true; SELECT $recursive_materialize AS enabled; UNSET recursive_materialize; SELECT $recursive_materialize AS enabled;

Recursive Provider CTE Emits Dependent Rows Before The Next Frontier Completes
    Recursive Provider Rows Stream    WITH RECURSIVE asset_walk(id) AS (SELECT 'root' AS id UNION SELECT f.id FROM asset_walk t JOIN widgets.things.folders f ON f.parent = t.id), inventory AS (SELECT id FROM asset_walk) SELECT id FROM inventory;

Recursive Provider CTE Reports Peak RSS Across Workloads
    [Tags]    profiling
    Skip If    sys.platform != "linux" or $EXECUTION_PLATFORM != "native"    Requires native Linux and GNU time
    ${gnu_time} =    Evaluate    shutil.which("time")    modules=shutil
    Skip If    $gnu_time is None    GNU time is unavailable
    Profile Recursive Provider    WITH RECURSIVE walk(id, payload) AS (SELECT f.id, f.payload FROM widgets.things.folders f WHERE f.parent = 'PROFILE_ROOT' UNION ALL SELECT f.id, f.payload FROM walk w JOIN widgets.things.folders f ON f.parent = w.id) SELECT payload FROM walk;

Multiple Recursive CTEs Feed Both Union Branches
    Multiple Recursive CTEs Feed Union    WITH RECURSIVE seq_a(n) AS (SELECT 1 AS n UNION ALL SELECT n + 1 AS n FROM seq_a WHERE n < 2), seq_b(n) AS (SELECT 11 AS n UNION ALL SELECT n + 1 AS n FROM seq_b WHERE n < 12), left_inventory AS (SELECT n FROM seq_a), right_inventory AS (SELECT n FROM seq_b) SELECT n FROM left_inventory UNION ALL SELECT n FROM right_inventory;

Union All Emits Ready Rows While Another Provider Branch Waits
    [Tags]    union-concurrency
    Union All Emits While Another Branch Waits    SELECT id AS name FROM union_test.things.widgets WHERE region = 'union-slow' UNION ALL SELECT id AS other FROM union_test.things.widgets WHERE region = 'union-fast';

Union Fetches Provider Branches Concurrently And Removes Duplicates
    [Tags]    union-concurrency
    Union Fetches Concurrently And Deduplicates    SELECT count FROM union_test.things.widgets WHERE region = 'east' UNION SELECT count FROM union_test.things.widgets WHERE region = 'west';

Nested Union Completes With One Branch Slot
    [Tags]    union-concurrency
    Nested Union Respects One Branch Slot    (SELECT 1 AS n UNION ALL SELECT 2 AS other) UNION ALL SELECT 3 AS n;

Remote Clients Cannot Redirect Credential Sources
    Remote Clients Cannot Redirect Credential Sources

Remote Native Query Requires Operator Opt In
    Remote Native Query Requires Operator Opt In

Strict Server Variable Policy Constrains Remote Endpoints
    Strict Server Variable Policy Constrains Remote Endpoints
