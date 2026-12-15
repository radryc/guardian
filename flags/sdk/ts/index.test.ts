import test from "node:test";
import assert from "node:assert/strict";
import { FlagsClient, evaluateFlag, bucket, Reason } from "./index.ts";

const flag = {
  key: "checkout.new",
  variants: { off: false, on: true },
  defaultVariant: "off",
  targeting: [{ attribute: "partition", operator: "in", values: ["payments"], variant: "on" }],
  rollout: { percentage: 100, stickiness: { attribute: "user_id", salt: "2026-12" } },
};

test("resolution order and deterministic bucketing", () => {
  const matched = evaluateFlag(flag, { tenant: "default", partition: "payments", attributes: { user_id: "alice" } }, "fallback");
  assert.equal(matched.value, true);
  assert.equal(matched.reason, Reason.TargetingMatch);

  const killed = evaluateFlag({ ...flag, killSwitch: true }, { partition: "payments" }, "fallback");
  assert.equal(killed.reason, Reason.KillSwitch);
  assert.equal(killed.value, false);

  const percentage = evaluateFlag(flag, { partition: "other", attributes: { user_id: "alice" } }, "fallback");
  assert.equal(percentage.reason, Reason.Percentage);
  assert.equal(percentage.value, true);

  const b1 = bucket("k", { attributes: { user_id: "alice" } }, { salt: "s" });
  const b2 = bucket("k", { attributes: { user_id: "alice" } }, { salt: "s" });
  assert.equal(b1, b2);
  assert.ok(b1 >= 0 && b1 < 100);
  // Conformance vector shared with the Go and Python SDK tests.
  assert.equal(bucket("checkout.new", { attributes: { user_id: "alice" } }, { attribute: "user_id", salt: "2026-12" }), 3.19);
});

test("client offline evaluation and overrides", () => {
  const client = new FlagsClient("", "", "default", "payments");
  client.setSnapshot([flag as any], 3);
  assert.equal(client.snapshotVersion, 3);
  assert.equal(client.evaluate("checkout.new", { partition: "payments" }, "fallback").value, true);
  assert.equal(client.evaluate("missing", {}, "fallback").value, "fallback");
  assert.equal(client.evaluate("checkout.new", { partition: "other" }, "fallback").value, true);
});
