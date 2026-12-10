# Traffic inventory — unified load-balancer view

Status: Phase 0 + Phase 1 + Phase 2 + lb-edge actions (Phase 3) implemented (read-only inventory, lb-edge mutations).

Guardian exposes one provider-neutral inventory of load balancers across AWS,
GCP, Kubernetes, and (later) lb-edge. The view is read-only; `lbctl` remains the
control CLI for lb-edge routes.

## Goals

- One API (`GET /api/traffic/loadbalancers`) and one CLI (`guardianctl lb list`)
  that list native cloud load balancers, Kubernetes `Service` load balancers,
  and lb-edge routes.
- Stable, machine-readable JSON with provider, scope, location, kind, source,
  status, endpoint, listeners, and backends.
- Reuse Guardian partition state and observed inventories; no new data plane,
  no cloud credentials in the CLI.

## Non-goals (Phase 0)

- Cross-provider mutation or drain.
- Live provider health and metrics normalization.
- Enriching observed AWS/GCP resources with listener/target details (Phase 1).
- lb-edge registry ingestion (Phase 2).

## Sources

| Provider | Source | How it is read | Kind |
| --- | --- | --- | --- |
| AWS | managed | `LoadBalancer` asset in an intent manifest | `alb` / `nlb` from a `tcp` listener |
| AWS | observed | `IntentState.Resources` where `cfnType` is `AWS::ElasticLoadBalancingV2::LoadBalancer` | `alb` / `nlb` from the ARN (`:loadbalancer/app/` vs `:loadbalancer/net/`) |
| AWS | scan | newest successful `/.scans/<pusher>/.results/*.json` enriches observed and managed rows by ARN with DNS name, scheme, listeners, and target groups | fills endpoint / listeners / backends |
| GCP | managed | `LoadBalancer` asset | `http-lb` |
| GCP | observed | `IntentState.Resources` where `cfnType` is `compute.googleapis.com/ForwardingRule` or `.../BackendService` | `http-lb`; dedupes into the managed asset via `managedAsset` |
| Kubernetes | managed | `LoadBalancer` asset | `k8s-service` |
| Kubernetes | observed | `IntentState.Resources` where `cfnType` is `Service` and `serviceType` is `LoadBalancer` (falls back to `liveStatus` for older inventories) | `k8s-service`; endpoint from `status.loadBalancer.ingress`, listeners from `spec.ports` |
| lb-edge | registry | `GET /services` + `GET /api/overview` from `LB_EDGE_URL` | `edge-route` |

Managed assets come from the intent manifest (`properties.listeners`,
`properties.targets`). Their endpoint is resolved from intent outputs such as
`<asset>.dns_name`, `<asset>.lb_ip`, `<asset>.url`, `<asset>.address`, or
`<asset>.endpoint`.

## Configuration

The lb-edge provider is enabled by setting `LB_EDGE_URL` on `guardiand` (and
for `guardianctl` when run outside the cluster):

| Variable | Meaning |
| --- | --- |
| `LB_EDGE_URL` | Registry base URL, e.g. `http://monofs-external.lb-edge.svc.cluster.local:18081` |
| `LB_EDGE_TOKEN` | Bearer token for `/services` and `/api/overview` |
| `LB_EDGE_CA_FILE` | CA bundle when the registry uses TLS |
| `LB_EDGE_INSECURE_SKIP_VERIFY` | Development-only TLS verification opt-out |
| `LB_EDGE_TIMEOUT` | Request timeout (default `5s`) |

When `LB_EDGE_URL` is unset the provider is skipped and no request is made.

## Dedupe

Records are keyed by provider and physical identity:

- managed: first non-empty output of `lb_arn`, `arn`, `self_link`, `id`, `address`
- observed: `physicalId`

Precedence is `managed > observed > registry`. When records collide, the
higher-precedence record wins and only empty fields are filled from the lower
one. Name-only identities fall back to `provider|scope|location|name`.

Phase 0 cannot align AWS observed CFN logical names with managed asset names
when no ARN is present; Phase 1 will reconcile via inventory ARNs.

## API

`GET /api/traffic/loadbalancers`

Query parameters (all optional, repeatable or comma-separated):

- `provider=aws|gcp|kubernetes|lb-edge`
- `source=managed|observed|registry`
- `partition=<name>`
- `q=<substring>` over name, provider, scope, location, endpoint, partition,
  intent, and asset.

Response:

```json
{
  "generatedAt": "2026-12-03T12:00:00Z",
  "records": [
    {
      "id": "aws/975049940689/us-east-1/arn:aws:elasticloadbalancing:...",
      "provider": "aws",
      "kind": "alb",
      "source": "managed",
      "scope": "975049940689",
      "location": "us-east-1",
      "name": "nginx-edge",
      "status": "Healthy",
      "endpoint": "nginx-edge-123.us-east-1.elb.amazonaws.com",
      "listeners": [{"name": "http", "protocol": "http", "port": 80}],
      "backends": [{"target": "nginx", "state": "unknown"}],
      "partition": "aws-demo",
      "intent": "demo-stack",
      "asset": "nginx-edge",
      "evidence": "partition manifest"
    }
  ],
  "sources": [
    {"source": "managed", "ok": true, "count": 1},
    {"source": "observed", "ok": true, "count": 0},
    {"source": "registry", "ok": true, "count": 0}
  ]
}
```

Reads are subject to the existing partition access policy: records whose
partition the caller cannot see are removed. Records without a partition
(lb-edge) are only returned to authenticated callers.

`POST /api/traffic/actions` drains or restores an lb-edge route or backend:

```json
{
  "provider": "lb-edge",
  "action": "drain",
  "port": 8080,
  "backendIP": "10.0.0.9",
  "backendPort": 8080,
  "reason": "maintenance",
  "ttl": "2h"
}
```

`backendIP`/`backendPort` are optional; omit them for a route-level action.
Only `lb-edge` is implemented. AWS, GCP, and Kubernetes return `501`: their
drain requires a provider-specific pusher action API, and Guardian never
reports a cloud target as drained unless it actually was.

## UI

The Guardian sidebar has a **Traffic** panel (`internal/ui/static-src/traffic.ts`)
that renders the inventory as a filterable table with provider, kind, status,
source, endpoint, listeners, backends, owner, and freshness. lb-edge rows have
**Drain**/**Restore** buttons; the action is confirmed through the same
`POST /api/traffic/actions` endpoint.

## CLI

```bash
guardianctl lb list
guardianctl lb list --provider aws --source managed --json
guardianctl lb show aws/975049940689/us-east-1/nginx-edge
guardianctl lb drain grafana-edge --reason maintenance --ttl 2h
guardianctl lb restore grafana-edge
guardianctl lb drain grafana-edge --backend 10.0.0.9:3000
```

Columns: `PROVIDER SCOPE LOCATION NAME KIND SOURCE STATUS ENDPOINT PORTS`.

## Architecture

```
partition manifests ──┐
IntentState.Resources ├──► internal/traffic ──► /api/traffic/loadbalancers ──► UI Traffic panel
AWS scan results ─────┤                     └──► guardianctl lb list
lb-edge /services ────┘
```

## Code map

| Area | File |
| --- | --- |
| Types and filters | `internal/traffic/types.go` |
| Aggregator | `internal/traffic/inventory.go` |
| Source normalization | `internal/traffic/normalize.go` |
| AWS scan enrichment | `internal/traffic/aws_inventory.go` |
| lb-edge registry client | `internal/traffic/edge.go` |
| Unit tests | `internal/traffic/inventory_test.go`, `edge_test.go` |
| HTTP handler | `internal/ui/traffic.go` |
| UI panel | `internal/ui/static-src/traffic.ts`, `internal/ui/templates/index.html` |
| CLI | `cmd/guardianctl/lb.go` |
| Route registration | `internal/ui/server.go` |
| Command registration | `cmd/guardianctl/main.go` |

## Phases

- **Phase 0 (done):** managed + observed records, HTTP endpoint, `lb list` /
  `lb show`, unit tests.
- **Phase 1 (done):** AWS scan enrichment (DNS, listeners, target groups),
  Kubernetes `serviceType` + ingress + service ports, managed/observed identity
  alignment for Kubernetes and GCP. GCP listener extraction from Cloud Asset
  Inventory resource data is still pending; observed GCP rows dedupe into
  managed assets, which carry listeners and targets from the manifest.
- **Phase 2 (done):** ingest lb-edge `/services` + `/api/overview` and render the
  Guardian **Traffic** panel.
- **Phase 3 (lb-edge actions done):** drain/restore an lb-edge route or backend
  from the unified API, CLI, and Traffic panel.
- **Deferred:** `gcpgen` typed assets need full Cloud Asset Inventory resource
  properties (the observer currently carries search metadata only). AWS and GCP
  drain need provider-specific pusher action APIs and live credentials; until
  then the action endpoint returns `501` for them.

## Remaining work (TODO)

Status as of the Phase 3 implementation. The local `kind-strata` cluster was
deleted before deployment, so the first item is the deployment/verification
gate.

### P0 — unblock and verify

- [ ] Recreate or restore the local stack (`./start.sh` / `./scripts/bootstrap.sh up`).
- [ ] Rebuild `guardian:traffic-phase0` and `guardian-pusher-k8s:traffic-phase0`.
- [ ] `kind load docker-image` both images and set the deployments.
- [ ] Confirm `guardiand` has `LB_EDGE_URL` and `LB_EDGE_TOKEN`; token must match
      the edge's `LB_INTERNAL_TOKEN` (or use a dedicated edge service token).
- [ ] Verify `GET /api/traffic/loadbalancers` returns Kubernetes + lb-edge
      records and no source errors.
- [ ] Verify `POST /api/traffic/actions` drain + restore on a safe route
      (for example `grafana-edge` or `node-e`) and confirm the status flips to
      `Drained` and back.
- [ ] Verify the same action from the Traffic panel (Drain/Restore buttons).
- [ ] Verify the action is denied to non-admin callers when the access policy is
      enforcing.

### P1 — cloud actions and GCP parity

- [ ] **AWS drain:** add a pusher action endpoint (or task op) for
      `elasticloadbalancing:DeregisterTargets` / `RegisterTargets`, dispatch it
      from `POST /api/traffic/actions`, require confirmation, and record the
      actor/reason. Needs an AWS pusher and credentials to test.
- [ ] **GCP drain:** same for NEG/backend-service backend removal and restore.
- [ ] **GCP property capture:** switch `gcpobserve` from CAI search metadata to
      full resource data (`listAssets` with `contentType=RESOURCE` or equivalent)
      and extract:
  - [ ] `ForwardingRule`: IP address, port range, target proxy
  - [ ] `BackendService`: backends/NEGs, protocol, port
  - [ ] `TargetHttpProxy` / `UrlMap`: listener → backend mapping
  - [ ] populate `ResourceObservation.Endpoint/Listeners/Backends`
- [ ] **`gcpgen`:** generate `LoadBalancer` adoption assets (`existingName`) from
      observed GCP LBs once property capture exists; group by partition/intent;
      emit a reviewable bundle; add tests and a `guardianctl` entrypoint.
- [ ] **Cloud action safety:** dry-run/plan mode, `confirm=true` gate, audit
      event, rate limiting, and a guard against draining the last healthy
      backend without an explicit override.

### P2 — product polish

- [ ] Support more than one lb-edge registry (`LB_EDGE_URLS` or registry
      discovery) and scope records by edge.
- [ ] Cache the AWS scan inventory (and the whole inventory) to avoid reading
      `/.scans` on every request; expose a `refresh` control.
- [ ] Backend-level Drain/Restore buttons (the current panel exposes route-level
      actions) plus a proper reason/TTL dialog instead of `window.prompt`.
- [ ] Show active operator-drain records (edge `/api/drains`) in the panel and
      link each row to the lb-edge dashboard.
- [ ] Add an Agent tool (`guardian_lb_inventory`) that calls
      `/api/traffic/loadbalancers`, so Otto can answer inventory questions.
- [ ] Server-side pagination and sorting for large inventories.
- [ ] Export CSV/JSON from the Traffic panel.
- [ ] Metrics for source latency/errors and action counts.
- [ ] End-to-end test with a real lb-edge container and a fake backend.
- [ ] Runbook: drain/restore rollback, token rotation, multi-edge operation.

### Known limitations

- AWS/GCP observed-only rows cannot show listeners/targets until property
  capture exists; managed rows carry them from the manifest.
- Kind `LoadBalancer` Services have no ingress IP (external IP stays pending), so
  the observed endpoint is the ClusterIP.
- AWS managed/observed dedupe needs an `lb_arn` output; name-only records can
  still duplicate.
- The lb-edge endpoint uses the registry host from `LB_EDGE_URL`, not necessarily
  the public client-facing hostname.
- Only lb-edge actions are implemented; AWS/GCP/Kubernetes return `501`.
