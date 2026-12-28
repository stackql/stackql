# stackql reference implementations

## Local developer

Run `stackql exec 'SELECT whoami(), groups()' --local-reader` or
`stackql mcp --local-reader`. The latter uses stdio and exposes only the select tool.
The OS principal is `os-<effective UID or SID>`. The private file
`<approot>/local-reader/policy.json` grants SQL reads only. No provider operation or write
is initially granted. The flag refuses conflicting caller settings and network transports.
Keep the application root private. Invalid local policy blocks new statements.

## Enterprise server

Build the existing [non-root image](../../packaging/mcpb/oci/Dockerfile) with the target Linux binary.
Use the [Helm chart](../../packaging/server/) with a pinned image digest, a CSI storage class supporting
ReadWriteOncePod and a Secret holding `tls.crt`, `tls.key` and `access.json`. The certificate needs
the service DNS name. Mount the entire Secret so policy rotation is visible.
Use a fresh application volume or restore an offline backup. Never mount a developer home.
One process listens on internal ports 5432 and 8443. The MCP endpoint is `/`.

Render from the repository root with `helm template stackql packaging/server -f values-site.yaml`
using the image, storageClass and secretName values.
Use the rendered manifest for change review. Set the service DNS name in clients and require
full server certificate verification. Both protocols require a certificate from the client CA.
A minimal access.json takes this form.

```json
{
  "type":"mtls", "issuer":"workloads", "certificate_identity":"uri_san",
  "client_ca_pem":"<PEM-encoded client CA>", "enforce_session_deadline":true,
  "directory":{"groups":["readers"],"principals":[
    {"id":"reader","groups":["readers"],"attributes":{"tenant":"demo"},
     "identities":[{"issuer":"workloads","subject":"spiffe://example.org/reader"}]}]},
  "rules":[{"subject":"group:readers","resource":"host/sql/read","action":"execute"}]
}
```

Use `--governance.config` with the JSON representation of the governance map in [values.yaml](../../packaging/server/values.yaml).
Host, tenant and principal limits apply independently to active statement execution, bind
workers and HTTP attempts within one factory. Queue bounds pending reservations. Provider
limits concurrent attempts per resolved quota domain. ProviderInterval spaces their starts.
Requests and timeout apply per call. Bytes accounts for charged replay data and planning
estimates. The pod memory limit also covers other allocations. Protect names additional fields
for output masking. Avoid sending secrets as SQL text or relying on column names to sanitise
arbitrary string values. Use the [permission guide](../access_management.md) for grants.

## Durable statement audit

Set `collector` to the HTTPS base URL of an OTLP/HTTP receiver. Both chart profiles then
set `--otel.config` with `statement_collector` and `audit_queue=/state/statement-audit.db`.
Without a collector the single server keeps only its existing rotating MCP file audit.
A standalone statement collector without an audit queue uses best-effort delivery.

The queue stores principal, action, statement category, timestamps, outcome and stable
identifiers. It excludes SQL, credentials and result bodies. An intent is committed before
query planning or transaction execution. Recovery labels unfinished work `unknown`. Reconcile
provider state before retrying a mutation. Successful queueing inside a transaction does
not imply the transaction committed. Login failures before statement submission and
provider-level side effects require separate audit sources.

A single worker retries unacknowledged logs with backoff up to 30 seconds. An HTTP 200
response with no rejected records acknowledges delivery. Deduplicate by trace ID, span ID
and record name. Metrics and traces remain best effort. Restrict access to the volume and
configure durable retention at the collector. Changing the destination while records remain
blocks startup. Keep the original endpoint available until the backlog has drained.

At 10,000 pending statements, new audited executions fail closed. This is a row limit.
Monitor disk usage and collector ingestion. Restore delivery to resume admission. A failed
outcome write blocks new work until restart after storage repair. Keep the database and
rollback journal together. Never inspect a live queue by opening a second SQLite connection.

## Active and standby servers

For a new installation, set `standbyClaim` to a pre-provisioned ReadWriteMany claim and
configure an HTTPS collector. Provide two schedulable nodes. The volume must support
coherent SQLite byte-range locking, durable sync and storage fencing across nodes.
Validate those properties with the storage operator. ReadWriteMany alone is insufficient.
Do not use eventually consistent object mounts or filesystems with unreliable locks.

Both pods share one application root. Only the pod holding the exclusive audit database
lock opens the two listeners. Expect one Ready pod and one live, unready standby. Check
the Service endpoints instead of waiting for every replica to become Ready. Clients must
reconnect and authenticate after promotion. Use the service name and refresh DNS.
The standby polls once a second on lock contention. Startup, DNS, storage fencing and
client reconnect time determine the outage. Never force promotion by deleting the database.
If storage is unavailable both pods can be unavailable. This profile does not replicate storage.

Use a separate installation for migration from per-pod storage. Stop all prior writers
before copying offline state. Updates use OnDelete. Replace the waiting pod first, confirm
it is alive and waiting, drain the active pod, then replace it. Verify both protocols,
pending audit delivery and transaction recovery. Use a full offline upgrade for incompatible
state formats. Test loss of an entire node and a partition with the actual storage system
before relying on automatic failover.

## Hardened enterprise server

Layer [hardened.yaml](../../packaging/server/hardened.yaml) over [values.yaml](../../packaging/server/values.yaml) in a dedicated namespace enforcing Restricted Pod Security.
Set clientNamespace and label allowed clients `stackql-client=true`. Set collectorNamespace and
label the collector `stackql-collector=true`. Use HTTPS on port 4318. Set secretProviderClass to
the managed CSI provider exposing the same three files to UID 10001. Require provider-managed
volume encryption and independently verify the actual volume key. Apply on a network policy
enforcing cluster. The supplied policy permits DNS and collector egress only. Review additional
provider egress individually. No Kubernetes API token or role binding is needed.
Verify the image with the signed-image workflow and the repository variable SERVER_PUBLIC_KEY.
Require a signed SPDX JSON attestation for the same digest. Verify namespace admission, blocked
traffic, encrypted volume metadata and audit retention separately on the destination cluster.

## Sandbox expiry

Use a dedicated tenant, state and collection with the same unique name. Set both directory
attributes `tenant` and `sandbox` to that name. In the access file set `sandboxes.<name>.expires`
to an RFC 3339 deadline, `requests` to a positive per-call attempt budget, `protect` to additional
field names and `allow` to exact resource/action pairs. The sandbox intersects the base grants.
Use provider-native credentials scoped to the same resources. Do not grant arbitrary direct
mutation or file access. Only ledger-managed resources are reclaimed.

Schedule `python3 packaging/sandbox/reap.py lab --binary /usr/local/bin/stackql --approot /state --policy /credentials/access.json --operator /operator/cleanup.json`
once per minute on a trusted host with the same state, registry and default latch directory.
Use a separate local_os policy with a sole operator mapped to the same tenant and no sandbox
attribute. Grant `execute` on `host/sql/delete` and `host/iac/destroy`, `destroy` on `collection/lab`
and the required credential and delete operations. Protect this file and the registry from
sandbox writers. Keep expiry definitions until cleanup has succeeded. Never reuse a sandbox name.
On failure inspect the journal and reconcile uncertainty. The Helm chart does not install a scheduler.

## Upgrade and rollback

Drain and stop all writers before changing the latch location or binary. Snapshot the entire
application volume, including journals, ledger, outstanding transactions and the previous lock
registry. Resolve pending effects before enabling writers. Keep the same application root,
tenant IDs and collection names. Existing state files stay in place. New shared leases default
to the locks subdirectory of the application root. Set latchDir consistently for every writer.
Mixing older in-ledger writers with a separate lease directory is unsupported.
Start one replica, verify both identities, read and deny probes and restart persistence.
For rollback drain again and reconcile remote changes before restoring the previous version
and a consistent snapshot. Restoring files cannot undo remote effects.
