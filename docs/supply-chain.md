# Supply-chain verification

Guardian verifies image attestations during a partition CHECK and immediately
before APPLY. The checker is opt-in per partition and runs in `report`, `warn`,
or `enforce` mode.

## Policy

Policies live in MonoFS under `/.supplychain`:

```
/.supplychain/policy.yaml                 # default policy
/.supplychain/<partition>/policy.yaml     # optional per-partition override
```

```yaml
version: 1
mode: warn                       # report | warn | enforce
require:
  sbom: true
  signature: true
  provenance: false
vulnerabilities:
  maxSeverity: high              # none | low | medium | high | critical
  ignoreUnfixed: false
  allow:
    - cve: CVE-2026-1234
      reason: "not reachable; fixed upstream next release"
      expires: "2026-12-31"
      approvedBy: "security@example.com"
secrets:
  blockOnFind: true
```

A per-partition document is read first; the root policy is the fallback. An
expired waiver no longer suppresses a finding.

## Checking

`guardian-pusher-k8s` sets:

```
GUARDIAN_SUPPLYCHAIN_ENABLED=true
GUARDIAN_SUPPLYCHAIN_MODE=policy   # use the document mode per partition
```

With `enforce`, a missing attestation, a failed signature, a required-but-missing
SBOM, or a finding above `maxSeverity` blocks CHECK/APPLY. `warn` records the
decision without blocking; `report` only records.

## Attestations

Attestations are stored at:

```
/.supplychain/<tenant>/<repo>/<digest-key>/attestation.json
```

The `monofs` pipeline worker writes and posts them after scanning. The Guardian
UI (Security → Supply chain) shows the policy, active waivers, and an
attestation lookup by tenant/repository/digest.

## CLI

```sh
guardianctl supplychain policy-show
guardianctl supplychain policy-set --file policy.yaml
guardianctl supplychain waiver-add --cve CVE-2026-1234 --reason "..." --expires 2026-12-31 --approved-by security@example.com
guardianctl supplychain attestation-show --tenant default --repo acme/app --digest sha256:...
guardianctl supplychain verify --attestation attestation.json --policy policy.yaml
```
