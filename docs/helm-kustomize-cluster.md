# Helm, Kustomize, and cluster inventory (P1-19)

Guardian treats a Helm release as **one deployable unit**, analogous to a
`CDKStack` asset:

- Guardian owns desired state: chart source, version, values, release
  name/namespace, policy, and history.
- Helm (via the Helm Go SDK inside the Kubernetes pusher, no shell-out) owns
  chart rendering, install/upgrade transaction, hooks, CRDs, and release
  revisions.
- The Helm release Secret in the cluster is operational release state; it is
  not the authoritative desired state. Out-of-band changes appear as drift and
  are reconciled back to the `HelmRelease` asset spec.

Both optional drivers default **off**; raw `K8sResource` behavior is unchanged.

| Variable | Default | Purpose |
|---|---|---|
| `HELM_DRIVER` | `off` | `on` registers the Helm engine and enables `HelmRelease` operations |
| `KUSTOMIZE_DRIVER` | `off` | `on` enables `KustomizeApp` rendering/apply |

When a driver is off its asset still validates, but Check/Diff/Apply/Destroy
fail with an explicit `disabled` message.

## HelmRelease asset

```yaml
apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: checkout
spec:
  targetPusher: k8s-main
  target:
    cluster: k8s-main
    namespace: payments
  assets:
    - type: HelmRelease
      name: checkout
      properties:
        releaseName: checkout
        namespace: payments
        chart:
          # One of:
          path: /partitions/payments/payloads/charts/checkout-1.2.3.tgz
          # repo: https://charts.example.com
          # name: checkout
          # version: 1.2.3
          # oci: oci://ghcr.io/acme/charts/checkout
          # version: 1.2.3
        values:
          replicaCount: 2
          image:
            tag: v1.2.3
        valuesFrom:
          - kind: monofsPath
            path: /partitions/payments/values/checkout.yaml
          - kind: configMapRef
            name: checkout-config
            key: values.yaml
          - kind: secretRef
            name: checkout-secrets
            key: values.yaml
        atomic: true
        wait: true
        timeout: 5m
        crds: skip          # skip | create | createReplace
        hooks: false        # reject charts with hooks unless true
        maxHistory: 10
        adopt: false
```

### Lifecycle

- **Check**: resolves/loads the chart, validates values against the chart
  schema, renders manifests, checks hook policy, and validates chart CRD policy.
- **Diff**: renders the desired release and compares it with the live release
  and live cluster objects, reporting per-object drift (for example
  `Deployment payments/checkout drifted at spec.replicas`). Server-added/default
  fields not present in desired manifests are ignored.
- **Apply**: installs or upgrades the release. Outputs are `release`, `revision`,
  `status`, `manifestHash`, `chart`, and `chartVersion`. `valuesFrom` imports
  values in order; inline `values` override them. Secret values are redacted
  from errors/results, and rendered manifests are never written to task logs.
- **Destroy**: uninstalls with `KeepHistory=true`; Helm's
  `helm.sh/resource-policy: keep` is respected, so retained PVCs stay behind.
- **Rollback**: `HelmReleaseDriver.Rollback(ctx, input, revision)` rolls back to
  a recorded revision. Automatic reversal remains Helm's `atomic: true`
  behavior; otherwise rollback is an explicit operator action.
- **Adoption**: an existing release fails closed unless `adopt: true` and the
  existing chart name/version match the requested chart. Guardian-managed
  releases (recorded `release` output) upgrade normally.
- **CRDs**: `skip` requires chart CRDs to pre-exist; `create` installs missing
  CRDs and waits for `Established`; `createReplace` replaces existing CRDs and
  waits for `Established`.
- **Hooks**: charts declaring hooks are rejected when `hooks: false`. With
  `hooks: true`, hooks run in the pusher and hook names are audited in the apply
  log.

## KustomizeApp asset

```yaml
assets:
  - type: KustomizeApp
    name: checkout-kustomize
    properties:
      path: /partitions/payments/payloads/kustomize
      overlays: [overlays/prod]
      namespace: payments
```

The full MonoFS directory tree under `path` is loaded into an in-memory
filesystem and rendered with the Kustomize API (`krusty`), not a subprocess. If
`overlays` is omitted, `path` itself must be a kustomization root. Rendered
manifests flow through the same `manifestHash` Diff/Apply path as
`K8sResource`.

## Cluster inventory asset

`Cluster` is a read-only inventory asset. It reports Kubernetes server version,
node count/readiness, and kubelet/server minor-version skew. Apply/Destroy never
mutate the cluster; provisioning and upgrades stay with cloud CDK/OpenTofu or
managed control planes.

```yaml
assets:
  - type: Cluster
    name: k8s
    properties:
      provider: kubernetes
```

Inventory is collected through `internal/k8sobserve` and exposed by the
Kubernetes pusher read API:

```text
GET /v1/k8s/cluster
```

## Adoption preview and E2E verification

`guardianctl helm adopt-preview --partition <p> --intent <i> --asset <a>
[--kubeconfig ... --context ...]` renders the release without mutating the
cluster, checks existing chart/version compatibility, and prints per-object
drift plus adopt eligibility. Pass `-format json` for machine-readable output.

Kind E2E tests cover install, upgrade, live out-of-band drift detection,
reconcile, rollback, uninstall retention, adoption mismatch/match, and CRD
`Established` ordering:

```bash
HELM_KIND_E2E=1 go test ./internal/pusher/drivers/kubernetes \
  -run TestHelmKindE2E -count=1 -v
```

## Admission dry-run at CHECK/APPLY

The Kubernetes pusher implements `CheckAdmission`: rendered Helm/Kustomize
manifests are sent through server-side apply dry-run (`DryRun=All`), so
validating admission webhooks installed by P1-18 (Kyverno/Gatekeeper) run
before Guardian creates any object. A denial fails CHECK and blocks APPLY.
Resources whose namespace or CRD is created by the same release are skipped
until they have a valid admission context; namespaces that already exist are
always dry-run. The full Kyverno installer, observe/enforce partition modes,
policy reports, and exceptions remain P1-18 scope.
