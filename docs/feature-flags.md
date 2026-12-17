# Feature flags and SLO release gating (P1-11)

## Strata Flags service (`strata-flags`)

`strata-flags` is a standalone service owned by the service plane, not a
Guardian asset — the kill switch keeps working when Guardian is down.

```bash
STRATA_FLAGS_STORE_DIR=/data STRATA_FLAGS_TOKEN=secret \
  go run ./cmd/strata-flags
```

| Variable | Default | Purpose |
|---|---|---|
| `STRATA_FLAGS_LISTEN` | `:8089` | HTTP listen address |
| `STRATA_FLAGS_STORE_DIR` | `./flags-data` | Root for `/.flags/<tenant>/<partition>/<key>.yaml` and `/.flags/audit.jsonl` |
| `STRATA_FLAGS_TOKEN` | empty | Optional Bearer token required for mutations (`PUT`, `POST .../kill`) |

Definitions use the MonoFS-compatible layout `/.flags/<tenant>/<partition>/<key>.yaml`
written via atomic rename, with per-flag CAS versions and a SHA-256 hash-chained
audit log (`flag.create`, `flag.put`, `flag.kill`, `flag.kill_clear`).

### API

```text
GET    /healthz
GET    /metrics                                   # flags_unknown_total, flags_mutations_total, flags_stream_subscribers
GET    /v1/flags?tenant=&partition=               # JSON snapshot {version, flags}
GET    /v1/flags/{key}?tenant=&partition=
PUT    /v1/flags/{key}?tenant=&partition=&expectedVersion=   # CAS; JSON Flag
POST   /v1/flags/{key}/kill?tenant=&partition=    # {"enabled":true,"actor":"alice","reason":"incident"}
POST   /v1/evaluate                               # {flagKey, tenant, partition, context, defaultValue}
GET    /v1/flags/stream?tenant=&partition=        # SSE snapshot events
```

Resolution order: kill switch (`off` variant if present) → disabled → targeting
(`in`, `not_in`, `equals`, `contains`) → deterministic percentage bucket
(FNV-1a 32 over salt + key + stickiness attribute) → default variant. Unknown
flags return the caller default and increment `flags_unknown_total`.

### SDKs

- Go: `github.com/radryc/guardian/flags/sdk/go` — `NewClient`, `Refresh`,
  `StartPolling`, `Watch` (SSE), `Evaluate`.
- TypeScript: `flags/sdk/ts/index.ts` — `FlagsClient`, `evaluateFlag`, `bucket`.
- Python: `flags/sdk/py/strata_flags.py` — `Client`, `evaluate_flag`, `bucket`.
- All three share the same resolution order, FNV-1a bucketing (conformance
  vector: `checkout.new` / `user_id=alice` / salt `2026-12` → bucket `3.19`),
  and last-known-good caching. Updates/kill switches reach Go/Python/TS clients
  through SSE (Go) or polling (configurable interval, default 2s).

An Unleash client API provider is available at `flags/unleash` (`New(baseURL,
token, client)` with last-known-good snapshot caching) for phase-1
Unleash-backed deployments.

## Guardian rollout SLO gate

Enable the gate with `GUARDIAN_FEATURE_FLAGS_ENABLED=true` together with the
Doctor query URL (`GUARDIAN_ROLLOUT_DOCTOR_QUERY_URL` or `DOCTOR_QUERY_URL`).
When disabled, rollouts behave exactly as before.

Add the gate under an asset's `rollout.analysis` block:

```yaml
rollout:
  strategy: canary
  canary:
    steps:
      - setWeight: 10
      - setWeight: 50
      - setWeight: 100
  analysis:
    sloGate:
      sloId: payments-availability # optional: default = first SLO for the partition
      mode: enforce                 # observe (record would-be decisions) | enforce
      requireSLO: true              # hold if no SLO exists for the partition
```

The gate is evaluated before provisioning, before every canary weight step, and
before promotion (and before green provisioning/switch for blue/green):

| Sentinel SLO state | Gate action |
|---|---|
| `healthy` | proceed |
| `slow_burn` | proceed with warning recorded in rollout evidence |
| `fast_burn` | pause at the current weight (`GatePaused=true`, re-evaluated each tick) |
| `exhausted`, `error` | abort and roll back |
| `no_data`, `paused`, unknown | hold |
| Doctor API unavailable / timeout | hold (fail-closed) |

Every decision is persisted on the `rollout.Execution` (`gateDecision`,
`gateHistory`, max 100 entries) and exposed by the rollout API/UI.
In `observe` mode the would-be decision is recorded with `enforced: false` and
the rollout proceeds. Implemented in `internal/flags/gate.go` /
`internal/rollout/gate.go`.

## Guardian UI and Agent integration

Guardian reads flags from `strata-flags` but never mutates them. Configure the
read-only API in `guardian` (`config.yaml` or environment):

| Variable | Config key | Default | Purpose |
|---|---|---|---|
| `GUARDIAN_FEATURE_FLAGS_ENABLED` | — | `false` | Enable the SLO rollout gate and flag UI/proxy |
| `STRATA_FLAGS_URL` (or `GUARDIAN_FLAGS_SERVICE_URL`) | `guardian.flagsServiceURL` | empty | `strata-flags` base URL for UI and Agent reads |
| `STRATA_FLAGS_TOKEN` | — | empty | Optional Bearer token for flags service reads |
| `STRATA_FLAGS_TENANT` (or `GUARDIAN_FLAGS_TENANT`) | `guardian.flagsTenant` | `default` | Tenant used for flag reads |

Guardian UI endpoints:

```text
GET /api/flags?partition=&tenant=                         # snapshot for the partition
GET /api/flags/evaluate?flagKey=&partition=&context=<json>&defaultValue=
```

The partition-scoped **Flags** tab shows each flag's variant values, default,
targeting rules, rollout stickiness/percentage, version, and kill-switch state.
The **Rollouts** tab renders `analysis.sloGate` configuration and each
execution's gate decision, enforced/observe mode, warnings, hold state, and
bounded gate history. When `GUARDIAN_FEATURE_FLAGS_ENABLED=false` the flags
panel reports disabled and `/api/flags/evaluate` returns the caller default.

The Agent exposes scoped flag tools (`agent/backend/app/agent/tools.py`):

- `flags_list(partition, tenant?)` — read-only snapshot.
- `flags_evaluate(flagKey, partition, context?, defaultValue?, tenant?)` —
  read-only evaluation through `STRATA_FLAGS_URL`, falling back to Guardian's
  `/api/flags/evaluate` proxy. Unknown flags return the caller default.
- `flags_propose_kill(flagKey, partition, enabled?, reason?, tenant?)` — records
  a proposal and creates an operator approval card. It **never** mutates flags.
  Approving the card executes the internal `flags_kill` tool (hidden from model
  tool lists) against `strata-flags` `POST /v1/flags/{key}/kill` with the audit
  actor/reason. Rejecting is a no-op. `STRATA_FLAGS_URL` and (if configured)
  `STRATA_FLAGS_TOKEN` are required for the approved mutation.
