// Zero-dependency TypeScript SDK for Strata feature flags.
// Same resolution order and deterministic FNV-1a bucketing as the Go and Python SDKs.

export type FlagVariantValue = unknown;

export interface FlagVariant {
  value: FlagVariantValue;
}

export interface TargetingRule {
  attribute: string;
  operator?: "in" | "not_in" | "equals" | "contains" | string;
  values: string[];
  variant?: string;
}

export interface Stickiness {
  attribute?: string;
  salt?: string;
}

export interface Rollout {
  percentage: number;
  variant?: string;
  stickiness?: Stickiness;
}

export interface FlagDefinition {
  key: string;
  variants: Record<string, FlagVariantValue>;
  defaultVariant: string;
  targeting?: TargetingRule[];
  rollout?: Rollout;
  killSwitch?: boolean;
  disabled?: boolean;
  onError?: string;
}

export interface EvalContext {
  tenant?: string;
  partition?: string;
  attributes?: Record<string, unknown>;
}

export interface Result {
  flagKey: string;
  value: FlagVariantValue;
  reason: string;
  variant?: string;
  warning?: string;
}

export const Reason = {
  Default: "DEFAULT",
  KillSwitch: "KILL_SWITCH",
  Disabled: "DISABLED",
  TargetingMatch: "TARGETING_MATCH",
  Percentage: "PERCENTAGE",
  Variant: "VARIANT",
} as const;

function contextAttribute(ctx: EvalContext, attribute: string): string {
  const key = (attribute || "").trim().toLowerCase();
  if (key === "tenant") return ctx.tenant ?? "";
  if (key === "partition") return ctx.partition ?? "";
  const attrs = ctx.attributes ?? {};
  if (Object.prototype.hasOwnProperty.call(attrs, attribute)) return String(attrs[attribute]);
  for (const [k, v] of Object.entries(attrs)) {
    if (k.toLowerCase() === key) return String(v);
  }
  return "";
}

export function fnv1a32(data: string): number {
  let h = 0x811c9dc5;
  const bytes = new TextEncoder().encode(data);
  for (const b of bytes) {
    h ^= b;
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h >>> 0;
}

export function bucket(flagKey: string, ctx: EvalContext, stickiness: Stickiness = {}): number {
  const attribute = stickiness.attribute || "user_id";
  const salt = stickiness.salt || "";
  const key = `${salt}:${flagKey}:${contextAttribute(ctx, attribute)}`;
  return (fnv1a32(key) % 10000) / 100;
}

function matchesRule(rule: TargetingRule, ctx: EvalContext): boolean {
  const actual = contextAttribute(ctx, rule.attribute);
  const values = (rule.values ?? []).map(String);
  switch (rule.operator || "in") {
    case "not_in":
      return !values.includes(actual);
    case "equals":
      return values.length > 0 && actual === values[0];
    case "contains":
      return values.some((v) => v.length > 0 && actual.includes(v));
    default:
      return values.includes(actual);
  }
}

export function evaluateFlag(flag: FlagDefinition, ctx: EvalContext, defaultValue: unknown = null): Result {
  const variants = flag.variants || {};
  const defaultVariant = flag.defaultVariant || "";
  if (flag.killSwitch) {
    if (Object.prototype.hasOwnProperty.call(variants, "off")) {
      return { flagKey: flag.key, variant: "off", value: variants.off, reason: Reason.KillSwitch };
    }
    return { flagKey: flag.key, value: defaultValue, reason: Reason.KillSwitch };
  }
  if (flag.disabled) {
    return { flagKey: flag.key, value: defaultValue, reason: Reason.Disabled };
  }
  for (const rule of flag.targeting || []) {
    if (!matchesRule(rule, ctx)) continue;
    let variant = rule.variant || "";
    if (!variant) {
      if (flag.rollout?.variant) variant = flag.rollout.variant;
      else if (Object.prototype.hasOwnProperty.call(variants, "on")) variant = "on";
      else variant = defaultVariant;
    }
    if (Object.prototype.hasOwnProperty.call(variants, variant)) {
      return { flagKey: flag.key, variant, value: variants[variant], reason: Reason.TargetingMatch };
    }
  }
  if (flag.rollout && flag.rollout.percentage > 0) {
    let variant = flag.rollout.variant || "";
    if (!variant && Object.prototype.hasOwnProperty.call(variants, "on")) variant = "on";
    if (variant) {
      if (bucket(flag.key, ctx, flag.rollout.stickiness) < flag.rollout.percentage) {
        if (Object.prototype.hasOwnProperty.call(variants, variant)) {
          return { flagKey: flag.key, variant, value: variants[variant], reason: Reason.Percentage };
        }
      } else if (Object.prototype.hasOwnProperty.call(variants, defaultVariant)) {
        return { flagKey: flag.key, variant: defaultVariant, value: variants[defaultVariant], reason: Reason.Default };
      }
    }
  }
  if (Object.prototype.hasOwnProperty.call(variants, defaultVariant)) {
    return { flagKey: flag.key, variant: defaultVariant, value: variants[defaultVariant], reason: Reason.Default };
  }
  return { flagKey: flag.key, value: defaultValue, reason: Reason.Default };
}

export interface Snapshot {
  version?: number;
  flags?: FlagDefinition[];
}

export class FlagsClient {
  baseUrl: string;
  token: string;
  tenant: string;
  partition: string;
  pollIntervalMs: number;
  private flags = new Map<string, FlagDefinition>();
  private version = 0;
  private timer: ReturnType<typeof setInterval> | null = null;
  private fetchImpl: typeof fetch;

  constructor(
    baseUrl: string,
    token = "",
    tenant = "default",
    partition = "default",
    options: { pollIntervalMs?: number; fetch?: typeof fetch } = {},
  ) {
    this.baseUrl = (baseUrl || "").replace(/\/+$/, "");
    this.token = token;
    this.tenant = tenant || "default";
    this.partition = partition || "default";
    this.pollIntervalMs = options.pollIntervalMs ?? 2000;
    this.fetchImpl = options.fetch ?? fetch;
  }

  get snapshotVersion(): number {
    return this.version;
  }

  setSnapshot(flags: FlagDefinition[], version = 0): void {
    this.flags = new Map();
    for (const flag of flags || []) {
      if (flag?.key) this.flags.set(flag.key, flag);
    }
    this.version = version;
  }

  applySnapshot(snap: Snapshot): void {
    this.setSnapshot(snap.flags || [], snap.version || 0);
  }

  async refresh(): Promise<void> {
    if (!this.baseUrl) throw new Error("flags sdk: base URL is required");
    const params = new URLSearchParams({ tenant: this.tenant, partition: this.partition });
    const headers: Record<string, string> = { Accept: "application/json" };
    if (this.token) headers.Authorization = `Bearer ${this.token}`;
    const res = await this.fetchImpl(`${this.baseUrl}/v1/flags?${params.toString()}`, { headers });
    if (!res.ok) throw new Error(`flags sdk: refresh HTTP ${res.status}`);
    this.applySnapshot((await res.json()) as Snapshot);
  }

  startPolling(): void {
    void this.refresh().catch(() => undefined);
    if (this.timer) return;
    this.timer = setInterval(() => {
      void this.refresh().catch(() => undefined);
    }, this.pollIntervalMs);
  }

  stopPolling(): void {
    if (this.timer) {
      clearInterval(this.timer);
      this.timer = null;
    }
  }

  evaluate(key: string, ctx: EvalContext = {}, defaultValue: unknown = null): Result {
    const fullCtx: EvalContext = {
      tenant: ctx.tenant || this.tenant,
      partition: ctx.partition || this.partition,
      attributes: ctx.attributes || {},
    };
    const flag = this.flags.get(key);
    if (!flag) return { flagKey: key, value: defaultValue, reason: Reason.Default };
    return evaluateFlag(flag, fullCtx, defaultValue);
  }
}
