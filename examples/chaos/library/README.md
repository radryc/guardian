# Chaos experiment library

Reusable P0-08 experiments. The `guardian-chaos worker` scans a directory and
runs each experiment once per interval, so a recurring game day is just this
directory mounted into the worker (see `chaos.enabled` in the Strata chart).

| Experiment | Fault | Expected evidence |
|---|---|---|
| `pod-kill.yaml` | kill one replica | probe stays up, SLO burn below threshold |
| `network-delay.yaml` | +200 ms latency | latency SLO holds, no error-rate climb |
| `cpu-stress.yaml` | CPU saturation | HPA/replica recovery, no user-visible errors |

Validate before scheduling:

```bash
guardian-chaos validate --file pod-kill.yaml
guardian-chaos plan --file pod-kill.yaml                    # Chaos Mesh
guardian-chaos plan --file pod-kill.yaml --provider aws-fis # AWS FIS template
guardian-chaos plan --file pod-kill.yaml --provider gcp     # GKE Chaos Mesh
```

Production experiments require `--allow-production` plus a signed approval
(`GUARDIAN_CHAOS_APPROVAL_SECRET`). The worker records a run report per
experiment; Kestrel follow-ups use the report as the incident source.
