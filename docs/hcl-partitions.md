# HCL (Terraform-syntax) partitions

Status: implementation started (Phases 0–2 vertical slice landed: embedded
`internal/hcldsl` interpreter, `bundle.Load` HCL support, `guardianctl
partition validate-local` discovery, and `guardianctl partition compile`).
This document is the detailed delivery plan for making HCL a first-class
partition authoring language in Guardian, with **no Terraform/OpenTofu state
files, providers, plugins, or plan/apply loop**. Guardian remains the
desired-state compiler and reconciler; HCL is only another frontend to the
existing `Partition -> Intent -> Asset` model.

The final phase (see "Phase 5 — Strata migration") switches the
`strata/strata` platform repository to HCL so that **Helm and Terraform/HCL are
the only two supported authoring languages**: Helm for application/component
packaging and Kubernetes workloads, Terraform/HCL for Guardian partitions.

## 1. Goals and non-goals

### Goals

- Author partitions, intents, and assets in Terraform-style HCL:
  blocks, labels, attributes, expressions, `variable`, `locals`, `*.tfvars`,
  and a curated function library.
- Compile HCL with an embedded Go interpreter (no `tofu`/`terraform` binary).
- Produce the same canonical `Partition`/`Intent`/`Asset` model and YAML
  manifests that Guardian already compiles and reconciles.
- Support HCL everywhere bundle loading happens: `guardianctl partition
  push/release`, `guardianctl partition validate-local`, Forge
  validate/plan/policy/submit, and `repoimport`.
- Keep runtime interpolation (`${intent.x.outputs.y}`, `${value.NAME}`)
  distinct from compile-time HCL expressions.

### Non-goals

- No `.tfstate`, state locking, backend configuration, workspaces, or drift
  state owned by HCL/OpenTofu.
- No `tofu` subprocess for partition definitions. (The existing GCP driver's
  internal `tofu` execution for its own blueprints is unrelated and unchanged.)
- No providers, provider plugins, `resource`/`data` lifecycle, remote module
  registry, or `terraform_remote_state`.
- No environment/exec/network HCL functions: compilation must be deterministic
  and offline.
- No requirement to rewrite existing YAML bundles at once; YAML stays readable
  during migration and is removed as a documented authoring format in Phase 5.

## 2. Licensing and dependencies

Verified upstream licenses:

| Component | License | Use |
| --- | --- | --- |
| `hashicorp/hcl/v2` | MPL-2.0 | Lexer, parser, `hclsyntax` expression evaluator, diagnostics, `ext/typeexpr`, `ext/tryfunc` |
| `opentofu/hcl` (OpenTofu's HCL fork used via `replace`) | MPL-2.0 | Optional drop-in alternative if OpenTofu-specific HCL fixes are needed |
| `zclconf/go-cty` | MIT | Value/type system and stdlib functions |
| `opentofu/opentofu` | MPL-2.0 | **Not imported**: only `version` is public; language/state engine is under `internal/` |

MPL-2.0 is file-level copyleft. Importing unmodified libraries as Go modules
does not relicense Guardian; keep license notices/third-party attribution, and
publish modifications only to any MPL-covered files we change. Do not copy
OpenTofu `internal/` code.

## 3. Language specification (v1)

### 3.1 Bundle layout

```text
partitions/<partition>/
  partition.hcl          # required: exactly one partition block
  *.hcl                  # optional: variable/locals blocks (any root .hcl)
  *.tfvars               # optional: compile-time variable values
  *.auto.tfvars          # optional: auto-loaded variable files (lexical order)
  intents/*.hcl          # one or more intent blocks, each with nested assets
  payloads/...           # unchanged: raw payload/template files
  secrets/...            # unchanged: never committed, include-secrets only
```

- Presence of `partition.hcl` selects the HCL layout.
- Mixing HCL manifests with `config.yaml`/`partition.yaml` or
  `intents/*.yaml` is a hard error.
- Only canonical YAML generated in memory is written to the Guardian store.

### 3.2 Blocks and attributes

```hcl
variable "env" {
  type        = string
  default     = "dev"
  description = "Deployment environment"
  sensitive   = false
}

locals {
  prefix = "checkout-${var.env}"
}

partition "checkout" {
  enabled         = true                 # default true
  deletion_policy = "orphan"             # orphan | destroy, default orphan
  labels          = { stack = "k8s" }    # spec.labels
  sets            = ["default"]
  primary_set     = "default"
  values          = { imageTag = "v1" }
  quota           = { profile = "medium" }

  metadata {
    labels = { role = "app" }
  }

  reconciliation {
    mode           = "auto"              # auto | manual | readonly
    interval       = "1m"
    jitter_percent = 10                  # optional
  }

  defaults {
    target_pusher = "k8s-main"
    target {
      cluster   = "k8s-main"
      namespace = "checkout"
      region    = ""
      account   = ""
    }
    observability {
      enabled         = true
      auto_instrument = "otelc"
      service_name    = "checkout"
      otlp_endpoint   = ""
      cloudwatch      = "auto"
      instrumentation = ""
    }
    probes {
      enabled        = true
      interval       = "30s"
      timeout        = "3s"
      retries        = 2
      http_paths     = ["/healthz"]
      tcp_ports      = [8080]
      max_targets    = 200
      allow_external = false
    }
    capacity {
      pool_set = "default"
      home_pool = "aws-eu"
      strategy = ""
      min_warm_per_spill_pool = 0
      max_hourly_spend_usd = 0
      version_skew_policy = ""
    }
  }
}

intent "api" {
  intent_type    = "standard"            # standard | observed
  implementation = "native"              # native | cdk
  joins          = ["images", "secrets"]
  target_pusher  = "k8s-main"            # required
  locked         = false
  values         = { replicas = 2 }
  hints          = [{ path = "app", description = "API workload" }]

  target {
    cluster   = "k8s-main"
    namespace = "checkout"
  }

  asset "api" {
    type    = "Compute"
    version = "v1"
    depends_on = ["api-config"]
    flow_metric_groups = []

    payload = {
      k8s = "/partitions/checkout/payloads/api.k8s.yaml"
    }

    properties = {
      image    = "$${intent.images.outputs.api-build.imageRef}"
      replicas = var.replicas
      ports    = [{ containerPort = 8080, servicePort = 8080 }]
    }

    rollout = { ... }
    skip    = false
    values  = { ... }
  }
}
```

Rules:

- Block/attribute names at the Guardian schema level are `snake_case` and map
  to canonical camelCase manifest fields by an explicit table.
- Free-form `properties`, `rollout`, `values`, `labels`, `payload`, `quota`,
  and `hints` objects preserve their keys exactly (use documented canonical
  asset property keys such as `containerPort`, `imagePullPolicy`, config file
  names with dots quoted as HCL object keys).
- Unknown blocks, attributes, and block label counts are compile errors with
  source file/line/column.
- `variable` supports `type` (`typeexpr.TypeConstraint`), `default`,
  `description`, `sensitive`. Missing required values are errors.
- Variable precedence: defaults -> `terraform.tfvars` -> `*.auto.tfvars`
  (sorted) -> explicit var files -> explicit CLI vars (future CLI flags).
- `locals` blocks across files form a dependency graph from `local.*`
  references; cycles and unknown references are diagnostics.
- Compile-time HCL expressions use `local.*`, `var.*`, conditionals, `for`
  expressions, splats, templates, heredocs, and functions.
- Runtime Guardian placeholders are escaped the Terraform way:
  `$${intent.x.outputs.y}` compiles to literal `${intent.x.outputs.y}` and
  `$${value.NAME}` to `${value.NAME}`. HCL cannot transform runtime
  placeholders at compile time.
- Functions (pure/offline): cty stdlib set (`format`, `formatlist`, `join`,
  `split`, `upper`, `lower`, `trim*`, `replace`, `substr`, `length`, `concat`,
  `merge`, `lookup`, `coalesce`, `contains`, `distinct`, `flatten`, `compact`,
  `keys`, `values`, `toset`, `tolist`, `tomap`, `tostring`, `tonumber`,
  `tobool`, `sort`, `reverse`, `zipmap`, `min`, `max`, `abs`, `ceil`, `floor`,
  `signum`, `parseint`, `regex*`, `jsonencode`, `jsondecode`, etc.) plus
  bundle-scoped `file`, `fileexists`, `fileset`, `templatefile`,
  `yamlencode`, `yamldecode`, `base64encode`, `base64decode`, `try`, `can`.
- `file`/`templatefile`/`fileset` resolve relative paths inside the partition
  directory and reject absolute paths or `..` escapes.

## 4. Architecture

```text
HCL sources (*.hcl, *.tfvars)
        │
        ▼
internal/hcldsl  (parse -> variables/locals eval -> block decode -> maps/YAML)
        │  canonical manifest YAML bytes + source mapping
        ▼
internal/bundle  (Normalize* -> existing validator/planner -> Bundle)
        │
        ├── guardianctl partition push/release  -> store canonical YAML
        ├── guardianctl partition validate-local -> HCL diagnostics
        ├── forge validate/plan/policy/submit   -> bundle.Load
        └── repoimport                          -> compile repo HCL to store YAML
                                                     │
                                                     ▼
                               guardiand/orchestrator/reconciler (unchanged)
```

The reconciler, watcher, store paths, and UI continue to see canonical
`/partitions/<name>/config.yaml` and `/partitions/<name>/intents/<intent>.yaml`.
There is no new state store and no change to drift observation.

### Package layout

- `internal/hcldsl/`
  - `compile.go` — discovery, multi-file parse, variable/tfvars/locals, block
    decoding, conversion, manifest emission.
  - `functions.go` — offline function table and path sandboxing.
  - `decode.go` / `blocks.go` — strict block/attribute helpers and schema
    mapping.
  - `diagnostics.go` — `hcl.Diagnostics` formatting with source excerpts.
  - `compile_test.go`, `functions_test.go`.
- `internal/bundle/bundle.go` — detect/load HCL bundle; canonicalize in memory.
- `internal/bundle/hcl_test.go` — loader parity and mixed-layout tests.
- `cmd/guardianctl/partition_validate_local.go` — discover `partition.hcl`
  partitions and report diagnostics.
- `internal/repoimport` — compile HCL before writing canonical store files.
- `internal/forge/{plan,publish,validate}` — source-to-derived path mapping.
- `internal/forge/author` — optional later: write HCL for authoring commands.

## 5. Delivery phases

### Phase 0 — dependency + spike (complete in this change)

- Add `hashicorp/hcl/v2` and `zclconf/go-cty`.
- Parse a representative HCL partition into canonical YAML and validate via the
  existing bundle/validator path.
- Acceptance: `go test ./internal/hcldsl ./internal/bundle` passes with an HCL
  bundle producing the same structures as its YAML equivalent.

### Phase 1 — core interpreter (in progress in this change)

- File discovery and strict top-level schema.
- Variables, defaults, type constraints, `terraform.tfvars`,
  `*.auto.tfvars`, explicit files; locals dependency resolution; function
  table; diagnostics.
- Decode partition, intent, asset, target, defaults, reconciliation, hints,
  payload, properties, rollout, values.
- Preserve `$${...}` escape semantics.
- Unit tests for expressions, functions, errors, determinism.

### Phase 2 — Guardian CLI/store integration (in progress in this change)

- `bundle.Load` selects HCL layout, compiles to canonical YAML in memory, and
  rejects mixed YAML/HCL.
- `guardianctl partition validate-local` finds `partition.hcl` bundles.
- `guardianctl partition push` and `release` work transparently through
  `bundle.Load`; only canonical YAML enters the store.
- Add optional `guardianctl partition compile --dir <dir>` (HCL → canonical
  YAML on stdout/dir) for debugging and CI diffing.
- Acceptance: push/validate/release commands and existing YAML tests unaffected;
  HCL bundle pushes canonical `config.yaml` + `intents/<name>.yaml`, no source
  or tfvars files written to the store.

### Phase 3 — Forge and repoimport

- `repoimport`: discover `partition.hcl`, compile to canonical YAML, upsert
  canonical store paths, and delete stale canonical files when files/intents are
  removed or a partition switches YAML↔HCL. Never import `.tfvars`/secrets into
  the store.
- Forge `validate`/`policy`/`plan`/`submit` use the HCL-aware loader; live plan
  compares derived canonical manifests and reports source HCL files clearly.
- Forge authoring commands stay YAML (`forge asset add`, etc.) unless Phase 4
  adds an HCL writer; docs mark them as legacy/auto-convert if HCL bundle.
- Optional variable overrides via Forge/CLI flags (`--var`, `--var-file`).
- Acceptance: an HCL partition can be validated, planned, and submitted through
  Forge into a repo and imported by `repoimport` without YAML authoring.

### Phase 4 — experience polish

- Diagnostics with source excerpt, stable error codes (Forge `FGE` codes) and
  `validate-local` JSON output.
- Editor/CI docs and a JSON schema-like reference for HCL blocks (not JSON
  Schema; generated HCL reference).
- `guardianctl partition fmt` (optional; `hclwrite` canonical formatting) and
  `partition compile`.
- Optional `count`/`for_each`/`dynamic` block semantics for repeating assets
  (explicitly not `resource` lifecycle). Local `module` support only if needed.
- Optional HCL writer for Forge authoring commands; alerts/access/display HCL
  support if desired.
- Migration tool `guardianctl partition convert --from-yaml` emitting HCL with
  comments/formatting.
- Acceptance: docs, tests, and examples cover HCL authoring; no state files
  exist for any workflow.

### Phase 5 — Strata migration (`/home/rydzu/strata/strata`) — final step

Goal: in `strata/strata`, partition definitions are Terraform/HCL; Helm remains
the packaging layer for Kubernetes components. **Only Helm and Terraform/HCL
are supported authoring languages** for Strata deployments; YAML partition
manifests are removed from the supported surface after a deprecation window.

1. **Platform bundles** (`deploy/partitions/**`): convert every
   `config.yaml` + `intents/*.yaml` (platform, legacy-observability and any
   remaining bundle) to `partition.hcl` + `intents/*.hcl`; keep payload YAML
   files as payloads only. Ensure `guardianctl partition validate-local`
   passes on the converted tree.
2. **Helm chart partition templates**
   (`deploy/helm/strata/files/partitions/*.yaml`,
   `templates/partition-bundles.yaml`, `templates/_helpers.tpl`): change chart
   rendering from YAML partition files to HCL templates (`.hcl` files or
   `tpl`-rendered HCL), keeping Helm values-driven image/namespace/probe
   substitution. Helm stays the only Kubernetes packaging/templating language.
3. **Bootstrap** (`deploy/bootstrap/push-partitions.sh`, `Dockerfile`,
   `templates/jobs/partitions.yaml`): replace YAML `sed` rendering with HCL
   rendering (variables/tfvars or template substitution), push HCL directories
   via the HCL-aware `guardianctl`, and remove YAML-only paths.
4. **Examples and docs** (`examples/**`, `docs/**`, `README.md`,
   `docs/install.md`, `docs/architecture.md`): convert Guardian partition
   examples to HCL; document Helm + Terraform/HCL as the two supported
   languages; mark YAML manifests deprecated/read-legacy-only; document no
   state files.
5. **Guardian compatibility policy**: keep YAML manifest reading for existing
   live stores during transition; after all Strata partitions are HCL and
   `guardianctl partition convert` is available, remove YAML authoring from
   templates/CLI help/examples. (Live store may still hold canonical YAML
   internally; that is an implementation detail, not an authoring language.)
6. **Acceptance/verification**:
   - `guardianctl partition validate-local --root deploy/partitions` passes
     with `.hcl` only.
   - `helm template deploy/helm/strata` renders HCL partition ConfigMaps and
     the bootstrap Job pushes them successfully in kind/k3d (`strata up`).
   - No `.yaml`/`.yml` partition manifests remain in Strata repo deployments
     or examples (payload/template data files excepted).
   - `go test ./...` for Guardian; Strata smoke test (`strata up`, Guardian
     partitions Healthy).
   - Repo docs list exactly two supported authoring languages: Helm and
     Terraform/HCL.

## 6. Risks and mitigations

- **Placeholder collision**: `${intent...}` is invalid HCL unless escaped.
  Always use `$${...}`; diagnostics suggest the escape when an unknown
  `intent`/`value` symbol is referenced in a template.
- **HCL function drift from Terraform**: document the supported subset; error
  clearly on unsupported functions; tests pin behavior.
- **Non-deterministic output**: sort map keys during cty→Go conversion and YAML
  emission; no env/network/time functions.
- **Bootstrap secret leakage**: `.tfvars` containing secrets must be gitignored
  and excluded from store imports; secrets remain late-bound `secretRef`.
- **Store/repo drift**: canonical YAML is always derived; repoimport owns
  stale-file cleanup when switching HCL/YAML; no HCL source files enter the
  canonical store.
- **Dirty working tree**: integrate in new files/minimal edits; avoid
  reverting unrelated local changes.
